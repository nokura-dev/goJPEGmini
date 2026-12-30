package jobs

import (
	"context"
	"path/filepath"
	"sync"

	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
)

// JobState represents lifecycle status of a single job.
type JobState string

const (
	StateQueued    JobState = "queued"
	StateRunning   JobState = "running"
	StateCompleted JobState = "completed"
	StateFailed    JobState = "failed"
	StateCanceled  JobState = "canceled"
)

// Job holds one queued image optimization request with an immutable options snapshot.
type Job struct {
	ID         int64
	BatchID    int64
	SourcePath string
	OutputPath string
	Options    optimizer.OptimizeOptions
	State      JobState
}

// JobResult reports completion of one job.
type JobResult struct {
	Job    Job
	Result optimizer.OptimizeResult
	Err    error
}

// RunFunc executes one job with cancellation support.
type RunFunc func(ctx context.Context, job Job, progress optimizer.ProgressFunc) (optimizer.OptimizeResult, error)

// ResultFunc is called after each job finishes (succeeded, failed, or canceled).
type ResultFunc func(res JobResult)

// ResolveWorkerCount computes effective concurrency (workers=0 -> all detected P-cores).
func ResolveWorkerCount(workers int) int {
	if workers > 0 {
		return workers
	}
	n := detectPerfCores()
	if n < 1 {
		n = 1
	}
	return n
}

// Queue manages bounded concurrent job execution with per-output-path serialization.
type Queue struct {
	workers int
	runFn   RunFunc
	onRes   ResultFunc

	mu         sync.Mutex
	nextJobID  int64
	nextBatch  int64
	pending    []Job
	cond       *sync.Cond
	started    bool
	closed     bool
	cancelFunc context.CancelFunc
	wg         sync.WaitGroup

	// Serializes concurrent jobs writing to the exact same output path.
	pathMuMap map[string]*sync.Mutex
	pathMapMu sync.Mutex
}

// NewQueue creates a Queue with bounded workers.
func NewQueue(workers int, runFn RunFunc, onResult ResultFunc) *Queue {
	q := &Queue{
		workers:   ResolveWorkerCount(workers),
		runFn:     runFn,
		onRes:     onResult,
		pathMuMap: make(map[string]*sync.Mutex),
	}
	q.cond = sync.NewCond(&q.mu)
	return q
}

// Start launches the worker pool. Calling Start multiple times is a no-op.
func (q *Queue) Start(parentCtx context.Context) {
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	q.cancelFunc = cancel
	q.started = true
	q.closed = false
	workers := q.workers
	q.mu.Unlock()

	q.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go q.worker(ctx)
	}
}

// Enqueue adds a batch of items with an immutable options snapshot and returns the batch ID.
func (q *Queue) Enqueue(items []PlannedItem, opts optimizer.OptimizeOptions) (int64, []Job) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.nextBatch++
	batchID := q.nextBatch
	jobs := make([]Job, 0, len(items))
	for _, it := range items {
		q.nextJobID++
		j := Job{
			ID:         q.nextJobID,
			BatchID:    batchID,
			SourcePath: it.SourcePath,
			OutputPath: it.OutputPath,
			Options:    opts, // value copy = snapshot
			State:      StateQueued,
		}
		q.pending = append(q.pending, j)
		jobs = append(jobs, j)
	}
	q.cond.Broadcast()
	return batchID, jobs
}

// Cancel cancels running jobs immediately and drains pending jobs as canceled.
func (q *Queue) Cancel() {
	q.mu.Lock()
	cancel := q.cancelFunc
	canceled := make([]Job, len(q.pending))
	copy(canceled, q.pending)
	q.pending = nil
	q.cond.Broadcast()
	q.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if q.onRes != nil {
		for _, j := range canceled {
			j.State = StateCanceled
			q.onRes(JobResult{Job: j, Err: context.Canceled})
		}
	}
}

// WaitClose signals no more jobs will arrive and waits for all active workers to finish.
func (q *Queue) WaitClose() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
	q.wg.Wait()
}

func (q *Queue) lockOutputPath(path string) func() {
	key := filepath.Clean(path)
	q.pathMapMu.Lock()
	pm, ok := q.pathMuMap[key]
	if !ok {
		pm = &sync.Mutex{}
		q.pathMuMap[key] = pm
	}
	q.pathMapMu.Unlock()

	pm.Lock()
	return pm.Unlock
}

func (q *Queue) worker(ctx context.Context) {
	defer q.wg.Done()
	for {
		q.mu.Lock()
		for len(q.pending) == 0 && !q.closed && ctx.Err() == nil {
			q.cond.Wait()
		}
		if len(q.pending) == 0 && (q.closed || ctx.Err() != nil) {
			q.mu.Unlock()
			return
		}
		job := q.pending[0]
		q.pending = q.pending[1:]
		q.mu.Unlock()

		if ctx.Err() != nil {
			job.State = StateCanceled
			if q.onRes != nil {
				q.onRes(JobResult{Job: job, Err: ctx.Err()})
			}
			continue
		}

		unlock := q.lockOutputPath(job.OutputPath)
		job.State = StateRunning
		res, err := q.runFn(ctx, job, nil)
		unlock()

		if err != nil {
			if ctx.Err() != nil {
				job.State = StateCanceled
			} else {
				job.State = StateFailed
			}
		} else {
			job.State = StateCompleted
		}
		if q.onRes != nil {
			q.onRes(JobResult{Job: job, Result: res, Err: err})
		}
	}
}

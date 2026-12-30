package jobs

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
)

func TestQueueSerializesSameOutputAndIsolatesErrors(t *testing.T) {
	var mu sync.Mutex
	var results []JobResult
	var concurrentSameOut int32
	var maxConcurrentSameOut int32

	q := NewQueue(4, func(ctx context.Context, job Job, _ optimizer.ProgressFunc) (optimizer.OptimizeResult, error) {
		if job.OutputPath == "/out/same.jpg" {
			cur := atomic.AddInt32(&concurrentSameOut, 1)
			if cur > atomic.LoadInt32(&maxConcurrentSameOut) {
				atomic.StoreInt32(&maxConcurrentSameOut, cur)
			}
			time.Sleep(25 * time.Millisecond)
			atomic.AddInt32(&concurrentSameOut, -1)
		}
		if job.SourcePath == "/in/bad.jpg" {
			return optimizer.OptimizeResult{}, fmt.Errorf("corrupt JPEG")
		}
		return optimizer.OptimizeResult{
			SourcePath:    job.SourcePath,
			OutputPath:    job.OutputPath,
			OriginalBytes: 1000,
			OutputBytes:   300,
			SavedBytes:    700,
		}, nil
	}, func(res JobResult) {
		mu.Lock()
		results = append(results, res)
		mu.Unlock()
	})

	q.Start(context.Background())
	q.Enqueue([]PlannedItem{
		{SourcePath: "/in/a.jpg", OutputPath: "/out/same.jpg"},
		{SourcePath: "/in/b.jpg", OutputPath: "/out/same.jpg"},
		{SourcePath: "/in/bad.jpg", OutputPath: "/out/bad.jpg"},
		{SourcePath: "/in/good.jpg", OutputPath: "/out/good.jpg"},
	}, optimizer.DefaultOptimizeOptions())
	q.WaitClose()

	if maxConcurrentSameOut > 1 {
		t.Fatalf("same output path ran concurrently (%d times)", maxConcurrentSameOut)
	}
	if len(results) != 4 {
		t.Fatalf("expected 4 results, got %d", len(results))
	}

	var completed, failed int
	for _, r := range results {
		switch r.Job.State {
		case StateCompleted:
			completed++
		case StateFailed:
			failed++
		}
	}
	if completed != 3 || failed != 1 {
		t.Fatalf("expected 3 completed and 1 failed, got completed=%d failed=%d", completed, failed)
	}
}

func TestQueueCancelPreservesCompleted(t *testing.T) {
	var mu sync.Mutex
	var canceled int
	q := NewQueue(1, func(ctx context.Context, job Job, _ optimizer.ProgressFunc) (optimizer.OptimizeResult, error) {
		select {
		case <-ctx.Done():
			return optimizer.OptimizeResult{}, ctx.Err()
		case <-time.After(150 * time.Millisecond):
			return optimizer.OptimizeResult{}, nil
		}
	}, func(res JobResult) {
		if res.Job.State == StateCanceled {
			mu.Lock()
			canceled++
			mu.Unlock()
		}
	})

	q.Start(context.Background())
	q.Enqueue([]PlannedItem{
		{SourcePath: "/in/1.jpg", OutputPath: "/out/1.jpg"},
		{SourcePath: "/in/2.jpg", OutputPath: "/out/2.jpg"},
		{SourcePath: "/in/3.jpg", OutputPath: "/out/3.jpg"},
	}, optimizer.DefaultOptimizeOptions())
	time.Sleep(10 * time.Millisecond)
	q.Cancel()
	q.WaitClose()

	if canceled != 3 {
		t.Fatalf("expected 3 canceled jobs, got %d", canceled)
	}
}

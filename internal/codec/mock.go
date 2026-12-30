package codec

import (
	"context"
	"fmt"
	"os"
	"sync"
)

// MockEncoder writes deterministic dummy output files without external binaries.
type MockEncoder struct {
	mu      sync.Mutex
	Calls   []EncodeOptions
	SizeFn  func(opts EncodeOptions) int
	ErrorFn func(opts EncodeOptions) error
}

// Encode implements Encoder.
func (m *MockEncoder) Encode(ctx context.Context, src, dst string, opts EncodeOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	m.Calls = append(m.Calls, opts)
	errFn := m.ErrorFn
	sizeFn := m.SizeFn
	m.mu.Unlock()

	if errFn != nil {
		if err := errFn(opts); err != nil {
			return err
		}
	}

	size := opts.Quality * 1000
	if opts.Subsampling == Subsampling420 {
		size = int(float64(size) * 0.82)
	}
	if sizeFn != nil {
		size = sizeFn(opts)
	}
	if size < 1 {
		size = 1
	}

	payload := make([]byte, size)
	payload[0] = byte(opts.Quality)
	return os.WriteFile(dst, payload, 0o644)
}

// MockEvaluator returns deterministic scores without external binaries.
type MockEvaluator struct {
	mu      sync.Mutex
	Calls   int
	ScoreFn func(compressed string) (float64, error)
}

// Evaluate implements QualityEvaluator.
func (m *MockEvaluator) Evaluate(ctx context.Context, reference, compressed string) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	m.Calls++
	fn := m.ScoreFn
	m.mu.Unlock()

	if fn != nil {
		return fn(compressed)
	}

	data, err := os.ReadFile(compressed)
	if err != nil {
		return 0, fmt.Errorf("mock evaluator read failed: %w", err)
	}
	if len(data) == 0 {
		return 0, fmt.Errorf("empty candidate")
	}
	// Default monotonic-ish score from encoded quality byte.
	return float64(data[0]) + 2.0, nil
}

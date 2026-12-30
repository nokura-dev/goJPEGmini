package optimizer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
)

func TestSearchBestCandidateMeetsTargetAndRespectsBudget(t *testing.T) {
	tmp := t.TempDir()
	ref := filepath.Join(tmp, "ref.png")
	if err := os.WriteFile(ref, []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}

	enc := &codec.MockEncoder{}
	ev := &codec.MockEvaluator{}

	opts := OptimizeOptions{
		MaxLongEdge:      1600,
		TargetScore:      90.0,
		MaxAttempts:      32,
		ProgressiveLevel: 2,
	}
	res, err := SearchBestCandidate(context.Background(), ref, tmp, enc, ev, opts, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.TargetMet {
		t.Fatalf("expected TargetMet=true, got false (best=%.2f)", res.Best.Score)
	}
	if res.Attempts > opts.MaxAttempts {
		t.Fatalf("exceeded max attempts: %d > %d", res.Attempts, opts.MaxAttempts)
	}
	if res.Best.Subsampling != codec.Subsampling420 {
		t.Fatalf("expected smaller 420 candidate to win, got %s", res.Best.Subsampling)
	}
	if res.Best.Score < 90.0 {
		t.Fatalf("best score below target: %.2f", res.Best.Score)
	}
}

func TestSearchBestCandidateTargetNotMet(t *testing.T) {
	tmp := t.TempDir()
	ref := filepath.Join(tmp, "ref.png")
	if err := os.WriteFile(ref, []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}

	enc := &codec.MockEncoder{}
	ev := &codec.MockEvaluator{
		ScoreFn: func(compressed string) (float64, error) {
			data, _ := os.ReadFile(compressed)
			return float64(data[0]) * 0.8, nil // max 80.0 at Q=100
		},
	}

	res, err := SearchBestCandidate(context.Background(), ref, tmp, enc, ev, OptimizeOptions{
		TargetScore: 90.0,
		MaxAttempts: 16,
	}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.TargetMet {
		t.Fatal("expected TargetMet=false")
	}
	if len(res.Warnings) == 0 {
		t.Fatal("expected warning when target not met")
	}
	if res.Best.Quality != 100 {
		t.Fatalf("expected highest score Q=100, got Q=%d", res.Best.Quality)
	}
}

func TestSearchBestCandidateAllFailed(t *testing.T) {
	tmp := t.TempDir()
	ref := filepath.Join(tmp, "ref.png")
	if err := os.WriteFile(ref, []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}

	enc := &codec.MockEncoder{
		ErrorFn: func(opts codec.EncodeOptions) error {
			return fmt.Errorf("encode boom")
		},
	}
	ev := &codec.MockEvaluator{}

	_, err := SearchBestCandidate(context.Background(), ref, tmp, enc, ev, OptimizeOptions{
		MaxAttempts: 8,
	}, nil)
	if err == nil {
		t.Fatal("expected error when all candidates fail")
	}
}

func TestSearchBestCandidateCanceled(t *testing.T) {
	tmp := t.TempDir()
	ref := filepath.Join(tmp, "ref.png")
	if err := os.WriteFile(ref, []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := SearchBestCandidate(ctx, ref, tmp, &codec.MockEncoder{}, &codec.MockEvaluator{}, OptimizeOptions{}, nil)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
}

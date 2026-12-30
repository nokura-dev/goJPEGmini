package stats

import (
	"math"
	"path/filepath"
	"testing"
)

func TestStatsSignedSavingsAndBatchRate(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "stats.json")
	store := NewStore(path, Default())

	// Normal reduction: 1000 -> 300 (+700 saved)
	if _, err := store.RecordSuccess(1000, 300); err != nil {
		t.Fatal(err)
	}
	// Size increase: 500 -> 600 (-100 saved)
	if _, err := store.RecordSuccess(500, 600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordFailure(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordCanceled(); err != nil {
		t.Fatal(err)
	}

	snap := store.Snapshot()
	if snap.TotalPhotos != 2 {
		t.Fatalf("got %d photos, want 2", snap.TotalPhotos)
	}
	if snap.TotalSavedBytes != 600 {
		t.Fatalf("got %d saved, want 600", snap.TotalSavedBytes)
	}
	// Batch rate = 600 / 1500 = 0.40 (NOT average of 0.70 and -0.20 = 0.25!)
	if math.Abs(snap.ReductionRate()-0.40) > 1e-9 {
		t.Fatalf("got reduction rate %.4f, want 0.40", snap.ReductionRate())
	}
	if snap.FailedCount != 1 || snap.CanceledCount != 1 {
		t.Fatalf("unexpected failure/cancel counts: %+v", snap)
	}

	// Reload from disk.
	loaded, recovered, _, err := Load(path)
	if err != nil || recovered {
		t.Fatalf("reload failed: recovered=%v err=%v", recovered, err)
	}
	if loaded != snap {
		t.Fatalf("reloaded %+v != snapshot %+v", loaded, snap)
	}

	// Reset clears everything.
	reset, err := store.Reset()
	if err != nil {
		t.Fatal(err)
	}
	if reset.TotalPhotos != 0 || reset.TotalSavedBytes != 0 || reset.FailedCount != 0 || reset.CanceledCount != 0 {
		t.Fatalf("expected zeroed stats after reset, got %+v", reset)
	}
}

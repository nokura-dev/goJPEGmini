package jobs

import "testing"

func TestResolveWorkerCountAuto(t *testing.T) {
	got := ResolveWorkerCount(0)
	if got < 1 {
		t.Fatalf("ResolveWorkerCount(0) = %d, want >= 1", got)
	}
	t.Logf("detected P-cores / auto workers: %d", got)
	if gotExplicit := ResolveWorkerCount(3); gotExplicit != 3 {
		t.Fatalf("ResolveWorkerCount(3) = %d, want 3", gotExplicit)
	}
}

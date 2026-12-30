package jobs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanInputsHierarchyAndSafety(t *testing.T) {
	tmp := t.TempDir()
	photos := filepath.Join(tmp, "Photos")
	tokyo := filepath.Join(photos, "Tokyo")
	out := filepath.Join(photos, "Optimized") // inside input tree!
	if err := os.MkdirAll(tokyo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	f1 := filepath.Join(tokyo, "IMG_001.jpg")
	f2 := filepath.Join(tokyo, "IMG_002.JPEG")
	nonJPG := filepath.Join(tokyo, "notes.txt")
	inOut := filepath.Join(out, "already.jpg")
	direct := filepath.Join(tmp, "single.JPG")
	for _, p := range []string{f1, f2, nonJPG, inOut, direct} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Symlink directory must be skipped.
	linkDir := filepath.Join(photos, "LinkToTokyo")
	_ = os.Symlink(tokyo, linkDir)

	res, err := ScanInputs([]string{photos, direct}, out)
	if err != nil {
		t.Fatalf("ScanInputs failed: %v", err)
	}
	if len(res.Items) != 3 {
		t.Fatalf("expected 3 items (IMG_001.jpg, IMG_002.JPEG, single.JPG), got %d: %+v (warnings=%v)",
			len(res.Items), res.Items, res.Warnings)
	}

	want0 := filepath.Join(out, "Photos", "Tokyo", "IMG_001.jpg")
	want1 := filepath.Join(out, "Photos", "Tokyo", "IMG_002.JPEG")
	want2 := filepath.Join(out, "single.JPG")
	if res.Items[0].OutputPath != want0 {
		t.Fatalf("item 0 out = %s, want %s", res.Items[0].OutputPath, want0)
	}
	if res.Items[1].OutputPath != want1 {
		t.Fatalf("item 1 out = %s, want %s", res.Items[1].OutputPath, want1)
	}
	if res.Items[2].OutputPath != want2 {
		t.Fatalf("item 2 out = %s, want %s", res.Items[2].OutputPath, want2)
	}
}

func TestScanInputsRejectsIdenticalRoot(t *testing.T) {
	dir := t.TempDir()
	if _, err := ScanInputs([]string{dir}, dir); err == nil {
		t.Fatal("expected error when input root == output root")
	}
}

func TestScanInputsSameBatchCollisionPreservesOrder(t *testing.T) {
	tmp := t.TempDir()
	d1 := filepath.Join(tmp, "a", "Photos")
	d2 := filepath.Join(tmp, "b", "Photos")
	out := filepath.Join(tmp, "out")
	_ = os.MkdirAll(d1, 0o755)
	_ = os.MkdirAll(d2, 0o755)
	f1 := filepath.Join(d1, "same.jpg")
	f2 := filepath.Join(d2, "same.jpg")
	_ = os.WriteFile(f1, []byte("1"), 0o644)
	_ = os.WriteFile(f2, []byte("2"), 0o644)

	res, err := ScanInputs([]string{d1, d2}, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 {
		t.Fatalf("expected 2 items in arrival order, got %d", len(res.Items))
	}
	if res.Items[0].OutputPath != res.Items[1].OutputPath {
		t.Fatalf("expected identical collision target path, got %s vs %s",
			res.Items[0].OutputPath, res.Items[1].OutputPath)
	}
}

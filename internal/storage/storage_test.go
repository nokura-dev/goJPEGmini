package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckNotSameFile(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "orig.jpg")
	if err := os.WriteFile(src, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := CheckNotSameFile(src, src); err == nil {
		t.Fatal("expected error for identical paths")
	}

	hardlink := filepath.Join(tmp, "hardlink.jpg")
	if err := os.Link(src, hardlink); err != nil {
		t.Fatalf("create hardlink: %v", err)
	}
	if err := CheckNotSameFile(src, hardlink); err == nil {
		t.Fatal("expected error for hard link to source")
	}

	dst := filepath.Join(tmp, "out.jpg")
	if err := CheckNotSameFile(src, dst); err != nil {
		t.Fatalf("unexpected error for distinct output: %v", err)
	}
}

func TestAtomicCopyFileOverwritesAndPreservesOnError(t *testing.T) {
	tmp := t.TempDir()
	dst := filepath.Join(tmp, "existing.jpg")
	if err := os.WriteFile(dst, []byte("old-content"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Failure before replace must leave existing file intact.
	if err := AtomicCopyFile(filepath.Join(tmp, "does-not-exist.jpg"), dst); err == nil {
		t.Fatal("expected error for missing source")
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "old-content" {
		t.Fatalf("existing file was corrupted: got %q", string(got))
	}

	// Valid replacement succeeds even when output is larger than previous/source.
	cand := filepath.Join(tmp, "cand.jpg")
	larger := "new-much-larger-content-0123456789"
	if err := os.WriteFile(cand, []byte(larger), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AtomicCopyFile(cand, dst); err != nil {
		t.Fatalf("AtomicCopyFile failed: %v", err)
	}
	got, _ = os.ReadFile(dst)
	if string(got) != larger {
		t.Fatalf("got %q, want %q", string(got), larger)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("expected perm 0644, got %04o", info.Mode().Perm())
	}
}

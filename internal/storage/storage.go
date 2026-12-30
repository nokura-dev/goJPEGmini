package storage

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// CheckNotSameFile rejects saving output over the original source file,
// checking both normalized absolute paths and filesystem identity (hard links, etc.).
func CheckNotSameFile(src, dst string) error {
	srcAbs, err := filepath.Abs(src)
	if err != nil {
		return fmt.Errorf("resolve source path: %w", err)
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf("resolve output path: %w", err)
	}
	srcClean := filepath.Clean(srcAbs)
	dstClean := filepath.Clean(dstAbs)
	if srcClean == dstClean {
		return fmt.Errorf("refusing to overwrite source file: %s", dst)
	}

	srcInfo, srcErr := os.Stat(srcClean)
	dstInfo, dstErr := os.Stat(dstClean)
	if srcErr == nil && dstErr == nil && os.SameFile(srcInfo, dstInfo) {
		return fmt.Errorf("refusing to overwrite same underlying file (hard link/alias): %s", dst)
	}
	return nil
}

// AtomicCopyFile copies srcPath to a temporary file in dstPath's directory,
// fsyncs it, and atomically replaces dstPath without deleting dstPath first.
func AtomicCopyFile(srcPath, dstPath string) error {
	dstDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open candidate: %w", err)
	}
	defer src.Close()

	tmp, err := os.CreateTemp(dstDir, ".gojpegmini-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("atomic replace failed: %w", err)
	}
	cleanup = false
	return nil
}

// AtomicWriteFile writes data to a temporary file in dstPath's directory,
// sets mode 0644, fsyncs, and atomically replaces dstPath.
func AtomicWriteFile(dstPath string, data []byte) error {
	dstDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	tmp, err := os.CreateTemp(dstDir, ".gojpegmini-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("atomic replace failed: %w", err)
	}
	cleanup = false
	return nil
}

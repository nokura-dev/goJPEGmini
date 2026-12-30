package jobs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nokura-dev/goJPEGmini/internal/storage"
)

// PlannedItem maps one validated JPEG input to its safe output destination.
type PlannedItem struct {
	SourcePath string
	OutputPath string
}

// ScanResult holds resolved items and any skipped/warning messages.
type ScanResult struct {
	Items    []PlannedItem
	Warnings []string
}

// IsJPEGExtension checks .jpg / .jpeg case-insensitively.
func IsJPEGExtension(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".jpg" || ext == ".jpeg"
}

// ScanInputs recursively expands input files/folders and computes safe output paths
// preserving the dropped root folder name and relative directory hierarchy.
// Direct files are placed directly under outputDir.
// Same-batch output collisions keep deterministic arrival order (last-write-wins),
// while protecting all original input files from ever being overwritten.
func ScanInputs(inputs []string, outputDir string) (ScanResult, error) {
	if strings.TrimSpace(outputDir) == "" {
		return ScanResult{}, fmt.Errorf("output directory is empty")
	}
	outAbs, err := filepath.Abs(outputDir)
	if err != nil {
		return ScanResult{}, fmt.Errorf("resolve output directory: %w", err)
	}
	outClean := filepath.Clean(outAbs)

	var res ScanResult
	sourceSet := make(map[string]struct{})

	addItem := func(srcAbs, outPath string) {
		outCleanPath := filepath.Clean(outPath)
		// Ensure output path stays inside outClean (no traversal escape).
		rel, err := filepath.Rel(outClean, outCleanPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped output escaping root: %s", outCleanPath))
			return
		}
		if err := storage.CheckNotSameFile(srcAbs, outCleanPath); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped unsafe overwrite (%s): %v", srcAbs, err))
			return
		}
		sourceSet[srcAbs] = struct{}{}
		res.Items = append(res.Items, PlannedItem{
			SourcePath: srcAbs,
			OutputPath: outCleanPath,
		})
	}

	for _, input := range inputs {
		info, err := os.Lstat(input)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped unreadable path (%s): %v", input, err))
			continue
		}
		// Do not follow symlinked files or directories (prevents loops / escapes).
		if info.Mode()&os.ModeSymlink != 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped symlink: %s", input))
			continue
		}

		srcAbs, err := filepath.Abs(input)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped path (%s): %v", input, err))
			continue
		}
		srcAbs = filepath.Clean(srcAbs)

		if !info.IsDir() {
			if !IsJPEGExtension(srcAbs) {
				continue
			}
			dst := filepath.Join(outClean, filepath.Base(srcAbs))
			addItem(srcAbs, dst)
			continue
		}

		// Reject when input root equals output root.
		if srcAbs == outClean {
			return ScanResult{}, fmt.Errorf("output directory must not be identical to input root: %s", outClean)
		}

		rootName := filepath.Base(srcAbs)
		walkErr := filepath.WalkDir(srcAbs, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("walk error (%s): %v", path, err))
				return nil
			}
			cleanPath := filepath.Clean(path)
			// Skip output subtree if outputDir lives inside the input tree.
			if cleanPath == outClean {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			// Never follow symlinked directories or files.
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					res.Warnings = append(res.Warnings, fmt.Sprintf("skipped symlink directory: %s", cleanPath))
					return filepath.SkipDir
				}
				res.Warnings = append(res.Warnings, fmt.Sprintf("skipped symlink file: %s", cleanPath))
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if !IsJPEGExtension(cleanPath) {
				return nil
			}

			rel, err := filepath.Rel(srcAbs, cleanPath)
			if err != nil {
				return nil
			}
			dst := filepath.Join(outClean, rootName, rel)
			addItem(cleanPath, dst)
			return nil
		})
		if walkErr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("walk failed (%s): %v", srcAbs, walkErr))
		}
	}

	// Ensure no output path collides with any other input original in the same batch.
	filtered := make([]PlannedItem, 0, len(res.Items))
	for _, item := range res.Items {
		if _, collides := sourceSet[item.OutputPath]; collides {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped output colliding with another input original: %s", item.OutputPath))
			continue
		}
		filtered = append(filtered, item)
	}
	res.Items = filtered
	return res, nil
}

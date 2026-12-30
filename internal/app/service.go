package app

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// MetadataMode defines how image metadata is handled.
type MetadataMode string

const (
	MetadataKeep      MetadataMode = "keep"
	MetadataRemoveGPS MetadataMode = "remove_gps"
	MetadataStrip     MetadataMode = "strip"
)

// Settings mirrors the planned config.json structure.
type Settings struct {
	OutputDirectory string       `json:"outputDirectory"`
	MaxLongEdge     int          `json:"maxLongEdge"`
	TargetScore     int          `json:"targetScore"`
	MetadataMode    MetadataMode `json:"metadataMode"`
}

// Statistics tracks cumulative results across completed runs.
type Statistics struct {
	TotalSavedBytes int64 `json:"totalSavedBytes"`
	TotalPhotos     int   `json:"totalPhotos"`
}

// AddFilesResult reports how AddFiles handled a drop/selection request.
type AddFilesResult struct {
	Status  string `json:"status"` // "started" | "awaiting_output" | "empty" | "queued"
	Count   int    `json:"count"`
	Message string `json:"message,omitempty"`
}

// ProgressEvent is emitted during mock/real batch processing.
type ProgressEvent struct {
	BatchID       int     `json:"batchId"`
	State         string  `json:"state"` // "processing"
	Processed     int     `json:"processed"`
	Total         int     `json:"total"`
	Fraction      float64 `json:"fraction"`      // 0..1 progress
	ReductionRate float64 `json:"reductionRate"` // signed ratio, e.g. 0.42 or -0.05
	SavedBytes    int64   `json:"savedBytes"`    // signed bytes (original - output)
	CurrentFile   string  `json:"currentFile"`
	Errors        int     `json:"errors"`
}

// BatchCompletedEvent is emitted when a batch finishes or is canceled.
type BatchCompletedEvent struct {
	BatchID       int     `json:"batchId"`
	State         string  `json:"state"` // "completed" | "canceled" | "error"
	Processed     int     `json:"processed"`
	Total         int     `json:"total"`
	ReductionRate float64 `json:"reductionRate"`
	SavedBytes    int64   `json:"savedBytes"`
	Errors        int     `json:"errors"`
	Warnings      int     `json:"warnings"`
	Message       string  `json:"message,omitempty"`
}

func init() {
	application.RegisterEvent[ProgressEvent]("job:progress")
	application.RegisterEvent[BatchCompletedEvent]("batch:completed")
	application.RegisterEvent[[]string]("files:dropped")
	application.RegisterEvent[Settings]("settings:updated")
	application.RegisterEvent[Statistics]("stats:updated")
}

// Service exposes the Go API to the Wails v3 frontend.
// In Phase 0 it implements native dialogs, window controls, and mock processing
// without depending on native codec binaries.
type Service struct {
	mu      sync.Mutex
	app     *application.App
	window  *application.WebviewWindow
	batchID int

	settings Settings
	stats    Statistics

	processing bool
	cancelFunc context.CancelFunc
}

// NewService creates a Service with default Phase 0 state.
func NewService() *Service {
	return &Service{
		settings: Settings{
			OutputDirectory: "", // Initial value is blank per SPEC.md
			MaxLongEdge:     1600,
			TargetScore:     90,
			MetadataMode:    MetadataKeep,
		},
		stats: Statistics{
			TotalSavedBytes: 0,
			TotalPhotos:     0,
		},
	}
}

// Attach wires the Wails app and main window instances after creation.
func (s *Service) Attach(app *application.App, window *application.WebviewWindow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.app = app
	s.window = window
}

// GetSettings returns the current settings snapshot.
func (s *Service) GetSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// SaveSettings validates and updates settings in memory (persisted in Phase 2).
func (s *Service) SaveSettings(next Settings) (Settings, error) {
	if next.MaxLongEdge < 1 {
		return s.GetSettings(), fmt.Errorf("maxLongEdge must be a positive integer")
	}
	if next.TargetScore != 80 && next.TargetScore != 90 && next.TargetScore != 95 {
		if next.TargetScore < 1 || next.TargetScore > 100 {
			return s.GetSettings(), fmt.Errorf("targetScore must be between 1 and 100")
		}
	}
	switch next.MetadataMode {
	case MetadataKeep, MetadataRemoveGPS, MetadataStrip:
	default:
		return s.GetSettings(), fmt.Errorf("invalid metadataMode: %s", next.MetadataMode)
	}

	s.mu.Lock()
	s.settings = next
	app := s.app
	s.mu.Unlock()

	if app != nil {
		app.Event.Emit("settings:updated", next)
	}
	return next, nil
}

// GetStatistics returns the current cumulative statistics.
func (s *Service) GetStatistics() Statistics {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// ResetStatistics clears cumulative statistics.
func (s *Service) ResetStatistics() Statistics {
	s.mu.Lock()
	s.stats = Statistics{}
	stats := s.stats
	app := s.app
	s.mu.Unlock()

	if app != nil {
		app.Event.Emit("stats:updated", stats)
	}
	return stats
}

// SelectOutputFolder opens the native directory chooser and saves the selected folder.
func (s *Service) SelectOutputFolder() (string, error) {
	s.mu.Lock()
	app := s.app
	win := s.window
	currentDir := s.settings.OutputDirectory
	s.mu.Unlock()

	if app == nil {
		return "", fmt.Errorf("application is not initialized")
	}

	dialog := app.Dialog.OpenFile().
		SetTitle("Select Output Folder").
		CanChooseFiles(false).
		CanChooseDirectories(true).
		CanCreateDirectories(true)
	if win != nil {
		dialog.AttachToWindow(win)
	}
	if currentDir != "" {
		dialog.SetDirectory(currentDir)
	}

	dir, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if dir == "" {
		return "", nil
	}

	s.mu.Lock()
	s.settings.OutputDirectory = dir
	updated := s.settings
	s.mu.Unlock()

	app.Event.Emit("settings:updated", updated)
	return dir, nil
}

// SelectFiles opens the native multi-file JPEG chooser and starts processing if output is set.
func (s *Service) SelectFiles() ([]string, error) {
	s.mu.Lock()
	app := s.app
	win := s.window
	s.mu.Unlock()

	if app == nil {
		return nil, fmt.Errorf("application is not initialized")
	}

	dialog := app.Dialog.OpenFile().
		SetTitle("Select JPEG Files").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("JPEG Images (*.jpg; *.jpeg)", "*.jpg;*.jpeg;*.JPG;*.JPEG")
	if win != nil {
		dialog.AttachToWindow(win)
	}

	files, err := dialog.PromptForMultipleSelection()
	if err != nil {
		return nil, err
	}
	return files, nil
}

// AddFiles scans dropped/selected paths recursively for JPEG files and starts mock processing.
func (s *Service) AddFiles(paths []string) AddFilesResult {
	if len(paths) == 0 {
		return AddFilesResult{Status: "empty", Message: "No files or folders provided."}
	}

	s.mu.Lock()
	outDir := s.settings.OutputDirectory
	s.mu.Unlock()

	if strings.TrimSpace(outDir) == "" {
		return AddFilesResult{
			Status:  "awaiting_output",
			Count:   len(paths),
			Message: "Select an output folder before optimizing.",
		}
	}

	if _, err := os.Stat(outDir); err != nil {
		return AddFilesResult{
			Status:  "awaiting_output",
			Count:   len(paths),
			Message: "Output folder is unavailable. Please select a valid folder.",
		}
	}

	jpegs := collectJPEGs(paths)
	if len(jpegs) == 0 {
		return AddFilesResult{
			Status:  "empty",
			Count:   0,
			Message: "No .jpg or .jpeg files found.",
		}
	}

	s.startMockBatch(jpegs, "normal")
	return AddFilesResult{
		Status: "started",
		Count:  len(jpegs),
	}
}

// SimulateBatch runs a Phase 0 mock batch to test UI states:
// mode can be "normal", "negative" (size increase), or "error".
func (s *Service) SimulateBatch(mode string) AddFilesResult {
	var files []string
	switch mode {
	case "negative":
		files = []string{
			"IMG_1001.jpg", "IMG_1002.jpg", "IMG_1003.jpg", "IMG_1004.jpg",
			"IMG_1005.jpg", "IMG_1006.jpg",
		}
	case "error":
		files = []string{
			"DSC_0101.JPG", "corrupt_sample.jpg", "DSC_0103.JPG",
			"cmyk_no_icc.jpg", "DSC_0105.JPG", "DSC_0106.JPG",
		}
	default:
		mode = "normal"
		files = make([]string, 24)
		for i := range files {
			files[i] = fmt.Sprintf("IMG_%04d.jpg", i+1)
		}
	}

	s.startMockBatch(files, mode)
	return AddFilesResult{Status: "started", Count: len(files)}
}

// CancelProcessing cancels the active batch immediately.
func (s *Service) CancelProcessing() {
	s.mu.Lock()
	cancel := s.cancelFunc
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// OpenOutputFolder opens the configured output directory in the OS file manager.
func (s *Service) OpenOutputFolder() error {
	s.mu.Lock()
	dir := s.settings.OutputDirectory
	s.mu.Unlock()

	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("output folder is not set")
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", dir)
	case "windows":
		cmd = exec.Command("explorer", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}

// WindowMinimize minimizes the main frameless window.
func (s *Service) WindowMinimize() {
	s.mu.Lock()
	win := s.window
	s.mu.Unlock()
	if win != nil {
		win.Minimise()
	}
}

// WindowToggleMaximise toggles maximized state on the main frameless window.
func (s *Service) WindowToggleMaximise() {
	s.mu.Lock()
	win := s.window
	s.mu.Unlock()
	if win != nil {
		win.ToggleMaximise()
	}
}

// WindowClose cancels active work immediately and closes the main window.
func (s *Service) WindowClose() {
	s.CancelProcessing()
	s.mu.Lock()
	win := s.window
	s.mu.Unlock()
	if win != nil {
		win.Close()
	}
}

func (s *Service) startMockBatch(files []string, mode string) {
	s.mu.Lock()
	if s.cancelFunc != nil {
		s.cancelFunc()
	}
	s.batchID++
	batchID := s.batchID
	ctx, cancel := context.WithCancel(context.Background())
	s.cancelFunc = cancel
	s.processing = true
	app := s.app
	s.mu.Unlock()

	go func() {
		total := len(files)
		var origTotal int64
		var savedTotal int64
		var errCount int
		var processed int

		for i, name := range files {
			select {
			case <-ctx.Done():
				s.finishBatch(batchID, "canceled", processed, total, origTotal, savedTotal, errCount, 0, "Canceled by user.")
				return
			case <-time.After(110 * time.Millisecond):
			}

			processed = i + 1
			var origBytes int64 = 6_800_000
			var savedBytes int64

			switch mode {
			case "negative":
				origBytes = 1_200_000
				savedBytes = -420_000 // -0.42 MB per file (size increase test)
			case "error":
				if i == 1 || i == 3 {
					errCount++
					savedBytes = 0
					origBytes = 0
				} else {
					savedBytes = 3_950_000
				}
			default:
				savedBytes = 5_350_833 // ~78% reduction on 24 photos (~128.42 MB)
			}

			origTotal += origBytes
			savedTotal += savedBytes

			var rate float64
			if origTotal > 0 {
				rate = float64(savedTotal) / float64(origTotal)
			}

			if app != nil {
				app.Event.Emit("job:progress", ProgressEvent{
					BatchID:       batchID,
					State:         "processing",
					Processed:     processed,
					Total:         total,
					Fraction:      float64(processed) / float64(total),
					ReductionRate: rate,
					SavedBytes:    savedTotal,
					CurrentFile:   filepath.Base(name),
					Errors:        errCount,
				})
			}
		}

		state := "completed"
		msg := ""
		if errCount > 0 {
			msg = fmt.Sprintf("Completed with %d error(s).", errCount)
		}
		s.finishBatch(batchID, state, processed, total, origTotal, savedTotal, errCount, 0, msg)
	}()
}

func (s *Service) finishBatch(
	batchID int,
	state string,
	processed, total int,
	origTotal, savedTotal int64,
	errCount, warnCount int,
	msg string,
) {
	var rate float64
	if origTotal > 0 {
		rate = float64(savedTotal) / float64(origTotal)
	}

	s.mu.Lock()
	// Update cumulative stats only for succeeded items
	succeeded := processed - errCount
	if succeeded > 0 {
		s.stats.TotalSavedBytes += savedTotal
		s.stats.TotalPhotos += succeeded
	}
	stats := s.stats
	if s.batchID == batchID {
		s.processing = false
		s.cancelFunc = nil
	}
	app := s.app
	s.mu.Unlock()

	if app != nil {
		app.Event.Emit("stats:updated", stats)
		app.Event.Emit("batch:completed", BatchCompletedEvent{
			BatchID:       batchID,
			State:         state,
			Processed:     processed,
			Total:         total,
			ReductionRate: rate,
			SavedBytes:    savedTotal,
			Errors:        errCount,
			Warnings:      warnCount,
			Message:       msg,
		})
	}
}

func collectJPEGs(paths []string) []string {
	var result []string
	seen := make(map[string]struct{})

	addIfJPEG := func(p string) {
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".jpg" && ext != ".jpeg" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		if _, ok := seen[abs]; ok {
			return
		}
		seen[abs] = struct{}{}
		result = append(result, abs)
	}

	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !info.IsDir() {
			addIfJPEG(p)
			continue
		}
		_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() {
				addIfJPEG(path)
			}
			return nil
		})
	}
	return result
}

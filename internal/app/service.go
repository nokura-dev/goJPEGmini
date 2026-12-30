package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/config"
	"github.com/nokura-dev/goJPEGmini/internal/jobs"
	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
	"github.com/nokura-dev/goJPEGmini/internal/stats"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// MetadataMode defines how image metadata is handled.
type MetadataMode string

const (
	MetadataKeep      MetadataMode = "keep"
	MetadataRemoveGPS MetadataMode = "remove_gps"
	MetadataStrip     MetadataMode = "strip"
)

// Settings mirrors the persisted configuration exposed to the frontend.
type Settings struct {
	OutputDirectory string       `json:"outputDirectory"`
	MaxLongEdge     int          `json:"maxLongEdge"`
	TargetScore     int          `json:"targetScore"`
	MetadataMode    MetadataMode `json:"metadataMode"`
}

// Statistics exposes cumulative persisted statistics to the frontend.
type Statistics struct {
	TotalSavedBytes int64 `json:"totalSavedBytes"`
	TotalPhotos     int   `json:"totalPhotos"`
	FailedCount     int   `json:"failedCount"`
	CanceledCount   int   `json:"canceledCount"`
}

// AddFilesResult reports how AddFiles handled a drop/selection request.
type AddFilesResult struct {
	Status  string `json:"status"` // "started" | "awaiting_output" | "empty" | "queued" | "error"
	Count   int    `json:"count"`
	Message string `json:"message,omitempty"`
}

// ProgressEvent is emitted during real batch processing.
type ProgressEvent struct {
	BatchID       int     `json:"batchId"`
	State         string  `json:"state"` // "processing"
	Processed     int     `json:"processed"`
	Total         int     `json:"total"`
	Fraction      float64 `json:"fraction"`      // 0..1 progress
	ReductionRate float64 `json:"reductionRate"` // signed ratio (saved / orig)
	SavedBytes    int64   `json:"savedBytes"`    // signed bytes (orig - out)
	CurrentFile   string  `json:"currentFile"`
	Errors        int     `json:"errors"`
}

// BatchCompletedEvent is emitted when all active jobs finish or are canceled.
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

// EngineStatus describes whether bundled native tools are available.
type EngineStatus struct {
	Ready       bool   `json:"ready"`
	Message     string `json:"message"`
	WorkerCores int    `json:"workerCores"`
}

// ThumbnailEvent carries a lightweight completed-photo thumbnail for the animated stack.
type ThumbnailEvent struct {
	BatchID  int    `json:"batchId"`
	FileName string `json:"fileName"`
	DataURL  string `json:"dataUrl"`
}

func init() {
	application.RegisterEvent[ProgressEvent]("job:progress")
	application.RegisterEvent[BatchCompletedEvent]("batch:completed")
	application.RegisterEvent[ThumbnailEvent]("job:thumbnail")
	application.RegisterEvent[[]string]("files:dropped")
	application.RegisterEvent[Settings]("settings:updated")
	application.RegisterEvent[Statistics]("stats:updated")
}

// Service bridges the Wails v3 GUI to the independent optimizer, jobs, config, and stats packages.
type Service struct {
	mu      sync.Mutex
	app     *application.App
	window  *application.WebviewWindow

	configPath string
	cfg        config.Config
	statsStore *stats.Store

	opt          *optimizer.Optimizer
	engineStatus EngineStatus

	queue      *jobs.Queue
	activeCtx  context.Context
	batchID    int
	processing bool
	canceled   bool

	batchTotal     int
	batchProcessed int
	batchErrors    int
	batchWarnings  int
	batchOrigBytes int64
	batchSaved     int64
	batchMaxFrac   float64
	inFlightFrac   map[int64]float64
	lastEmitTime   time.Time
}

// NewService initializes config, stats, and native codec resolution.
func NewService() *Service {
	cfgPath, _ := config.DefaultPath()
	loadedCfg := config.Default()
	if cfgPath != "" {
		if c, _, _, err := config.Load(cfgPath); err == nil {
			loadedCfg = c
		}
	}

	statsPath, _ := stats.DefaultPath()
	loadedStats := stats.Default()
	if statsPath != "" {
		if st, _, _, err := stats.Load(statsPath); err == nil {
			loadedStats = st
		}
	}

	opt, status := buildOptimizer()

	return &Service{
		configPath:   cfgPath,
		cfg:          loadedCfg,
		statsStore:   stats.NewStore(statsPath, loadedStats),
		opt:          opt,
		engineStatus: status,
		inFlightFrac: make(map[int64]float64),
	}
}

func buildOptimizer() (*optimizer.Optimizer, EngineStatus) {
	cores := jobs.ResolveWorkerCount(0)
	opt, info, err := optimizer.NewDefaultOptimizer(optimizer.EngineConfig{
		AllowPATHFallback: true,
		UseExternalDecode: false, // Go stdlib JPEG decode directly to *image.YCbCr avoids temp PNG overhead
		UseButteraugli:    false,
		UseHelper:         true,
	})
	if err != nil {
		return nil, EngineStatus{Ready: false, Message: err.Error(), WorkerCores: cores}
	}
	statusMsg := "Jpegli + SSIMULACRA2 ready"
	if info.HasHelper {
		statusMsg = "In-memory helper ready (fast mode)"
	}
	return opt, EngineStatus{Ready: true, Message: statusMsg, WorkerCores: cores}
}

// Attach wires the Wails app and main window instances after creation.
func (s *Service) Attach(app *application.App, window *application.WebviewWindow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.app = app
	s.window = window
}

// GetEngineStatus returns readiness of the bundled native codec tools.
func (s *Service) GetEngineStatus() EngineStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.engineStatus
}

// GetSettings returns the current settings snapshot.
func (s *Service) GetSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cfgToSettings(s.cfg)
}

// SaveSettings validates, updates, and atomically persists settings.
func (s *Service) SaveSettings(next Settings) (Settings, error) {
	if next.MaxLongEdge < 1 {
		return s.GetSettings(), fmt.Errorf("maxLongEdge must be a positive integer")
	}
	if next.TargetScore < 1 || next.TargetScore > 100 {
		return s.GetSettings(), fmt.Errorf("targetScore must be between 1 and 100")
	}
	if !optimizer.MetadataMode(next.MetadataMode).IsValid() {
		return s.GetSettings(), fmt.Errorf("invalid metadataMode: %s", next.MetadataMode)
	}

	s.mu.Lock()
	updatedCfg := s.cfg
	updatedCfg.Export.Directory = next.OutputDirectory
	updatedCfg.Resize.MaxLongEdge = next.MaxLongEdge
	updatedCfg.Optimization.TargetScore = float64(next.TargetScore)
	updatedCfg.Metadata.Mode = optimizer.MetadataMode(next.MetadataMode)
	cfgPath := s.configPath
	app := s.app
	s.cfg = updatedCfg
	s.mu.Unlock()

	if cfgPath != "" {
		if err := config.Save(cfgPath, updatedCfg); err != nil {
			return next, err
		}
	}
	if app != nil {
		app.Event.Emit("settings:updated", next)
	}
	return next, nil
}

// GetStatistics returns the persisted cumulative statistics.
func (s *Service) GetStatistics() Statistics {
	return statsToDTO(s.statsStore.Snapshot())
}

// ResetStatistics clears persisted cumulative statistics.
func (s *Service) ResetStatistics() Statistics {
	st, _ := s.statsStore.Reset()
	dto := statsToDTO(st)

	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app != nil {
		app.Event.Emit("stats:updated", dto)
	}
	return dto
}

// SelectOutputFolder opens the native directory chooser and saves the selected folder.
func (s *Service) SelectOutputFolder() (string, error) {
	s.mu.Lock()
	app := s.app
	win := s.window
	currentDir := s.cfg.Export.Directory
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
	s.cfg.Export.Directory = dir
	updated := cfgToSettings(s.cfg)
	cfgPath := s.configPath
	s.mu.Unlock()

	if cfgPath != "" {
		_ = config.Save(cfgPath, s.cfg)
	}
	app.Event.Emit("settings:updated", updated)
	return dir, nil
}

// SelectFiles opens the native multi-file JPEG chooser.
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

	return dialog.PromptForMultipleSelection()
}

// AddFiles scans dropped/selected paths recursively and enqueues real optimization jobs.
func (s *Service) AddFiles(paths []string) AddFilesResult {
	if len(paths) == 0 {
		return AddFilesResult{Status: "empty", Message: "No files or folders provided."}
	}

	s.mu.Lock()
	outDir := s.cfg.Export.Directory
	engineReady := s.engineStatus.Ready
	engineMsg := s.engineStatus.Message
	cfgSnap := s.cfg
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
	if !engineReady {
		return AddFilesResult{
			Status:  "error",
			Message: engineMsg,
		}
	}

	scanRes, err := jobs.ScanInputs(paths, outDir)
	if err != nil {
		return AddFilesResult{
			Status:  "error",
			Message: err.Error(),
		}
	}
	if len(scanRes.Items) == 0 {
		return AddFilesResult{
			Status:  "empty",
			Count:   0,
			Message: "No valid .jpg or .jpeg files found.",
		}
	}

	opts := optimizer.DefaultOptimizeOptions()
	opts.MaxLongEdge = cfgSnap.Resize.MaxLongEdge
	opts.TargetScore = cfgSnap.Optimization.TargetScore
	opts.MaxAttempts = cfgSnap.Optimization.MaxAttempts
	opts.MetadataMode = cfgSnap.Metadata.Mode

	s.mu.Lock()
	wasProcessing := s.processing
	if !wasProcessing {
		s.batchID++
		s.processing = true
		s.canceled = false
		s.batchTotal = 0
		s.batchProcessed = 0
		s.batchErrors = 0
		s.batchWarnings = len(scanRes.Warnings)
		s.batchOrigBytes = 0
		s.batchSaved = 0
		s.batchMaxFrac = 0
		s.inFlightFrac = make(map[int64]float64)
		s.lastEmitTime = time.Time{}

		s.queue = jobs.NewQueue(cfgSnap.Optimization.Workers, s.runJob, s.handleJobResult)
		s.activeCtx = context.Background()
		s.queue.Start(s.activeCtx)
	} else {
		s.batchWarnings += len(scanRes.Warnings)
	}
	s.batchTotal += len(scanRes.Items)
	total := s.batchTotal
	q := s.queue
	s.mu.Unlock()

	q.Enqueue(scanRes.Items, opts)

	if wasProcessing {
		return AddFilesResult{Status: "queued", Count: total}
	}
	return AddFilesResult{Status: "started", Count: total}
}

// CancelProcessing cancels active and queued jobs immediately.
func (s *Service) CancelProcessing() {
	s.mu.Lock()
	if !s.processing || s.queue == nil {
		s.mu.Unlock()
		return
	}
	s.canceled = true
	q := s.queue
	s.mu.Unlock()

	q.Cancel()
}

// OpenOutputFolder opens the configured output directory in the OS file manager.
func (s *Service) OpenOutputFolder() error {
	s.mu.Lock()
	dir := s.cfg.Export.Directory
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

func (s *Service) runJob(ctx context.Context, job jobs.Job, _ optimizer.ProgressFunc) (optimizer.OptimizeResult, error) {
	fileName := filepath.Base(job.SourcePath)

	// Reuse the already-decoded, orientation-corrected image from optimizer (no double JPEG decode).
	s.mu.Lock()
	app := s.app
	bID := s.batchID
	s.mu.Unlock()
	if app != nil {
		ctx = optimizer.WithDecodedCallback(ctx, func(img image.Image) {
			go func(batchID int, decoded image.Image, name string) {
				if dataURL, err := makeThumbnailFromImage(decoded, 560); err == nil && dataURL != "" {
					app.Event.Emit("job:thumbnail", ThumbnailEvent{
						BatchID:  batchID,
						FileName: name,
						DataURL:  dataURL,
					})
				}
			}(bID, img, fileName)
		})
	}

	onProgress := func(p optimizer.Progress) {
		s.mu.Lock()
		if !s.processing {
			s.mu.Unlock()
			return
		}
		if s.inFlightFrac == nil {
			s.inFlightFrac = make(map[int64]float64)
		}
		s.inFlightFrac[job.ID] = p.Fraction

		// Rate-limit frequent progress events (~25/sec) except at completion.
		now := time.Now()
		if p.Fraction < 1.0 && !s.lastEmitTime.IsZero() && now.Sub(s.lastEmitTime) < 40*time.Millisecond {
			s.mu.Unlock()
			return
		}
		s.lastEmitTime = now

		frac := s.computeAggregatedFractionLocked()
		total := s.batchTotal
		processed := s.batchProcessed
		var rate float64
		if s.batchOrigBytes > 0 {
			rate = float64(s.batchSaved) / float64(s.batchOrigBytes)
		}
		ev := ProgressEvent{
			BatchID:       s.batchID,
			State:         "processing",
			Processed:     processed,
			Total:         total,
			Fraction:      frac,
			ReductionRate: rate,
			SavedBytes:    s.batchSaved,
			CurrentFile:   fmt.Sprintf("%s (%s)", fileName, p.Stage),
			Errors:        s.batchErrors,
		}
		app := s.app
		s.mu.Unlock()

		if app != nil {
			app.Event.Emit("job:progress", ev)
		}
	}
	return s.opt.Optimize(ctx, job.SourcePath, job.OutputPath, job.Options, onProgress)
}

func (s *Service) handleJobResult(jr jobs.JobResult) {
	var updatedStats stats.Stats
	switch jr.Job.State {
	case jobs.StateCompleted:
		updatedStats, _ = s.statsStore.RecordSuccess(jr.Result.OriginalBytes, jr.Result.OutputBytes)
	case jobs.StateFailed:
		updatedStats, _ = s.statsStore.RecordFailure()
	case jobs.StateCanceled:
		updatedStats, _ = s.statsStore.RecordCanceled()
	default:
		updatedStats = s.statsStore.Snapshot()
	}

	s.mu.Lock()
	delete(s.inFlightFrac, jr.Job.ID)
	s.batchProcessed++
	switch jr.Job.State {
	case jobs.StateCompleted:
		s.batchOrigBytes += jr.Result.OriginalBytes
		s.batchSaved += jr.Result.SavedBytes
		s.batchWarnings += len(jr.Result.Warnings)
	case jobs.StateFailed:
		s.batchErrors++
		s.appendErrorLogLocked(s.batchID, jr.Job.SourcePath, jr.Err)
	}

	batchID := s.batchID
	processed := s.batchProcessed
	total := s.batchTotal
	errors := s.batchErrors
	warnings := s.batchWarnings
	origBytes := s.batchOrigBytes
	savedBytes := s.batchSaved
	canceled := s.canceled
	app := s.app
	frac := 1.0
	done := processed >= total
	if !done {
		frac = s.computeAggregatedFractionLocked()
	} else {
		s.processing = false
		s.batchMaxFrac = 1.0
		q := s.queue
		s.queue = nil
		if q != nil {
			go q.WaitClose()
		}
	}
	s.mu.Unlock()

	var rate float64
	if origBytes > 0 {
		rate = float64(savedBytes) / float64(origBytes)
	}

	if app == nil {
		return
	}
	app.Event.Emit("stats:updated", statsToDTO(updatedStats))

	if !done {
		app.Event.Emit("job:progress", ProgressEvent{
			BatchID:       batchID,
			State:         "processing",
			Processed:     processed,
			Total:         total,
			Fraction:      frac,
			ReductionRate: rate,
			SavedBytes:    savedBytes,
			CurrentFile:   filepath.Base(jr.Job.SourcePath),
			Errors:        errors,
		})
		return
	}

	state := "completed"
	msg := ""
	if canceled {
		state = "canceled"
		msg = "Canceled by user."
	} else if errors > 0 {
		state = "error"
		msg = fmt.Sprintf("Completed with %d error(s).", errors)
	}
	app.Event.Emit("batch:completed", BatchCompletedEvent{
		BatchID:       batchID,
		State:         state,
		Processed:     processed,
		Total:         total,
		ReductionRate: rate,
		SavedBytes:    savedBytes,
		Errors:        errors,
		Warnings:      warnings,
		Message:       msg,
	})
}

func (s *Service) appendErrorLogLocked(batchID int, sourcePath string, jobErr error) {
	if jobErr == nil {
		return
	}
	var logDir string
	if s.configPath != "" {
		logDir = filepath.Dir(s.configPath)
	} else if dir, err := os.UserConfigDir(); err == nil {
		logDir = filepath.Join(dir, "goJPEGmini")
	}
	if logDir == "" {
		return
	}
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return
	}
	logPath := filepath.Join(logDir, "errors.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "[%s] batch=%d file=%s error=%v\n",
		time.Now().Format(time.RFC3339), batchID, sourcePath, jobErr)
}

func (s *Service) computeAggregatedFractionLocked() float64 {
	if s.batchTotal <= 0 {
		return 0
	}
	var activeSum float64
	for _, f := range s.inFlightFrac {
		activeSum += f
	}
	frac := (float64(s.batchProcessed) + activeSum) / float64(s.batchTotal)
	if frac > 0.99 {
		frac = 0.99
	}
	if frac < s.batchMaxFrac {
		return s.batchMaxFrac
	}
	s.batchMaxFrac = frac
	return frac
}

func makeThumbnailFromImage(img image.Image, maxEdge int) (string, error) {
	if img == nil {
		return "", fmt.Errorf("nil image")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	long := w
	if h > long {
		long = h
	}
	dst := img
	if long > maxEdge {
		scale := float64(maxEdge) / float64(long)
		nw := int(float64(w)*scale + 0.5)
		nh := int(float64(h)*scale + 0.5)
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
		small := image.NewNRGBA(image.Rect(0, 0, nw, nh))
		switch typed := img.(type) {
		case *image.YCbCr:
			for y := 0; y < nh; y++ {
				sy := b.Min.Y + (y*h)/nh
				rowOff := y * small.Stride
				for x := 0; x < nw; x++ {
					sx := b.Min.X + (x*w)/nw
					yi := typed.YOffset(sx, sy)
					ci := typed.COffset(sx, sy)
					r, g, bl := color.YCbCrToRGB(typed.Y[yi], typed.Cb[ci], typed.Cr[ci])
					off := rowOff + x*4
					small.Pix[off] = r
					small.Pix[off+1] = g
					small.Pix[off+2] = bl
					small.Pix[off+3] = 255
				}
			}
		case *image.NRGBA:
			for y := 0; y < nh; y++ {
				sy := b.Min.Y + (y*h)/nh
				srcRow := (sy - typed.Rect.Min.Y) * typed.Stride
				dstRow := y * small.Stride
				for x := 0; x < nw; x++ {
					sx := b.Min.X + (x*w)/nw
					so := srcRow + (sx-typed.Rect.Min.X)*4
					do := dstRow + x*4
					small.Pix[do] = typed.Pix[so]
					small.Pix[do+1] = typed.Pix[so+1]
					small.Pix[do+2] = typed.Pix[so+2]
					small.Pix[do+3] = 255
				}
			}
		default:
			for y := 0; y < nh; y++ {
				sy := b.Min.Y + (y*h)/nh
				for x := 0; x < nw; x++ {
					sx := b.Min.X + (x*w)/nw
					small.Set(x, y, color.NRGBAModel.Convert(img.At(sx, sy)))
				}
			}
		}
		dst = small
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 62}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func cfgToSettings(c config.Config) Settings {
	return Settings{
		OutputDirectory: c.Export.Directory,
		MaxLongEdge:     c.Resize.MaxLongEdge,
		TargetScore:     int(c.Optimization.TargetScore),
		MetadataMode:    MetadataMode(c.Metadata.Mode),
	}
}

func statsToDTO(s stats.Stats) Statistics {
	return Statistics{
		TotalSavedBytes: s.TotalSavedBytes,
		TotalPhotos:     s.TotalPhotos,
		FailedCount:     s.FailedCount,
		CanceledCount:   s.CanceledCount,
	}
}

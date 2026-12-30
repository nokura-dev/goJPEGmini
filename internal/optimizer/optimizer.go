package optimizer

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
	"github.com/nokura-dev/goJPEGmini/internal/imageproc"
	"github.com/nokura-dev/goJPEGmini/internal/metadata"
	"github.com/nokura-dev/goJPEGmini/internal/storage"
)

// decodedCallbackKey is the context key for receiving the decoded, orientation-corrected image.
type decodedCallbackKey struct{}

// DecodedImageFunc receives the decoded, EXIF-orientation-corrected source image
// before resizing and compression start. Implementations must not mutate img.
type DecodedImageFunc func(img image.Image)

// WithDecodedCallback attaches a callback invoked right after JPEG decode & orientation fix.
func WithDecodedCallback(ctx context.Context, fn DecodedImageFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, decodedCallbackKey{}, fn)
}

func decodedCallbackFromContext(ctx context.Context) DecodedImageFunc {
	fn, _ := ctx.Value(decodedCallbackKey{}).(DecodedImageFunc)
	return fn
}

// Optimizer runs the end-to-end single-image optimization pipeline.
// It has zero dependency on Wails so both CLI and GUI can use it directly.
type Optimizer struct {
	Decoder     codec.Decoder // optional; falls back to stdlib JPEG decode when nil
	Encoder     codec.Encoder
	Evaluator   codec.QualityEvaluator
	Butteraugli codec.QualityEvaluator // optional secondary evaluator
	HelperPool  *codec.HelperPool      // optional persistent in-memory jpegli + ssimulacra2 helper
}

// Optimize normalizes, resizes, searches candidates, verifies output, and saves atomically.
func (o *Optimizer) Optimize(
	ctx context.Context,
	sourcePath string,
	outputPath string,
	options OptimizeOptions,
	progress ProgressFunc,
) (OptimizeResult, error) {
	start := time.Now()
	opts := options.WithDefaults()

	if err := storage.CheckNotSameFile(sourcePath, outputPath); err != nil {
		return OptimizeResult{}, err
	}

	srcInfo, err := os.Stat(sourcePath)
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("stat source: %w", err)
	}

	workDir, err := os.MkdirTemp("", "gojpegmini-job-*")
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("create temp workspace: %w", err)
	}
	defer os.RemoveAll(workDir)

	emit := func(stage string, fraction float64) {
		if progress != nil {
			progress(Progress{Stage: stage, Fraction: fraction})
		}
	}

	// 1. Validate dimensions and extract source metadata/EXIF Orientation before full decode.
	cfgFile, err := os.Open(sourcePath)
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("open source header: %w", err)
	}
	cfg, _, err := image.DecodeConfig(cfgFile)
	_ = cfgFile.Close()
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("decode image config: %w", err)
	}
	if err := imageproc.ValidateDimensions(cfg.Width, cfg.Height, imageproc.MaxInputPixels); err != nil {
		return OptimizeResult{}, err
	}
	metaBundle, metaErr := metadata.Extract(sourcePath)
	var extraWarnings []string
	if metaErr != nil {
		extraWarnings = append(extraWarnings, fmt.Sprintf("metadata extract skipped: %v", metaErr))
	}

	// 2. Decode input JPEG.
	emit("decoding", 0.05)
	var srcImg image.Image
	if o.Decoder != nil {
		decodedPath := filepath.Join(workDir, "decoded.png")
		if err := o.Decoder.Decode(ctx, sourcePath, decodedPath); err != nil {
			return OptimizeResult{}, fmt.Errorf("decode via codec: %w", err)
		}
		f, err := os.Open(decodedPath)
		if err != nil {
			return OptimizeResult{}, fmt.Errorf("open decoded image: %w", err)
		}
		srcImg, _, err = image.Decode(f)
		_ = f.Close()
		if err != nil {
			return OptimizeResult{}, fmt.Errorf("load decoded PNG: %w", err)
		}
	} else {
		f, err := os.Open(sourcePath)
		if err != nil {
			return OptimizeResult{}, fmt.Errorf("open source: %w", err)
		}
		srcImg, _, err = image.Decode(f)
		_ = f.Close()
		if err != nil {
			return OptimizeResult{}, fmt.Errorf("decode JPEG: %w", err)
		}
	}

	if metaBundle != nil && metaBundle.Orientation > 1 {
		srcImg = imageproc.ApplyOrientation(srcImg, metaBundle.Orientation)
	}
	if cb := decodedCallbackFromContext(ctx); cb != nil {
		cb(srcImg)
	}

	origW := srcImg.Bounds().Dx()
	origH := srcImg.Bounds().Dy()

	// 3. Resize using selected filter (no upscaling) and optional thresholded sharpening.
	emit("resizing", 0.15)
	targetW, targetH, err := imageproc.CalculateTargetSize(origW, origH, opts.MaxLongEdge)
	if err != nil {
		return OptimizeResult{}, err
	}
	var refPath string
	var refImg16 *image.NRGBA64
	useHelperRaw16 := o.HelperPool != nil && opts.UseDistance && opts.Use16Bit && o.Butteraugli == nil
	if opts.Use16Bit {
		refImg16, err = imageproc.ResizeWithFilter16(srcImg, targetW, targetH, opts.ResizeFilter)
		if err != nil {
			return OptimizeResult{}, fmt.Errorf("resize image (16-bit): %w", err)
		}
		if opts.SharpenAmount > 0 {
			refImg16 = imageproc.ApplyUnsharpMask16(refImg16, opts.SharpenAmount, opts.SharpenThreshold)
		}
		if !useHelperRaw16 {
			refPath = filepath.Join(workDir, "reference.ppm")
			if err := imageproc.WriteLosslessPPM16(refPath, refImg16); err != nil {
				return OptimizeResult{}, fmt.Errorf("write 16-bit reference PPM: %w", err)
			}
		}
	} else {
		refPath = filepath.Join(workDir, "reference.png")
		refImg, err := imageproc.ResizeWithFilter(srcImg, targetW, targetH, opts.ResizeFilter)
		if err != nil {
			return OptimizeResult{}, fmt.Errorf("resize image: %w", err)
		}
		if opts.SharpenAmount > 0 {
			refImg = imageproc.ApplyUnsharpMaskThreshold(refImg, opts.SharpenAmount, opts.SharpenThreshold)
		}
		if err := imageproc.WriteLosslessPNG(refPath, refImg); err != nil {
			return OptimizeResult{}, fmt.Errorf("write reference PNG: %w", err)
		}
	}

	// 4. Search best candidate using persistent in-memory helper when available,
	// otherwise fall back to CLI Encoder/Evaluator.
	runCLISearch := func() (SearchResult, error) {
		if refPath == "" && refImg16 != nil {
			refPath = filepath.Join(workDir, "reference.ppm")
			if werr := imageproc.WriteLosslessPPM16(refPath, refImg16); werr != nil {
				return SearchResult{}, fmt.Errorf("write reference PPM: %w", werr)
			}
		}
		searchProgress := func(p Progress) {
			if progress != nil {
				p.Fraction = 0.20 + p.Fraction*0.70
				progress(p)
			}
		}
		return SearchBestCandidateWithButteraugli(ctx, refPath, workDir, o.Encoder, o.Evaluator, o.Butteraugli, opts, searchProgress)
	}

	var searchRes SearchResult
	if o.HelperPool != nil && opts.UseDistance && o.Butteraugli == nil {
		emit("optimizing", 0.35)
		candPath := filepath.Join(workDir, "helper_best.jpg")
		var hr codec.HelperResult
		var herr error
		if useHelperRaw16 && refImg16 != nil {
			hr, herr = o.HelperPool.OptimizeRaw16(ctx, refImg16, opts.TargetScore, opts.Prefer444, opts.ProgressiveLevel, opts.MaxAttempts, candPath)
		} else {
			hr, herr = o.HelperPool.Optimize(ctx, refPath, opts.TargetScore, opts.Prefer444, opts.ProgressiveLevel, opts.MaxAttempts, candPath)
		}
		if herr == nil {
			searchRes = SearchResult{
				Best: Candidate{
					Path:             candPath,
					Distance:         hr.Distance,
					Subsampling:      hr.Subsampling,
					ProgressiveLevel: opts.ProgressiveLevel,
					SizeBytes:        hr.SizeBytes,
					Score:            hr.Score,
				},
				TargetMet: hr.TargetMet,
				Attempts:  hr.Attempts,
			}
			if !hr.TargetMet {
				searchRes.Warnings = append(searchRes.Warnings,
					fmt.Sprintf("target SSIMULACRA2 %.2f not met; best score was %.2f (%s d=%.3f)",
						opts.TargetScore, hr.Score, hr.Subsampling, hr.Distance))
			}
		} else if o.Encoder != nil && o.Evaluator != nil {
			extraWarnings = append(extraWarnings, fmt.Sprintf("helper fallback: %v", herr))
			searchRes, err = runCLISearch()
			if err != nil {
				return OptimizeResult{}, err
			}
		} else {
			return OptimizeResult{}, herr
		}
	} else {
		searchRes, err = runCLISearch()
		if err != nil {
			return OptimizeResult{}, err
		}
	}

	// 5. Re-inject rebuilt metadata according to requested mode.
	emit("metadata", 0.91)
	if metaBundle != nil {
		mw, merr := metadata.Apply(searchRes.Best.Path, metaBundle, metadata.Mode(opts.MetadataMode), targetW, targetH)
		if merr != nil {
			extraWarnings = append(extraWarnings, fmt.Sprintf("metadata apply failed: %v", merr))
		}
		extraWarnings = append(extraWarnings, mw...)
	}

	// 6. Verify final candidate dimensions & readability before replacing destination.
	emit("saving", 0.94)
	if err := ctx.Err(); err != nil {
		return OptimizeResult{}, err
	}
	candFile, err := os.Open(searchRes.Best.Path)
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("open best candidate: %w", err)
	}
	candCfg, format, err := image.DecodeConfig(candFile)
	_ = candFile.Close()
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("verify output JPEG: %w", err)
	}
	if format != "jpeg" {
		return OptimizeResult{}, fmt.Errorf("unexpected output format %q (want jpeg)", format)
	}
	if candCfg.Width != targetW || candCfg.Height != targetH {
		return OptimizeResult{}, fmt.Errorf("output dimension mismatch: got %dx%d, want %dx%d",
			candCfg.Width, candCfg.Height, targetW, targetH)
	}

	if err := storage.AtomicCopyFile(searchRes.Best.Path, outputPath); err != nil {
		return OptimizeResult{}, err
	}

	outInfo, err := os.Stat(outputPath)
	if err != nil {
		return OptimizeResult{}, fmt.Errorf("stat output: %w", err)
	}

	origBytes := srcInfo.Size()
	outBytes := outInfo.Size()
	savedBytes := origBytes - outBytes
	var rate float64
	if origBytes > 0 {
		rate = float64(savedBytes) / float64(origBytes)
	}

	emit("completed", 1.0)
	return OptimizeResult{
		SourcePath:     sourcePath,
		OutputPath:     outputPath,
		OriginalWidth:  origW,
		OriginalHeight: origH,
		OutputWidth:    targetW,
		OutputHeight:   targetH,
		OriginalBytes:  origBytes,
		OutputBytes:    outBytes,
		SavedBytes:     savedBytes,
		ReductionRate:  rate,
		QualityScore:        searchRes.Best.Score,
		ButteraugliDistance: searchRes.Best.ButteraugliDistance,
		TargetMet:           searchRes.TargetMet,
		JPEGQuality:         searchRes.Best.Quality,
		Distance:            searchRes.Best.Distance,
		Subsampling:         searchRes.Best.Subsampling,
		Attempts:            searchRes.Attempts,
		Elapsed:             time.Since(start),
		Warnings:            append(extraWarnings, searchRes.Warnings...),
	}, nil
}

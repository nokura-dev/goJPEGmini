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

// Optimizer runs the end-to-end single-image optimization pipeline.
// It has zero dependency on Wails so both CLI and GUI can use it directly.
type Optimizer struct {
	Decoder     codec.Decoder // optional; falls back to stdlib JPEG decode when nil
	Encoder     codec.Encoder
	Evaluator   codec.QualityEvaluator
	Butteraugli codec.QualityEvaluator // optional secondary evaluator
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

	origW := srcImg.Bounds().Dx()
	origH := srcImg.Bounds().Dy()

	// 3. Resize using selected filter (no upscaling) and optional thresholded sharpening.
	emit("resizing", 0.15)
	targetW, targetH, err := imageproc.CalculateTargetSize(origW, origH, opts.MaxLongEdge)
	if err != nil {
		return OptimizeResult{}, err
	}
	refPath := filepath.Join(workDir, "reference.png")
	if opts.Use16Bit {
		refImg16, err := imageproc.ResizeWithFilter16(srcImg, targetW, targetH, opts.ResizeFilter)
		if err != nil {
			return OptimizeResult{}, fmt.Errorf("resize image (16-bit): %w", err)
		}
		if opts.SharpenAmount > 0 {
			refImg16 = imageproc.ApplyUnsharpMask16(refImg16, opts.SharpenAmount, opts.SharpenThreshold)
		}
		if err := imageproc.WriteLosslessPNG(refPath, refImg16); err != nil {
			return OptimizeResult{}, fmt.Errorf("write 16-bit reference PNG: %w", err)
		}
	} else {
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

	// 4. Search best candidate using the same lossless reference.
	searchProgress := func(p Progress) {
		if progress != nil {
			p.Fraction = 0.20 + p.Fraction*0.70
			progress(p)
		}
	}
	searchRes, err := SearchBestCandidateWithButteraugli(ctx, refPath, workDir, o.Encoder, o.Evaluator, o.Butteraugli, opts, searchProgress)
	if err != nil {
		return OptimizeResult{}, err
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

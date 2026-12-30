package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
	"github.com/nokura-dev/goJPEGmini/internal/imageproc"
	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
)

const version = "1.0-dev.1"

func main() {
	input := flag.String("input", "", "Input JPEG file path (required)")
	output := flag.String("output", "", "Output JPEG file path (required)")
	maxEdge := flag.Int("max-edge", optimizer.DefaultMaxLongEdge, "Maximum long edge in pixels")
	targetScore := flag.Float64("target-score", optimizer.DefaultTargetScore, "Target SSIMULACRA2 score")
	maxAttempts := flag.Int("max-attempts", optimizer.DefaultMaxAttempts, "Maximum optimization attempts")
	metadataMode := flag.String("metadata", string(optimizer.DefaultMetadataMode), "Metadata mode: keep, remove_gps, strip")
	resizeFilter := flag.String("resize-filter", string(optimizer.DefaultResizeFilter), "Resize filter: linear-lanczos3, srgb-lanczos3, catmull-rom, mitchell")
	sharpen := flag.Float64("sharpen", optimizer.DefaultSharpenAmount, "Optional unsharp mask amount after resize (e.g. 0.15)")
	sharpenThreshold := flag.Float64("sharpen-threshold", optimizer.DefaultSharpenThreshold, "Coring threshold on 0..255 scale for unsharp mask (e.g. 8)")
	use16Bit := flag.Bool("16bit", optimizer.DefaultUse16Bit, "Use 16-bit intermediate resize and PNG pipeline")
	prefer444 := flag.Bool("prefer-444", optimizer.DefaultPrefer444, "Prioritize 4:4:4 chroma subsampling")
	useDistance := flag.Bool("use-distance", optimizer.DefaultUseDistance, "Search continuous cjpegli --distance instead of integer --quality")
	useButteraugli := flag.Bool("butteraugli", true, "Enable butteraugli_main secondary evaluation")
	verbose := flag.Bool("verbose", false, "Log progress to stderr")
	jsonOut := flag.Bool("json", false, "Emit structured JSON result to stdout")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("gojpegmini-cli %s\n", version)
		return
	}

	if *input == "" || *output == "" {
		fmt.Fprintln(os.Stderr, "error: --input and --output are required")
		flag.Usage()
		os.Exit(2)
	}

	mode := optimizer.MetadataMode(*metadataMode)
	switch mode {
	case optimizer.MetadataKeep, optimizer.MetadataRemoveGPS, optimizer.MetadataStrip:
	default:
		fmt.Fprintf(os.Stderr, "error: invalid --metadata value %q (must be keep, remove_gps, or strip)\n", *metadataMode)
		os.Exit(2)
	}

	resolver := codec.NewDefaultResolver(true)
	cjpegli, err := resolver.Resolve(codec.ToolCjpegli)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	ssim, err := resolver.Resolve(codec.ToolSSIMULACRA2)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	exec := codec.NewExecutor(2 * time.Minute)
	var decoder codec.Decoder
	if djpegli, err := resolver.Resolve(codec.ToolDjpegli); err == nil {
		decoder = &codec.JpegliDecoder{Binary: djpegli, Executor: exec}
	} else if *verbose {
		fmt.Fprintf(os.Stderr, "note: djpegli not found, falling back to Go stdlib JPEG decoder\n")
	}

	var butteraugli codec.QualityEvaluator
	if *useButteraugli {
		if bBin, err := resolver.Resolve(codec.ToolButteraugli); err == nil {
			butteraugli = &codec.ButteraugliEvaluator{Binary: bBin, Executor: exec}
		} else if *verbose {
			fmt.Fprintf(os.Stderr, "note: butteraugli_main not found, skipping secondary evaluation\n")
		}
	}

	opt := &optimizer.Optimizer{
		Decoder:     decoder,
		Encoder:     &codec.JpegliEncoder{Binary: cjpegli, Executor: exec},
		Evaluator:   &codec.SSIMULACRA2Evaluator{Binary: ssim, Executor: exec},
		Butteraugli: butteraugli,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var progressFn optimizer.ProgressFunc
	if *verbose {
		progressFn = func(p optimizer.Progress) {
			fmt.Fprintf(os.Stderr, "[%s] %.0f%% attempt=%d/%d score=%.2f bestBytes=%d\n",
				p.Stage, p.Fraction*100, p.Attempt, p.MaxAttempts, p.CurrentScore, p.BestBytes)
		}
	}

	res, err := opt.Optimize(ctx, *input, *output, optimizer.OptimizeOptions{
		MaxLongEdge:      *maxEdge,
		TargetScore:      *targetScore,
		MaxAttempts:      *maxAttempts,
		MetadataMode:     mode,
		ProgressiveLevel: optimizer.DefaultProgressiveLevel,
		ResizeFilter:     imageproc.ResizeFilter(*resizeFilter),
		SharpenAmount:    *sharpen,
		SharpenThreshold: *sharpenThreshold,
		Use16Bit:         *use16Bit,
		Prefer444:        *prefer444,
		UseDistance:      *useDistance,
	}, progressFn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	for _, w := range res.Warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			fmt.Fprintf(os.Stderr, "error: encode JSON: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if res.Distance > 0 {
		fmt.Printf("Saved %s (%dx%d -> %dx%d, %d -> %d bytes, %.1f%%, score=%.2f, butteraugli=%.3f, targetMet=%v, %s d=%.3f, attempts=%d)\n",
			res.OutputPath,
			res.OriginalWidth, res.OriginalHeight,
			res.OutputWidth, res.OutputHeight,
			res.OriginalBytes, res.OutputBytes,
			res.ReductionRate*100,
			res.QualityScore,
			res.ButteraugliDistance,
			res.TargetMet,
			res.Subsampling, res.Distance,
			res.Attempts,
		)
		return
	}
	fmt.Printf("Saved %s (%dx%d -> %dx%d, %d -> %d bytes, %.1f%%, score=%.2f, butteraugli=%.3f, targetMet=%v, %s q=%d, attempts=%d)\n",
		res.OutputPath,
		res.OriginalWidth, res.OriginalHeight,
		res.OutputWidth, res.OutputHeight,
		res.OriginalBytes, res.OutputBytes,
		res.ReductionRate*100,
		res.QualityScore,
		res.ButteraugliDistance,
		res.TargetMet,
		res.Subsampling, res.JPEGQuality,
		res.Attempts,
	)
}

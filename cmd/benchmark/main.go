package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
)

func main() {
	inDir := flag.String("input-dir", "", "Directory containing JPEG images (required)")
	outDir := flag.String("output-dir", "", "Directory for benchmark outputs (required)")
	maxEdge := flag.Int("max-edge", optimizer.DefaultMaxLongEdge, "Maximum long edge")
	targetScore := flag.Float64("target-score", optimizer.DefaultTargetScore, "Target SSIMULACRA2 score")
	metadataMode := flag.String("metadata", string(optimizer.DefaultMetadataMode), "Metadata mode")
	format := flag.String("format", "csv", "Output format: csv or json")
	flag.Parse()

	if *inDir == "" || *outDir == "" {
		fmt.Fprintln(os.Stderr, "error: --input-dir and --output-dir are required")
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
	if d, err := resolver.Resolve(codec.ToolDjpegli); err == nil {
		decoder = &codec.JpegliDecoder{Binary: d, Executor: exec}
	}
	var butter codec.QualityEvaluator
	if b, err := resolver.Resolve(codec.ToolButteraugli); err == nil {
		butter = &codec.ButteraugliEvaluator{Binary: b, Executor: exec}
	}

	opt := &optimizer.Optimizer{
		Decoder:     decoder,
		Encoder:     &codec.JpegliEncoder{Binary: cjpegli, Executor: exec},
		Evaluator:   &codec.SSIMULACRA2Evaluator{Binary: ssim, Executor: exec},
		Butteraugli: butter,
	}

	opts := optimizer.DefaultOptimizeOptions()
	opts.MaxLongEdge = *maxEdge
	opts.TargetScore = *targetScore
	opts.MetadataMode = optimizer.MetadataMode(*metadataMode)

	var files []string
	_ = filepath.WalkDir(*inDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".jpg" || ext == ".jpeg" {
			files = append(files, path)
		}
		return nil
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var results []optimizer.OptimizeResult
	for _, src := range files {
		rel, _ := filepath.Rel(*inDir, src)
		dst := filepath.Join(*outDir, rel)
		res, err := opt.Optimize(ctx, src, dst, opts, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error (%s): %v\n", src, err)
			continue
		}
		results = append(results, res)
	}

	if *format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(results)
		return
	}

	w := csv.NewWriter(os.Stdout)
	_ = w.Write([]string{
		"file", "orig_bytes", "out_bytes", "reduction_pct", "ssimulacra2",
		"butteraugli", "target_met", "subsampling", "quality", "distance", "attempts", "elapsed_ms",
	})
	for _, r := range results {
		_ = w.Write([]string{
			filepath.Base(r.SourcePath),
			fmt.Sprintf("%d", r.OriginalBytes),
			fmt.Sprintf("%d", r.OutputBytes),
			fmt.Sprintf("%.2f", r.ReductionRate*100),
			fmt.Sprintf("%.2f", r.QualityScore),
			fmt.Sprintf("%.3f", r.ButteraugliDistance),
			fmt.Sprintf("%v", r.TargetMet),
			string(r.Subsampling),
			fmt.Sprintf("%d", r.JPEGQuality),
			fmt.Sprintf("%.3f", r.Distance),
			fmt.Sprintf("%d", r.Attempts),
			fmt.Sprintf("%d", r.Elapsed.Milliseconds()),
		})
	}
	w.Flush()
}

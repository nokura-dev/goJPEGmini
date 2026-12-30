package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/nokura-dev/goJPEGmini/internal/jobs"
	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
)

func main() {
	inDir := flag.String("input-dir", "", "Directory containing JPEG images (required)")
	outDir := flag.String("output-dir", "", "Directory for benchmark outputs (required)")
	maxEdge := flag.Int("max-edge", optimizer.DefaultMaxLongEdge, "Maximum long edge")
	targetScore := flag.Float64("target-score", optimizer.DefaultTargetScore, "Target SSIMULACRA2 score")
	metadataMode := flag.String("metadata", string(optimizer.DefaultMetadataMode), "Metadata mode")
	workers := flag.Int("workers", 0, "Parallel worker count (0 = auto P-cores)")
	useButter := flag.Bool("butteraugli", false, "Enable butteraugli_main secondary evaluation")
	format := flag.String("format", "csv", "Output format: csv or json")
	flag.Parse()

	if *inDir == "" || *outDir == "" {
		fmt.Fprintln(os.Stderr, "error: --input-dir and --output-dir are required")
		os.Exit(2)
	}

	opt, _, err := optimizer.NewDefaultOptimizer(optimizer.EngineConfig{
		AllowPATHFallback: true,
		UseExternalDecode: false,
		UseButteraugli:    *useButter,
		UseHelper:         !*useButter,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if opt.HelperPool != nil {
		defer opt.HelperPool.Close()
	}

	opts := optimizer.DefaultOptimizeOptions()
	opts.MaxLongEdge = *maxEdge
	opts.TargetScore = *targetScore
	opts.MetadataMode = optimizer.MetadataMode(*metadataMode)

	scanRes, err := jobs.ScanInputs([]string{*inDir}, *outDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	items := scanRes.Items

	var mu sync.Mutex
	var results []optimizer.OptimizeResult
	q := jobs.NewQueue(*workers, func(c context.Context, j jobs.Job, p optimizer.ProgressFunc) (optimizer.OptimizeResult, error) {
		return opt.Optimize(c, j.SourcePath, j.OutputPath, j.Options, p)
	}, func(jr jobs.JobResult) {
		if jr.Err != nil {
			fmt.Fprintf(os.Stderr, "error (%s): %v\n", jr.Job.SourcePath, jr.Err)
			return
		}
		mu.Lock()
		results = append(results, jr.Result)
		mu.Unlock()
	})
	q.Start(ctx)
	q.Enqueue(items, opts)
	q.WaitClose()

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

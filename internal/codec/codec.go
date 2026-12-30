package codec

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Subsampling defines JPEG chroma subsampling mode.
type Subsampling string

const (
	Subsampling444 Subsampling = "444"
	Subsampling420 Subsampling = "420"
)

// EncodeOptions controls a single JPEG encode attempt.
// If Distance > 0, --distance is passed to cjpegli instead of --quality.
type EncodeOptions struct {
	Quality          int
	Distance         float64
	Subsampling      Subsampling
	ProgressiveLevel int
}

// Encoder encodes a lossless reference image to a candidate JPEG.
type Encoder interface {
	Encode(ctx context.Context, src, dst string, opts EncodeOptions) error
}

// Decoder decodes an input JPEG to a lossless image file (e.g. PNG).
type Decoder interface {
	Decode(ctx context.Context, src, dst string) error
}

// QualityEvaluator computes perceptual quality between reference and compressed images.
type QualityEvaluator interface {
	Evaluate(ctx context.Context, reference, compressed string) (float64, error)
}

// JpegliEncoder wraps the cjpegli CLI tool.
type JpegliEncoder struct {
	Binary   string
	Executor *Executor
}

// Encode invokes cjpegli with explicit arguments (no shell).
func (e *JpegliEncoder) Encode(ctx context.Context, src, dst string, opts EncodeOptions) error {
	sub := opts.Subsampling
	if sub == "" {
		sub = Subsampling444
	}
	if sub != Subsampling444 && sub != Subsampling420 {
		return fmt.Errorf("unsupported subsampling %q", sub)
	}
	prog := opts.ProgressiveLevel
	if prog < 0 {
		prog = 0
	}

	args := []string{src, dst}
	if opts.Distance > 0 {
		if opts.Distance > 25.0 {
			return fmt.Errorf("invalid butteraugli distance %.3f: must be in (0, 25]", opts.Distance)
		}
		args = append(args, fmt.Sprintf("--distance=%.4f", opts.Distance))
	} else {
		if opts.Quality < 1 || opts.Quality > 100 {
			return fmt.Errorf("invalid JPEG quality %d: must be in [1, 100]", opts.Quality)
		}
		args = append(args, fmt.Sprintf("--quality=%d", opts.Quality))
	}
	args = append(args,
		fmt.Sprintf("--chroma_subsampling=%s", sub),
		fmt.Sprintf("--progressive_level=%d", prog),
	)
	_, _, err := e.Executor.Run(ctx, e.Binary, args...)
	return err
}

// JpegliDecoder wraps the djpegli CLI tool.
type JpegliDecoder struct {
	Binary   string
	Executor *Executor
}

// Decode invokes djpegli to decode src JPEG into dst lossless image.
func (d *JpegliDecoder) Decode(ctx context.Context, src, dst string) error {
	_, _, err := d.Executor.Run(ctx, d.Binary, src, dst)
	return err
}

// SSIMULACRA2Evaluator wraps libjxl's ssimulacra2 CLI tool.
type SSIMULACRA2Evaluator struct {
	Binary   string
	Executor *Executor
}

// Evaluate invokes ssimulacra2 and parses the returned quality score.
func (s *SSIMULACRA2Evaluator) Evaluate(ctx context.Context, reference, compressed string) (float64, error) {
	stdout, _, err := s.Executor.Run(ctx, s.Binary, reference, compressed)
	if err != nil {
		return 0, err
	}
	return ParseSSIMULACRA2Score(stdout)
}

// ParseSSIMULACRA2Score strictly parses a numeric score from ssimulacra2 stdout.
// It rejects empty output, NaN, Inf, and malformed lines.
func ParseSSIMULACRA2Score(output string) (float64, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return 0, fmt.Errorf("ssimulacra2 returned empty output")
	}

	// Take the last non-empty line in case of informational prefix output.
	lines := strings.Split(trimmed, "\n")
	last := ""
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			last = line
			break
		}
	}

	score, err := strconv.ParseFloat(last, 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse ssimulacra2 score %q: %w", last, err)
	}
	if math.IsNaN(score) || math.IsInf(score, 0) {
		return 0, fmt.Errorf("ssimulacra2 returned non-finite score: %v", score)
	}
	return score, nil
}

// ButteraugliEvaluator wraps libjxl's butteraugli_main CLI tool.
// Lower distance means better quality (<= 1.0 is generally visually lossless).
type ButteraugliEvaluator struct {
	Binary   string
	Executor *Executor
}

// Evaluate invokes butteraugli_main and returns the primary (max) distance score.
func (b *ButteraugliEvaluator) Evaluate(ctx context.Context, reference, compressed string) (float64, error) {
	stdout, _, err := b.Executor.Run(ctx, b.Binary, reference, compressed)
	if err != nil {
		return 0, err
	}
	return ParseButteraugliDistance(stdout)
}

// ParseButteraugliDistance parses the first line float from butteraugli_main stdout.
func ParseButteraugliDistance(output string) (float64, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return 0, fmt.Errorf("butteraugli_main returned empty output")
	}
	lines := strings.Split(trimmed, "\n")
	first := strings.TrimSpace(lines[0])
	dist, err := strconv.ParseFloat(first, 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse butteraugli distance %q: %w", first, err)
	}
	if math.IsNaN(dist) || math.IsInf(dist, 0) {
		return 0, fmt.Errorf("butteraugli_main returned non-finite distance: %v", dist)
	}
	return dist, nil
}

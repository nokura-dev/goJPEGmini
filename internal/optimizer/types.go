package optimizer

import (
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
	"github.com/nokura-dev/goJPEGmini/internal/imageproc"
)

// MetadataMode controls how metadata is preserved or removed.
type MetadataMode string

const (
	MetadataKeep      MetadataMode = "keep"
	MetadataRemoveGPS MetadataMode = "remove_gps"
	MetadataStrip     MetadataMode = "strip"
)

// IsValid reports whether m is one of the supported metadata modes.
func (m MetadataMode) IsValid() bool {
	switch m {
	case MetadataKeep, MetadataRemoveGPS, MetadataStrip:
		return true
	default:
		return false
	}
}

// Default optimization parameters matching SPEC.md.
const (
	DefaultMaxLongEdge      = 1600
	DefaultTargetScore      = 88.0
	DefaultMaxAttempts      = 32
	DefaultProgressiveLevel = 2
	DefaultMetadataMode     = MetadataKeep
	DefaultResizeFilter     = imageproc.FilterSRGBLanczos3
	DefaultSharpenAmount    = 0.15
	DefaultSharpenThreshold = 8.0
	DefaultUse16Bit         = true
	DefaultPrefer444        = true
	DefaultUseDistance      = true
)

// DefaultOptimizeOptions returns the recommended production defaults.
func DefaultOptimizeOptions() OptimizeOptions {
	return OptimizeOptions{
		MaxLongEdge:      DefaultMaxLongEdge,
		TargetScore:      DefaultTargetScore,
		MaxAttempts:      DefaultMaxAttempts,
		MetadataMode:     DefaultMetadataMode,
		ProgressiveLevel: DefaultProgressiveLevel,
		ResizeFilter:     DefaultResizeFilter,
		SharpenAmount:    DefaultSharpenAmount,
		SharpenThreshold: DefaultSharpenThreshold,
		Use16Bit:         DefaultUse16Bit,
		Prefer444:        DefaultPrefer444,
		UseDistance:      DefaultUseDistance,
	}
}

// OptimizeOptions configures optimization for a single image.
type OptimizeOptions struct {
	MaxLongEdge      int
	TargetScore      float64
	MaxAttempts      int
	MetadataMode     MetadataMode
	ProgressiveLevel int
	ResizeFilter     imageproc.ResizeFilter
	SharpenAmount    float64
	SharpenThreshold float64 // 0..255 scale coring threshold (0 = sharpen all pixels)
	Use16Bit         bool
	Prefer444        bool
	UseDistance      bool    // binary search continuous cjpegli --distance instead of integer --quality
	MaxButteraugli   float64 // optional secondary ceiling (0 = record only, do not reject)
}

// WithDefaults fills unset fields with SPEC.md defaults.
func (o OptimizeOptions) WithDefaults() OptimizeOptions {
	if o.MaxLongEdge <= 0 {
		o.MaxLongEdge = DefaultMaxLongEdge
	}
	if o.TargetScore <= 0 {
		o.TargetScore = DefaultTargetScore
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = DefaultMaxAttempts
	}
	if o.MetadataMode == "" {
		o.MetadataMode = DefaultMetadataMode
	}
	if o.ProgressiveLevel < 0 {
		o.ProgressiveLevel = DefaultProgressiveLevel
	}
	if o.ResizeFilter == "" {
		o.ResizeFilter = DefaultResizeFilter
	}
	if o.SharpenAmount < 0 {
		o.SharpenAmount = 0
	}
	if o.SharpenThreshold < 0 {
		o.SharpenThreshold = 0
	}
	return o
}

// Candidate holds one encoded & evaluated JPEG candidate.
type Candidate struct {
	Path                string
	Quality             int
	Distance            float64
	Subsampling         codec.Subsampling
	ProgressiveLevel    int
	SizeBytes           int64
	Score               float64
	ButteraugliDistance float64
}

// OptimizeResult summarizes the outcome of optimizing one image.
type OptimizeResult struct {
	SourcePath          string
	OutputPath          string
	OriginalWidth       int
	OriginalHeight      int
	OutputWidth         int
	OutputHeight        int
	OriginalBytes       int64
	OutputBytes         int64
	SavedBytes          int64
	ReductionRate       float64
	QualityScore        float64
	ButteraugliDistance float64
	TargetMet           bool
	JPEGQuality         int
	Distance            float64
	Subsampling         codec.Subsampling
	Attempts            int
	Elapsed             time.Duration
	Warnings            []string
}

// Progress reports stage progress during single-image optimization.
type Progress struct {
	Stage        string
	Attempt      int
	MaxAttempts  int
	CurrentScore float64
	BestScore    float64
	BestBytes    int64
	Fraction     float64
}

// ProgressFunc receives progress callbacks.
type ProgressFunc func(Progress)

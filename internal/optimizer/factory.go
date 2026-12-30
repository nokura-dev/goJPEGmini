package optimizer

import (
	"fmt"
	"time"

	"github.com/nokura-dev/goJPEGmini/internal/codec"
)

// EngineConfig configures how NewDefaultOptimizer wires native codec binaries.
type EngineConfig struct {
	AllowPATHFallback bool
	UseExternalDecode bool // use djpegli instead of Go stdlib JPEG decode
	UseButteraugli    bool // wire optional butteraugli_main evaluator
	UseHelper         bool // wire persistent in-memory jpegmini-helper when available
	Timeout           time.Duration
}

// EngineInfo describes which optional native tools were resolved.
type EngineInfo struct {
	HasHelper      bool
	HasDecoder     bool
	HasButteraugli bool
}

// NewDefaultOptimizer resolves bundled (and optionally PATH) native tools and
// returns a ready-to-use Optimizer. Caller should close opt.HelperPool if non-nil.
func NewDefaultOptimizer(cfg EngineConfig) (*Optimizer, EngineInfo, error) {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	resolver := codec.NewDefaultResolver(cfg.AllowPATHFallback)

	cjpegli, err := resolver.Resolve(codec.ToolCjpegli)
	if err != nil {
		return nil, EngineInfo{}, fmt.Errorf("missing encoder (%s): %w", codec.ToolCjpegli, err)
	}
	ssim, err := resolver.Resolve(codec.ToolSSIMULACRA2)
	if err != nil {
		return nil, EngineInfo{}, fmt.Errorf("missing evaluator (%s): %w", codec.ToolSSIMULACRA2, err)
	}

	exec := codec.NewExecutor(timeout)
	var info EngineInfo

	var decoder codec.Decoder
	if cfg.UseExternalDecode {
		if dBin, derr := resolver.Resolve(codec.ToolDjpegli); derr == nil {
			decoder = &codec.JpegliDecoder{Binary: dBin, Executor: exec}
			info.HasDecoder = true
		}
	}

	var butter codec.QualityEvaluator
	if cfg.UseButteraugli {
		if bBin, berr := resolver.Resolve(codec.ToolButteraugli); berr == nil {
			butter = &codec.ButteraugliEvaluator{Binary: bBin, Executor: exec}
			info.HasButteraugli = true
		}
	}

	var helperPool *codec.HelperPool
	if cfg.UseHelper && butter == nil {
		if hBin, herr := resolver.Resolve(codec.ToolHelper); herr == nil {
			helperPool = codec.NewHelperPool(hBin)
			info.HasHelper = true
		}
	}

	return &Optimizer{
		Decoder:     decoder,
		Encoder:     &codec.JpegliEncoder{Binary: cjpegli, Executor: exec},
		Evaluator:   &codec.SSIMULACRA2Evaluator{Binary: ssim, Executor: exec},
		Butteraugli: butter,
		HelperPool:  helperPool,
	}, info, nil
}

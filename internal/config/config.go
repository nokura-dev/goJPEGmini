package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
	"github.com/nokura-dev/goJPEGmini/internal/storage"
)

const (
	// CurrentVersion is the config.json schema version.
	CurrentVersion = 1
	// AppDirName is the subdirectory under os.UserConfigDir().
	AppDirName = "goJPEGmini"
	// FileName is the config file name.
	FileName = "config.json"
)

// ExportConfig stores output directory preferences.
type ExportConfig struct {
	Directory string `json:"directory"`
}

// ResizeConfig stores resize parameters (always enabled).
type ResizeConfig struct {
	MaxLongEdge int `json:"maxLongEdge"`
}

// OptimizationConfig stores perceptual optimization parameters.
type OptimizationConfig struct {
	TargetScore float64 `json:"targetScore"`
	MaxAttempts int     `json:"maxAttempts"`
	Workers     int     `json:"workers"`
}

// MetadataConfig stores metadata handling mode.
type MetadataConfig struct {
	Mode optimizer.MetadataMode `json:"mode"`
}

// WindowConfig stores persisted logical window dimensions.
type WindowConfig struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Config is the persisted application configuration (SPEC.md section 11).
type Config struct {
	Version      int                `json:"version"`
	Export       ExportConfig       `json:"export"`
	Resize       ResizeConfig       `json:"resize"`
	Optimization OptimizationConfig `json:"optimization"`
	Metadata     MetadataConfig     `json:"metadata"`
	Window       WindowConfig       `json:"window"`
}

// Default returns a Config initialized with SPEC.md defaults.
func Default() Config {
	return Config{
		Version: CurrentVersion,
		Export:  ExportConfig{Directory: ""},
		Resize:  ResizeConfig{MaxLongEdge: optimizer.DefaultMaxLongEdge},
		Optimization: OptimizationConfig{
			TargetScore: optimizer.DefaultTargetScore,
			MaxAttempts: optimizer.DefaultMaxAttempts,
			Workers:     0, // auto
		},
		Metadata: MetadataConfig{Mode: optimizer.DefaultMetadataMode},
		Window:   WindowConfig{Width: 800, Height: 650},
	}
}

// Validate checks and rejects invalid config values.
func (c Config) Validate() error {
	if c.Resize.MaxLongEdge < 1 {
		return fmt.Errorf("resize.maxLongEdge must be a positive integer, got %d", c.Resize.MaxLongEdge)
	}
	if c.Optimization.TargetScore < 1 || c.Optimization.TargetScore > 100 {
		return fmt.Errorf("optimization.targetScore must be in [1, 100], got %.2f", c.Optimization.TargetScore)
	}
	if c.Optimization.MaxAttempts < 1 {
		return fmt.Errorf("optimization.maxAttempts must be positive, got %d", c.Optimization.MaxAttempts)
	}
	if c.Optimization.Workers < 0 {
		return fmt.Errorf("optimization.workers must be >= 0, got %d", c.Optimization.Workers)
	}
	if !c.Metadata.Mode.IsValid() {
		return fmt.Errorf("metadata.mode invalid: %q", c.Metadata.Mode)
	}
	if c.Window.Width < 400 || c.Window.Height < 300 {
		return fmt.Errorf("window dimensions too small: %dx%d", c.Window.Width, c.Window.Height)
	}
	return nil
}

// Normalize migrates missing fields to defaults and enforces schema version.
func (c Config) Normalize() Config {
	def := Default()
	c.Version = CurrentVersion
	if c.Resize.MaxLongEdge < 1 {
		c.Resize.MaxLongEdge = def.Resize.MaxLongEdge
	}
	if c.Optimization.TargetScore < 1 || c.Optimization.TargetScore > 100 {
		c.Optimization.TargetScore = def.Optimization.TargetScore
	}
	if c.Optimization.MaxAttempts < 1 {
		c.Optimization.MaxAttempts = def.Optimization.MaxAttempts
	}
	if c.Optimization.Workers < 0 {
		c.Optimization.Workers = 0
	}
	if !c.Metadata.Mode.IsValid() {
		c.Metadata.Mode = def.Metadata.Mode
	}
	if c.Window.Width < 400 {
		c.Window.Width = def.Window.Width
	}
	if c.Window.Height < 300 {
		c.Window.Height = def.Window.Height
	}
	return c
}

// DefaultPath returns os.UserConfigDir()/goJPEGmini/config.json.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(dir, AppDirName, FileName), nil
}

// Load reads config from path. If missing, returns defaults with nil warning.
// If corrupted or unreadable JSON, recovers safely to defaults and returns a warning.
func Load(path string) (cfg Config, recovered bool, warning string, err error) {
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return Default(), false, "", nil
		}
		return Default(), true, fmt.Sprintf("failed to read config (%v); using defaults", readErr), nil
	}

	var loaded Config
	if unmarshalErr := json.Unmarshal(data, &loaded); unmarshalErr != nil {
		return Default(), true, fmt.Sprintf("corrupted config JSON (%v); recovered to defaults", unmarshalErr), nil
	}
	return loaded.Normalize(), false, "", nil
}

// Save validates and atomically writes config to path.
func Save(path string, cfg Config) error {
	cfg.Version = CurrentVersion
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')
	return storage.AtomicWriteFile(path, data)
}

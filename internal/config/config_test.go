package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nokura-dev/goJPEGmini/internal/optimizer"
)

func TestSaveAndLoadConfig(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.json")

	// Missing file returns defaults.
	cfg, recovered, _, err := Load(path)
	if err != nil || recovered {
		t.Fatalf("unexpected load error/recovery: recovered=%v err=%v", recovered, err)
	}
	if cfg.Resize.MaxLongEdge != 1600 || cfg.Optimization.TargetScore != 88 || cfg.Export.Directory != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	cfg.Export.Directory = "/tmp/out"
	cfg.Resize.MaxLongEdge = 2048
	cfg.Optimization.TargetScore = 90
	cfg.Metadata.Mode = optimizer.MetadataRemoveGPS
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, recovered, warn, err := Load(path)
	if err != nil || recovered || warn != "" {
		t.Fatalf("unexpected load result: recovered=%v warn=%q err=%v", recovered, warn, err)
	}
	if loaded != cfg {
		t.Fatalf("loaded %+v != saved %+v", loaded, cfg)
	}
}

func TestLoadCorruptedConfigRecovers(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, recovered, warn, err := Load(path)
	if err != nil {
		t.Fatalf("expected recovery without error, got %v", err)
	}
	if !recovered || warn == "" {
		t.Fatalf("expected recovered=true and warning, got recovered=%v warn=%q", recovered, warn)
	}
	if cfg != Default() {
		t.Fatalf("expected defaults after recovery, got %+v", cfg)
	}
}

func TestSaveRejectsInvalidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	bad := Default()
	bad.Resize.MaxLongEdge = 0
	if err := Save(path, bad); err == nil {
		t.Fatal("expected validation error for maxLongEdge=0")
	}
}

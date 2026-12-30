package codec

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Tool names expected by the compression engine.
const (
	ToolCjpegli     = "cjpegli"
	ToolDjpegli     = "djpegli"
	ToolSSIMULACRA2 = "ssimulacra2"
	ToolButteraugli = "butteraugli_main"
	ToolHelper      = "jpegmini-helper"
)

// Resolver locates trusted native tool binaries for the current OS/architecture.
type Resolver struct {
	// SearchDirs are checked in order before falling back to PATH.
	SearchDirs []string
	// AllowPATH permits fallback to PATH lookup (useful for development/PoC).
	AllowPATH bool
}

// NewDefaultResolver returns a Resolver checking executable-relative and repo-relative
// bin/<os>-<arch> directories, with optional PATH fallback.
func NewDefaultResolver(allowPATH bool) *Resolver {
	platformDir := fmt.Sprintf("%s-%s", runtime.GOOS, runtime.GOARCH)
	var dirs []string

	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		dirs = append(dirs,
			filepath.Join(exeDir, "bin", platformDir),
			filepath.Join(exeDir, platformDir),
			exeDir,
		)
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, filepath.Join(wd, "bin", platformDir))
	}

	return &Resolver{
		SearchDirs: dirs,
		AllowPATH:  allowPATH,
	}
}

// Resolve returns the absolute path to the requested tool binary.
func (r *Resolver) Resolve(tool string) (string, error) {
	name := tool
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		name += ".exe"
	}

	for _, dir := range r.SearchDirs {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			continue
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return candidate, nil
		}
		return abs, nil
	}

	if r.AllowPATH {
		path, err := exec.LookPath(name)
		if err == nil {
			abs, absErr := filepath.Abs(path)
			if absErr == nil {
				return abs, nil
			}
			return path, nil
		}
	}

	return "", fmt.Errorf("tool %q not found for %s/%s (searched %v)", tool, runtime.GOOS, runtime.GOARCH, r.SearchDirs)
}

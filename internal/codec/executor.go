package codec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ExecError records a failed native tool execution with exit details.
type ExecError struct {
	Binary   string
	Args     []string
	ExitCode int
	Stderr   string
	Err      error
}

func (e *ExecError) Error() string {
	stderr := strings.TrimSpace(e.Stderr)
	if stderr != "" {
		return fmt.Sprintf("%s failed (exit=%d): %v: %s", e.Binary, e.ExitCode, e.Err, stderr)
	}
	return fmt.Sprintf("%s failed (exit=%d): %v", e.Binary, e.ExitCode, e.Err)
}

func (e *ExecError) Unwrap() error {
	return e.Err
}

// Executor runs native binaries safely via exec.CommandContext (no shell).
type Executor struct {
	Timeout time.Duration
}

// NewExecutor creates an Executor with a sensible default per-command timeout.
func NewExecutor(timeout time.Duration) *Executor {
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	return &Executor{Timeout: timeout}
}

// Run executes binary with args and returns stdout/stderr.
func (e *Executor) Run(ctx context.Context, binary string, args ...string) (string, string, error) {
	if binary == "" {
		return "", "", fmt.Errorf("empty binary path")
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if e.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, binary, args...)
	configureCmd(cmd)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		exitCode := -1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
		if runCtx.Err() != nil {
			err = runCtx.Err()
		}
		return stdout.String(), stderr.String(), &ExecError{
			Binary:   binary,
			Args:     args,
			ExitCode: exitCode,
			Stderr:   stderr.String(),
			Err:      err,
		}
	}

	return stdout.String(), stderr.String(), nil
}

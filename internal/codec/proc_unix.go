//go:build !windows

package codec

import "os/exec"

func configureCmd(cmd *exec.Cmd) {
	// No platform-specific console suppression needed on Unix.
}

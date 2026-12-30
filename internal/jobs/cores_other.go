//go:build !darwin && !windows

package jobs

import "runtime"

func detectPerfCores() int {
	return runtime.NumCPU()
}

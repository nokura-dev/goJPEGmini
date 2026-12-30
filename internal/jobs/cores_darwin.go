//go:build darwin

package jobs

import (
	"runtime"
	"syscall"
)

// detectPerfCores returns the number of physical performance cores (P-cores) on macOS.
// On Apple Silicon, hw.perflevel0.physicalcpu reports the P-core count directly.
// On Intel Macs where that key is absent, it falls back to hw.physicalcpu and then runtime.NumCPU.
func detectPerfCores() int {
	if n, err := syscall.SysctlUint32("hw.perflevel0.physicalcpu"); err == nil && n > 0 {
		return int(n)
	}
	if n, err := syscall.SysctlUint32("hw.physicalcpu"); err == nil && n > 0 {
		return int(n)
	}
	return runtime.NumCPU()
}

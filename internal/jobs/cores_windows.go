//go:build windows

package jobs

import (
	"encoding/binary"
	"runtime"
	"syscall"
	"unsafe"
)

const relationProcessorCore = 0

var (
	modKernel32                        = syscall.NewLazyDLL("kernel32.dll")
	procGetLogicalProcessorInfoEx      = modKernel32.NewProc("GetLogicalProcessorInformationEx")
)

// detectPerfCores returns the number of physical performance cores (highest EfficiencyClass)
// on Windows via GetLogicalProcessorInformationEx without CGO.
func detectPerfCores() int {
	var size uint32
	_, _, _ = procGetLogicalProcessorInfoEx.Call(
		uintptr(relationProcessorCore),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	if size == 0 {
		return runtime.NumCPU()
	}

	buf := make([]byte, size)
	r1, _, _ := procGetLogicalProcessorInfoEx.Call(
		uintptr(relationProcessorCore),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r1 == 0 {
		return runtime.NumCPU()
	}

	// SYSTEM_LOGICAL_PROCESSOR_INFORMATION_EX layout:
	//   uint32 Relationship (offset 0)
	//   uint32 Size         (offset 4)
	//   PROCESSOR_RELATIONSHIP:
	//     byte Flags           (offset 8)
	//     byte EfficiencyClass (offset 9)
	maxClass := -1
	var classes []int
	for offset := uint32(0); offset+10 <= size; {
		rel := binary.LittleEndian.Uint32(buf[offset : offset+4])
		entrySize := binary.LittleEndian.Uint32(buf[offset+4 : offset+8])
		if entrySize == 0 || offset+entrySize > size {
			break
		}
		if rel == relationProcessorCore {
			eff := int(buf[offset+9])
			classes = append(classes, eff)
			if eff > maxClass {
				maxClass = eff
			}
		}
		offset += entrySize
	}

	if len(classes) == 0 {
		return runtime.NumCPU()
	}
	count := 0
	for _, eff := range classes {
		if eff == maxClass {
			count++
		}
	}
	if count > 0 {
		return count
	}
	return len(classes)
}

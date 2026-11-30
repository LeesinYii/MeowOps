//go:build windows

package systemtools

import (
	"sync"
	"syscall"
	"unsafe"
)

var machineCPU struct {
	sync.Mutex
	valid              bool
	idle, kernel, user uint64
}

type filetime struct {
	Low  uint32
	High uint32
}

func (t filetime) value() uint64 { return uint64(t.High)<<32 | uint64(t.Low) }

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var (
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
)

// MachineSample returns one whole-machine reading for the history recorder.
// CPU comes from the kernel's idle/kernel/user counters; memory from the
// physical status; disk from the sum of per-process I/O counters.
func MachineSample() (MachineState, error) {
	var state MachineState
	var idle, kernel, user filetime
	if result, _, callErr := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); result == 0 {
		if callErr != nil {
			return state, callErr
		}
		return state, syscall.EINVAL
	}
	machineCPU.Lock()
	if machineCPU.valid {
		idleDelta := idle.value() - machineCPU.idle
		kernelDelta := kernel.value() - machineCPU.kernel
		userDelta := user.value() - machineCPU.user
		total := kernelDelta + userDelta
		if total > 0 {
			state.CPUPercent = min(100, max(0, float64(total-idleDelta)/float64(total)*100))
		}
	}
	machineCPU.idle, machineCPU.kernel, machineCPU.user = idle.value(), kernel.value(), user.value()
	machineCPU.valid = true
	machineCPU.Unlock()

	var memory memoryStatusEx
	memory.Length = uint32(unsafe.Sizeof(memory))
	if result, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&memory))); result != 0 {
		state.MemoryTotal = memory.TotalPhys
		if memory.AvailPhys <= memory.TotalPhys {
			state.MemoryUsed = memory.TotalPhys - memory.AvailPhys
		}
	}

	processes, err := Processes()
	if err == nil {
		for _, process := range processes {
			state.DiskRead += process.DiskRead
			state.DiskWrite += process.DiskWrite
		}
	}
	network, netErr := NetworkCounters()
	if netErr == nil {
		state.NetReceived = network.Received
		state.NetSent = network.Sent
	}
	return state, nil
}

//go:build windows

package systemtools

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pdhFmtDouble  = 0x00000200
	pdhCounter3D  = `\GPU Engine(*)\Utilization Percentage`
	pdhMoreDataHR = 0x800007D2
	pdhInvalidHR  = 0xC0000BBA
)

type gpuCounterValue struct {
	Status      uint32
	pad         uint32
	DoubleValue float64
}

type gpuCounterItem struct {
	Name  *uint16
	Value gpuCounterValue
}

var gpuMonitor struct {
	sync.Once
	mutex     sync.Mutex
	value     float64
	processes map[uint32]float64
	available bool
	err       error
}

// GPUUtilization returns the busiest 3D engine's percentage. PDH enumerates
// hundreds of engine instances on a real GPU, which can take seconds, so the
// query runs once in the background and the page reads its latest sample.
func GPUUtilization() (float64, bool, error) {
	gpuMonitor.Do(func() { go gpuSampleLoop() })
	gpuMonitor.mutex.Lock()
	defer gpuMonitor.mutex.Unlock()
	return gpuMonitor.value, gpuMonitor.available, gpuMonitor.err
}

// GPUProcessUsage returns the latest per-process engine percentage, keyed by
// PID. A process can own several engine instances, so the busiest one wins.
func GPUProcessUsage() map[uint32]float64 {
	gpuMonitor.Do(func() { go gpuSampleLoop() })
	gpuMonitor.mutex.Lock()
	defer gpuMonitor.mutex.Unlock()
	if len(gpuMonitor.processes) == 0 {
		return nil
	}
	processes := make(map[uint32]float64, len(gpuMonitor.processes))
	for pid, value := range gpuMonitor.processes {
		processes[pid] = value
	}
	return processes
}

func setGPUSample(value float64, processes map[uint32]float64, available bool, err error) {
	gpuMonitor.mutex.Lock()
	gpuMonitor.value, gpuMonitor.processes, gpuMonitor.available, gpuMonitor.err = value, processes, available, err
	gpuMonitor.mutex.Unlock()
}

func gpuSampleLoop() {
	dll := windows.NewLazySystemDLL("pdh.dll")
	openQuery := dll.NewProc("PdhOpenQueryW")
	addEnglish := dll.NewProc("PdhAddEnglishCounterW")
	addCounter := dll.NewProc("PdhAddCounterW")
	collect := dll.NewProc("PdhCollectQueryData")
	getArray := dll.NewProc("PdhGetFormattedCounterArrayW")

	var query uintptr
	if status, _, _ := openQuery.Call(0, 0, uintptr(unsafe.Pointer(&query))); status != 0 {
		setGPUSample(0, nil, false, fmt.Errorf("systemtools: PdhOpenQuery failed: 0x%x", status))
		return
	}
	var counter uintptr
	path, _ := windows.UTF16PtrFromString(pdhCounter3D)
	status, _, _ := addEnglish.Call(query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&counter)))
	if status != 0 {
		status, _, _ = addCounter.Call(query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&counter)))
	}
	if status != 0 {
		setGPUSample(0, nil, false, fmt.Errorf("systemtools: no GPU engine counter: 0x%x", status))
		return
	}
	setGPUSample(0, nil, true, nil)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		collect.Call(query)
		value, processes, err := readGPUSample(getArray, counter)
		if err != nil {
			setGPUSample(0, nil, false, err)
			return
		}
		setGPUSample(value, processes, true, nil)
	}
}

func readGPUSample(getArray *windows.LazyProc, counter uintptr) (float64, map[uint32]float64, error) {
	var size, count uint32
	status, _, _ := getArray.Call(counter, pdhFmtDouble,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if size == 0 {
		if uint32(status) != pdhMoreDataHR && status != 0 {
			return 0, nil, fmt.Errorf("systemtools: PdhGetFormattedCounterArray failed: 0x%x", status)
		}
		return 0, nil, nil
	}
	buffer := make([]byte, size)
	status, _, _ = getArray.Call(counter, pdhFmtDouble,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buffer[0])))
	if status != 0 && status != pdhInvalidHR {
		return 0, nil, fmt.Errorf("systemtools: PdhGetFormattedCounterArray failed: 0x%x", status)
	}
	if count == 0 {
		return 0, nil, nil
	}
	items := unsafe.Slice((*gpuCounterItem)(unsafe.Pointer(&buffer[0])), int(count))
	threeD, any := 0.0, 0.0
	processes := map[uint32]float64{}
	for _, item := range items {
		name := strings.ToLower(windows.UTF16PtrToString(item.Name))
		value := item.Value.DoubleValue
		if value < 0 || value > 1000 {
			continue
		}
		if value > any {
			any = value
		}
		if strings.Contains(name, "engtype_3d") && value > threeD {
			threeD = value
		}
		if pid := gpuInstancePID(name); pid != 0 && value > processes[pid] {
			processes[pid] = value
		}
	}
	if threeD == 0 {
		threeD = any
	}
	if threeD > 100 {
		threeD = 100
	}
	for pid, value := range processes {
		if value > 100 {
			processes[pid] = 100
		}
	}
	return threeD, processes, nil
}

// gpuInstancePID pulls the numeric tail out of PDH's
// pid_1234_luid_..._engtype_3D instance name.
func gpuInstancePID(name string) uint32 {
	const marker = "pid_"
	start := strings.Index(name, marker)
	if start < 0 {
		return 0
	}
	start += len(marker)
	end := start
	for end < len(name) && name[end] >= '0' && name[end] <= '9' {
		end++
	}
	if end == start {
		return 0
	}
	var pid uint64
	for index := start; index < end; index++ {
		pid = pid*10 + uint64(name[index]-'0')
	}
	if pid == 0 || pid > 0xFFFFFFFF {
		return 0
	}
	return uint32(pid)
}

//go:build windows

package systemtools

import (
	"encoding/binary"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// performanceInformation mirrors the Win32 PERFORMANCE_INFORMATION structure.
// The counters are page counts; PageSize converts them to bytes.
type performanceInformation struct {
	Cb                uint32
	CommitTotal       uintptr
	CommitLimit       uintptr
	CommitPeak        uintptr
	PhysicalTotal     uintptr
	PhysicalAvailable uintptr
	SystemCache       uintptr
	KernelTotal       uintptr
	KernelPaged       uintptr
	KernelNonpaged    uintptr
	PageSize          uintptr
	HandleCount       uint32
	ProcessCount      uint32
	ThreadCount       uint32
}

var (
	psapi                                  = windows.NewLazySystemDLL("psapi.dll")
	procGetPhysicallyInstalledSystemMemory = kernel32.NewProc("GetPhysicallyInstalledSystemMemory")
	procGetPerformanceInfo                 = psapi.NewProc("GetPerformanceInfo")
	procGetSystemFirmwareTable             = kernel32.NewProc("GetSystemFirmwareTable")
)

const (
	firmwareTableRSMB        = 0x52534D42 // 'RSMB'
	smbiosTypeMemoryDevice   = 17
	smbiosTypeMemoryArray    = 16
	smbiosSizeExtended       = 0x7FFF
	smbiosSizeUnknown        = 0xFFFF
	displayClassRegistryPath = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
)

// MemoryInfo reads the physical modules from SMBIOS and the live counters from
// Windows. Firmware and graphics reservations are derived from the gap between
// the installed modules and the memory Windows can actually use.
func MemoryInfo() (MemoryDetails, error) {
	var info MemoryDetails
	var status memoryStatusEx
	status.Length = uint32(unsafe.Sizeof(status))
	if result, _, callErr := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status))); result == 0 {
		if callErr != nil {
			return info, callErr
		}
		return info, syscall.EINVAL
	}
	info.Visible = status.TotalPhys
	if status.AvailPhys <= status.TotalPhys {
		info.Used = status.TotalPhys - status.AvailPhys
	}
	info.Available = status.AvailPhys

	var performance performanceInformation
	performance.Cb = uint32(unsafe.Sizeof(performance))
	if result, _, _ := procGetPerformanceInfo.Call(uintptr(unsafe.Pointer(&performance)), uintptr(unsafe.Sizeof(performance))); result != 0 {
		page := uint64(performance.PageSize)
		info.Committed = uint64(performance.CommitTotal) * page
		info.CommitLimit = uint64(performance.CommitLimit) * page
		info.Cached = uint64(performance.SystemCache) * page
		info.PagedPool = uint64(performance.KernelPaged) * page
		info.NonPagedPool = uint64(performance.KernelNonpaged) * page
	}

	modules, slots := smbiosMemoryDevices()
	info.Modules = modules
	info.SlotsTotal = slots
	var moduleTotal uint64
	for _, module := range modules {
		moduleTotal += module.Capacity
	}
	info.Installed = moduleTotal
	var physicalKB uint64
	if result, _, _ := procGetPhysicallyInstalledSystemMemory.Call(uintptr(unsafe.Pointer(&physicalKB))); result != 0 {
		if bytes := physicalKB << 10; bytes > info.Installed {
			info.Installed = bytes
		}
	}
	if info.Installed == 0 {
		info.Installed = info.Visible
	}
	if info.Installed > info.Visible {
		info.HardwareReserved = info.Installed - info.Visible
	}

	info.GPUName, info.GPUDedicated = displayAdapterMemory()
	if info.GPUDedicated > 0 && info.HardwareReserved > 0 && info.GPUDedicated <= info.HardwareReserved+(16<<20) {
		info.GPUReserved = min(info.GPUDedicated, info.HardwareReserved)
		info.OtherReserved = info.HardwareReserved - info.GPUReserved
	} else {
		info.OtherReserved = info.HardwareReserved
	}

	for _, module := range modules {
		if info.Type == "" {
			info.Type = module.Type
		} else if info.Type != module.Type {
			info.Type = "Mixed"
		}
		if module.ConfiguredSpeed > info.Speed {
			info.Speed = module.ConfiguredSpeed
		}
		if info.FormFactor == "" {
			info.FormFactor = module.FormFactor
		} else if info.FormFactor != module.FormFactor {
			info.FormFactor = "mixed"
		}
	}
	return info, nil
}

func smbiosMemoryDevices() ([]MemoryModule, int) {
	size, _, _ := procGetSystemFirmwareTable.Call(firmwareTableRSMB, 0, 0, 0)
	if size == 0 {
		return nil, 0
	}
	buffer := make([]byte, size)
	if result, _, _ := procGetSystemFirmwareTable.Call(firmwareTableRSMB, 0,
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer))); result == 0 {
		return nil, 0
	}
	if len(buffer) < 8 {
		return nil, 0
	}
	length := int(binary.LittleEndian.Uint32(buffer[4:8]))
	table := buffer[8:]
	if length < len(table) {
		table = table[:length]
	}

	var modules []MemoryModule
	slots := 0
	for offset := 0; offset+4 <= len(table); {
		kind := table[offset]
		formattedLength := int(table[offset+1])
		if formattedLength < 4 || offset+formattedLength > len(table) {
			break
		}
		formatted := table[offset : offset+formattedLength]
		switch kind {
		case smbiosTypeMemoryArray:
			if formattedLength >= 0x0F {
				slots = int(binary.LittleEndian.Uint16(formatted[0x0D:0x0F]))
			}
		case smbiosTypeMemoryDevice:
			if module, ok := smbiosMemoryDevice(table, offset, formatted); ok {
				modules = append(modules, module)
			}
		}
		offset = smbiosNextStructure(table, offset, formattedLength)
	}
	if slots < len(modules) {
		slots = len(modules)
	}
	return modules, slots
}

func smbiosMemoryDevice(table []byte, offset int, formatted []byte) (MemoryModule, bool) {
	if len(formatted) < 0x15 {
		return MemoryModule{}, false
	}
	sizeMB := binary.LittleEndian.Uint16(formatted[0x0C:0x0E])
	if sizeMB == smbiosSizeUnknown {
		return MemoryModule{}, false
	}
	capacity := uint64(sizeMB) << 20
	if sizeMB == smbiosSizeExtended && len(formatted) >= 0x20 {
		capacity = uint64(binary.LittleEndian.Uint32(formatted[0x1C:0x20])) << 20
	}
	if capacity == 0 {
		return MemoryModule{}, false
	}
	module := MemoryModule{
		Locator:      smbiosString(table, offset, len(formatted), int(formatted[0x10])),
		Bank:         smbiosString(table, offset, len(formatted), int(formatted[0x11])),
		Manufacturer: smbiosString(table, offset, len(formatted), int(formatted[0x17])),
		PartNumber:   smbiosString(table, offset, len(formatted), int(formatted[0x1A])),
		Capacity:     capacity,
		Type:         smbiosMemoryType(formatted[0x12]),
		FormFactor:   smbiosFormFactor(formatted[0x0E]),
		Speed:        uint32(binary.LittleEndian.Uint16(formatted[0x15:0x17])),
	}
	if len(formatted) >= 0x22 {
		if configured := binary.LittleEndian.Uint16(formatted[0x20:0x22]); configured != 0 {
			module.ConfiguredSpeed = uint32(configured)
		}
	}
	if module.ConfiguredSpeed == 0 {
		module.ConfiguredSpeed = module.Speed
	}
	return module, true
}

func smbiosNextStructure(table []byte, offset, formattedLength int) int {
	next := offset + formattedLength
	for next+1 < len(table) {
		if table[next] == 0 && table[next+1] == 0 {
			return next + 2
		}
		next++
	}
	return len(table)
}

func smbiosString(table []byte, offset, formattedLength, index int) string {
	if index == 0 {
		return ""
	}
	position := offset + formattedLength
	for current := 1; position < len(table); current++ {
		end := position
		for end < len(table) && table[end] != 0 {
			end++
		}
		if end >= len(table) || end == position {
			return ""
		}
		if current == index {
			return strings.TrimSpace(string(table[position:end]))
		}
		position = end + 1
	}
	return ""
}

func smbiosMemoryType(code byte) string {
	switch code {
	case 0x03:
		return "DRAM"
	case 0x12:
		return "DDR"
	case 0x13:
		return "DDR2"
	case 0x18:
		return "DDR3"
	case 0x1A:
		return "DDR4"
	case 0x1B:
		return "LPDDR"
	case 0x1C:
		return "LPDDR2"
	case 0x1D:
		return "LPDDR3"
	case 0x1E:
		return "LPDDR4"
	case 0x1F:
		return "LPDDR4X"
	case 0x20:
		return "DDR5"
	case 0x21:
		return "LPDDR5"
	case 0x22:
		return "HBM3"
	case 0x23:
		return "LPDDR5"
	case 0x24:
		return "HBM3E"
	}
	return "Unknown"
}

func smbiosFormFactor(code byte) string {
	switch code {
	case 0x09:
		return "dimm"
	case 0x0B:
		return "onboard"
	case 0x0D:
		return "sodimm"
	case 0x10:
		return "onboard"
	}
	return "onboard"
}

// displayAdapterMemory returns the largest dedicated video memory Windows has
// recorded for a display adapter. On a unified-memory machine this is the UMA
// frame buffer the firmware reserved for the GPU.
func displayAdapterMemory() (string, uint64) {
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClassRegistryPath, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return "", 0
	}
	defer root.Close()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return "", 0
	}
	var bestName string
	var bestMemory uint64
	for _, name := range names {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClassRegistryPath+`\`+name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		description, _, _ := key.GetStringValue("DriverDesc")
		memory, _, _ := key.GetIntegerValue("HardwareInformation.qwMemorySize")
		key.Close()
		if memory > bestMemory {
			bestMemory = memory
			bestName = description
		}
	}
	return bestName, bestMemory
}

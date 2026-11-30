//go:build windows

package systemtools

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// serviceCache keeps the service-to-process map for a short while. Service
// start and stop are rare compared with the twice-a-second process refresh.
var serviceCache struct {
	sync.Mutex
	at     time.Time
	values map[uint32]string
}

// serviceNamesByPID maps a process ID to the services it hosts. One svchost can
// carry several names; they are joined so the process table and its search can
// still show what a person knows the process by.
func serviceNamesByPID() (map[uint32]string, error) {
	serviceCache.Lock()
	defer serviceCache.Unlock()
	if !serviceCache.at.IsZero() && time.Since(serviceCache.at) < 30*time.Second {
		return serviceCache.values, nil
	}
	values, err := enumerateServiceNames()
	if err != nil {
		// Some machines' service databases make EnumServicesStatusEx return
		// RPC_X_BAD_STUB_DATA even though sc.exe can still enumerate them.
		values, err = serviceNamesFromSc()
	}
	if err != nil {
		return nil, err
	}
	serviceCache.at = time.Now()
	serviceCache.values = values
	return values, nil
}

func enumerateServiceNames() (map[uint32]string, error) {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(manager)

	buffer := make([]byte, 1<<20)
	var needed, returned uint32
	err = windows.EnumServicesStatusEx(manager, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32,
		windows.SERVICE_ACTIVE, &buffer[0], uint32(len(buffer)), &needed, &returned, nil, nil)
	if err != nil && err != windows.ERROR_MORE_DATA {
		return nil, fmt.Errorf("systemtools: EnumServicesStatusEx failed: %w", err)
	}
	if returned == 0 {
		return map[uint32]string{}, nil
	}
	entries := unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buffer[0])), int(returned))
	out := make(map[uint32]string, 64)
	for _, entry := range entries {
		pid := entry.ServiceStatusProcess.ProcessId
		name := windows.UTF16PtrToString(entry.ServiceName)
		if pid == 0 || name == "" {
			continue
		}
		out[pid] = joinServiceName(out[pid], name)
	}
	return out, nil
}

// serviceNamesFromSc reads the same table through sc.exe when the service
// control manager refuses the RPC call. sc.exe labels its fields in English on
// every Windows language, and SERVICE_NAME is the stable service ID.
func serviceNamesFromSc() (map[uint32]string, error) {
	command := exec.Command("sc.exe", "queryex", "type=", "service", "state=", "all")
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("systemtools: sc queryex failed: %w", err)
	}
	out := make(map[uint32]string, 64)
	name := ""
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "SERVICE_NAME:") {
			name = strings.TrimSpace(strings.TrimPrefix(line, "SERVICE_NAME:"))
			continue
		}
		if name == "" || !strings.HasPrefix(line, "PID") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "PID"))
		value = strings.TrimSpace(strings.TrimPrefix(value, ":"))
		pid, parseErr := strconv.ParseUint(value, 10, 32)
		if parseErr != nil || pid == 0 {
			continue
		}
		out[uint32(pid)] = joinServiceName(out[uint32(pid)], name)
	}
	return out, nil
}

func joinServiceName(existing, name string) string {
	if existing == "" {
		return name
	}
	return existing + ", " + name
}

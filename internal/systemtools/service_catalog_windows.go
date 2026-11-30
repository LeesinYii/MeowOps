//go:build windows

package systemtools

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/text/encoding/simplifiedchinese"
)

var serviceCatalogCache struct {
	sync.Mutex
	at     time.Time
	values []Service
}

var serviceQueryMu sync.Mutex

// Services lists the installed Win32 services with the state Windows reports.
// EnumServicesStatusEx is known to fail with RPC_X_BAD_STUB_DATA on some
// machines, so the enumeration goes through sc.exe, whose block format is
// stable on every Windows language. The configuration fields come straight
// from the service registry key, which keeps the whole list to one subprocess.
func Services() ([]Service, error) {
	serviceCatalogCache.Lock()
	defer serviceCatalogCache.Unlock()
	if !serviceCatalogCache.at.IsZero() && time.Since(serviceCatalogCache.at) < 10*time.Second {
		return serviceCatalogCache.values, nil
	}
	values, err := servicesFromSc()
	if err != nil {
		return nil, err
	}
	for index := range values {
		decorateService(&values[index])
	}
	sort.SliceStable(values, func(i, j int) bool {
		left, right := values[i], values[j]
		if (left.Status == "Running") != (right.Status == "Running") {
			return left.Status == "Running"
		}
		name := strings.ToLower(left.DisplayName)
		other := strings.ToLower(right.DisplayName)
		if name == other {
			return left.Name < right.Name
		}
		return name < other
	})
	serviceCatalogCache.at = time.Now()
	serviceCatalogCache.values = values
	return values, nil
}

func servicesFromSc() ([]Service, error) {
	serviceQueryMu.Lock()
	defer serviceQueryMu.Unlock()
	command := exec.Command("sc.exe", "queryex", "type=", "service", "state=", "all")
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("systemtools: sc query failed: %w", err)
	}
	var out []Service
	var current *Service
	flush := func() {
		if current != nil && current.Name != "" {
			out = append(out, *current)
		}
		current = nil
	}
	for _, raw := range strings.Split(string(output), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			flush()
			continue
		}
		key, value, ok := splitServiceField(line)
		if !ok {
			continue
		}
		switch key {
		case "SERVICE_NAME":
			flush()
			current = &Service{Name: value, DisplayName: value}
		case "DISPLAY_NAME":
			if current != nil {
				current.DisplayName = value
			}
		case "STATE":
			if current != nil {
				fields := strings.Fields(value)
				if len(fields) > 0 {
					if code, parseErr := strconv.ParseUint(fields[0], 10, 32); parseErr == nil {
						current.StateCode = uint32(code)
					}
				}
				current.Status = serviceStateName(current.StateCode)
			}
		case "PID":
			if current != nil {
				if pid, parseErr := strconv.ParseUint(value, 10, 32); parseErr == nil {
					current.PID = uint32(pid)
				}
			}
		}
	}
	flush()
	return out, nil
}

func splitServiceField(line string) (string, string, bool) {
	index := strings.Index(line, ":")
	if index <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(line[:index])
	value := strings.TrimSpace(line[index+1:])
	return key, value, key != ""
}

func serviceStateName(code uint32) string {
	switch code {
	case 1:
		return "Stopped"
	case 2:
		return "Starting"
	case 3:
		return "Stopping"
	case 4:
		return "Running"
	case 5:
		return "Continuing"
	case 6:
		return "Pausing"
	case 7:
		return "Paused"
	}
	return "Unknown"
}

func decorateService(service *Service) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Services\`+service.Name, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	if value, _, err := key.GetIntegerValue("Start"); err == nil {
		service.StartCode = uint32(value)
	}
	if service.StartCode == 2 {
		if delayed, _, err := key.GetIntegerValue("DelayedAutoStart"); err == nil && delayed != 0 {
			service.Delayed = true
		}
	}
	service.StartType = serviceStartName(service.StartCode, service.Delayed)
	if value, _, err := key.GetStringValue("ImagePath"); err == nil {
		service.BinaryPath = expandWindowsEnv(value)
	}
	if value, _, err := key.GetStringValue("ObjectName"); err == nil {
		service.Account = value
	}
	if value, _, err := key.GetStringValue("Description"); err == nil {
		service.Description = resolveServiceText(strings.TrimSpace(value))
	}
	if value, _, err := key.GetStringValue("DisplayName"); err == nil && strings.TrimSpace(value) != "" {
		service.DisplayName = resolveServiceText(value)
	}
	if service.DisplayName == "" || strings.HasPrefix(service.DisplayName, "@") {
		service.DisplayName = service.Name
	}
}

var (
	shlwapi                  = windows.NewLazySystemDLL("shlwapi.dll")
	procSHLoadIndirectString = shlwapi.NewProc("SHLoadIndirectString")
)

// resolveServiceText turns Windows resource references such as
// "@%SystemRoot%\system32\appinfo.dll,-100" into the display name they stand
// for. Strings that are not references are returned unchanged.
func resolveServiceText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "@") {
		return value
	}
	source, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return value
	}
	buffer := make([]uint16, 1024)
	result, _, _ := procSHLoadIndirectString.Call(
		uintptr(unsafe.Pointer(source)),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
		0,
	)
	if result == 0 {
		return value
	}
	resolved := strings.TrimSpace(windows.UTF16ToString(buffer))
	if resolved == "" {
		return value
	}
	return resolved
}

func serviceStartName(code uint32, delayed bool) string {
	switch code {
	case 0:
		return "Boot"
	case 1:
		return "System"
	case 2:
		if delayed {
			return "Automatic (Delayed)"
		}
		return "Automatic"
	case 3:
		return "Manual"
	case 4:
		return "Disabled"
	}
	return "Unknown"
}

func expandWindowsEnv(value string) string {
	if !strings.Contains(value, "%") {
		return value
	}
	return os.Expand(value, func(name string) string {
		for _, entry := range os.Environ() {
			key, value, ok := strings.Cut(entry, "=")
			if ok && strings.EqualFold(key, name) {
				return value
			}
		}
		return "%" + name + "%"
	})
}

// StartService asks the service control manager to start one service.
func StartService(name string) error {
	defer serviceCatalogInvalidate()
	return runServiceCommand("start", name)
}

func StopService(name string) error {
	defer serviceCatalogInvalidate()
	return runServiceCommand("stop", name)
}

// RestartService stops a running service, waits for it to settle, then starts
// it again. A service already stopped is only started.
func RestartService(name string) error {
	defer serviceCatalogInvalidate()
	if status := serviceStateCode(name); status == 4 {
		if err := runServiceCommand("stop", name); err != nil {
			return err
		}
		if !waitServiceState(name, 1, 20*time.Second) {
			return fmt.Errorf("systemtools: service %s did not stop in time", name)
		}
	}
	return runServiceCommand("start", name)
}

// SetServiceStart changes the configured launch mode. mode is one of auto,
// delayed-auto, manual, disabled, boot or system.
func SetServiceStart(name, mode string) error {
	defer serviceCatalogInvalidate()
	switch mode {
	case "auto", "delayed-auto", "manual", "disabled", "boot", "system":
	default:
		return fmt.Errorf("systemtools: unknown service start mode %q", mode)
	}
	return runServiceCommand("config", name, "start=", mode)
}

func serviceStateCode(name string) uint32 {
	serviceQueryMu.Lock()
	defer serviceQueryMu.Unlock()
	command := exec.Command("sc.exe", "query", name)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := command.Output()
	if err != nil {
		return 0
	}
	for _, raw := range strings.Split(string(output), "\n") {
		key, value, ok := splitServiceField(strings.TrimSpace(strings.TrimSuffix(raw, "\r")))
		if ok && key == "STATE" {
			fields := strings.Fields(value)
			if len(fields) > 0 {
				if code, parseErr := strconv.ParseUint(fields[0], 10, 32); parseErr == nil {
					return uint32(code)
				}
			}
		}
	}
	return 0
}

func waitServiceState(name string, want uint32, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if serviceStateCode(name) == want {
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return serviceStateCode(name) == want
}

func runServiceCommand(args ...string) error {
	serviceQueryMu.Lock()
	defer serviceQueryMu.Unlock()
	command := exec.Command("sc.exe", args...)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := command.CombinedOutput()
	if err == nil {
		return nil
	}
	text := decodeScConsoleText(output)
	if scAccessDenied(err, text) {
		return ErrServiceAccessDenied
	}
	if text != "" {
		return fmt.Errorf("systemtools: %s", firstScErrorLine(text))
	}
	return fmt.Errorf("systemtools: sc %s: %w", strings.Join(args, " "), err)
}

// sc.exe writes its messages in the console's ANSI code page. On a Chinese
// Windows that is GBK, and decoding it as UTF-8 turns the entire message into
// replacement characters. Keep UTF-8 output untouched and fall back to GBK.
func decodeScConsoleText(output []byte) string {
	if utf8.Valid(output) {
		return strings.TrimSpace(string(output))
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(output)
	if err != nil {
		return strings.TrimSpace(string(output))
	}
	return strings.TrimSpace(string(decoded))
}

func scAccessDenied(err error, text string) bool {
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 5 {
		return true
	}
	lower := strings.ToLower(text)
	for _, marker := range []string{
		"access is denied",
		"access denied",
		"拒绝访问",
		"存取被拒",
		"存取遭到拒絕",
	} {
		if strings.Contains(lower, strings.ToLower(marker)) {
			return true
		}
	}
	return false
}

func firstScErrorLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return text
}

func serviceCatalogInvalidate() {
	serviceCatalogCache.Lock()
	serviceCatalogCache.at = time.Time{}
	serviceCatalogCache.Unlock()
}

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

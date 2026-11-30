//go:build windows

package systemtools

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	processQueryLimitedInformation = 0x1000
	processTerminate               = 0x0001
	th32csSnapProcess              = 0x00000002
)

var (
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procK32GetProcessMemoryInfo  = kernel32.NewProc("K32GetProcessMemoryInfo")
	procGetProcessIoCounters     = kernel32.NewProc("GetProcessIoCounters")
	procGetProcessInformation    = kernel32.NewProc("GetProcessInformation")
	procSetProcessInformation    = kernel32.NewProc("SetProcessInformation")
	ntdll                        = windows.NewLazySystemDLL("ntdll.dll")
	procNtSuspendProcess         = ntdll.NewProc("NtSuspendProcess")
	procNtResumeProcess          = ntdll.NewProc("NtResumeProcess")
	dbghelp                      = windows.NewLazySystemDLL("dbghelp.dll")
	procMiniDumpWriteDump        = dbghelp.NewProc("MiniDumpWriteDump")
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
)

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type processPowerThrottlingState struct {
	Version     uint32
	ControlMask uint32
	StateMask   uint32
}

type memoryPriorityInformation struct {
	MemoryPriority uint32
}

const (
	processPowerThrottlingClass = 4
	processPowerThrottlingSpeed = 0x1
	processMemoryPriorityClass  = 0
)

// Supported reports whether this build can answer the page's queries.
func Supported() bool { return true }

type processMemoryCountersEx struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

// Processes reads one snapshot of every process. The snapshot and the per-process
// opens are the only work it does; a process it may not open still appears with
// its name, PID and parent, and zeroed counters.
func Processes() ([]Process, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(th32csSnapProcess, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)

	out := make([]Process, 0, 256)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		p := Process{
			PID:       entry.ProcessID,
			ParentPID: entry.ParentProcessID,
			Name:      decodeUTF16(entry.ExeFile[:]),
			Threads:   entry.Threads,
		}
		out = append(out, enrichProcess(p))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("systemtools: no processes in the snapshot: %w", err)
	}
	if services, serviceErr := serviceNamesByPID(); serviceErr == nil {
		for index := range out {
			out[index].Service = services[out[index].PID]
		}
	}
	return out, nil
}

func enrichProcess(p Process) Process {
	handle, err := windows.OpenProcess(processQueryLimitedInformation, false, p.PID)
	if err != nil {
		return p
	}
	defer windows.CloseHandle(handle)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user); err == nil {
		p.CreateTime = filetimeTicks(created)
		p.CPUTime = filetimeTicks(kernel) + filetimeTicks(user)
	}
	var counters processMemoryCountersEx
	counters.CB = uint32(unsafe.Sizeof(counters))
	if ret, _, _ := procK32GetProcessMemoryInfo.Call(uintptr(handle), uintptr(unsafe.Pointer(&counters)), uintptr(counters.CB)); ret != 0 {
		p.WorkingSet = uint64(counters.WorkingSetSize)
		p.PrivateBytes = uint64(counters.PrivateUsage)
	}
	var io ioCounters
	if ret, _, _ := procGetProcessIoCounters.Call(uintptr(handle), uintptr(unsafe.Pointer(&io))); ret != 0 {
		p.DiskRead = io.ReadTransferCount
		p.DiskWrite = io.WriteTransferCount
	}
	if priority, err := windows.GetPriorityClass(handle); err == nil {
		p.PriorityClass = priority
	}
	pathBuffer := make([]uint16, 1024)
	pathSize := uint32(len(pathBuffer))
	if err := windows.QueryFullProcessImageName(handle, 0, &pathBuffer[0], &pathSize); err == nil && pathSize > 0 {
		p.ExecutablePath = windows.UTF16ToString(pathBuffer[:pathSize])
	}
	if commandLine, ok := readCommandLine(handle); ok {
		p.CommandLine = commandLine
	}
	var throttling processPowerThrottlingState
	throttling.Version = 1
	if ret, _, _ := procGetProcessInformation.Call(uintptr(handle), processPowerThrottlingClass,
		uintptr(unsafe.Pointer(&throttling)), unsafe.Sizeof(throttling)); ret != 0 {
		p.Efficiency = throttling.StateMask&processPowerThrottlingSpeed != 0
	}
	if priority, ok := readIOPriority(handle); ok {
		p.IOPriority, p.IOPriorityKnown = priority, true
	}
	if priority, ok := readMemoryPriority(handle); ok {
		p.MemoryPriority = priority
	}
	var sessionID uint32
	if err := windows.ProcessIdToSessionId(p.PID, &sessionID); err == nil {
		p.SessionID, p.SessionIDKnown = sessionID, true
	}
	var handles uint32
	if err := windows.NtQueryInformationProcess(handle, windows.ProcessHandleCount, unsafe.Pointer(&handles), 4, nil); err == nil {
		p.Handles = handles
	}
	return p
}

type unicodeString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        *uint16
}

// readCommandLine asks ntdll for the process's recorded command line. Windows
// returns a UNICODE_STRING followed by the characters in the same allocation,
// so the first query gets the needed size and the second fills the buffer.
func readCommandLine(handle windows.Handle) (string, bool) {
	const processCommandLineInformation = 60
	var size uint32
	_ = windows.NtQueryInformationProcess(handle, processCommandLineInformation, nil, 0, &size)
	if size == 0 || size > 1<<20 {
		return "", false
	}
	buffer := make([]byte, size+64)
	var written uint32
	if err := windows.NtQueryInformationProcess(handle, processCommandLineInformation,
		unsafe.Pointer(&buffer[0]), uint32(len(buffer)), &written); err != nil {
		return "", false
	}
	value := (*unicodeString)(unsafe.Pointer(&buffer[0]))
	if value.Buffer == nil || value.Length == 0 || value.Length%2 != 0 {
		return "", false
	}
	runes := unsafe.Slice(value.Buffer, int(value.Length/2))
	commandLine := windows.UTF16ToString(runes)
	if commandLine == "" {
		return "", false
	}
	return commandLine, true
}

func readIOPriority(handle windows.Handle) (uint32, bool) {
	var value uint32
	if err := windows.NtQueryInformationProcess(handle, windows.ProcessIoPriority, unsafe.Pointer(&value), 4, nil); err != nil {
		return 0, false
	}
	if value > 4 {
		return 0, false
	}
	return value, true
}

func readMemoryPriority(handle windows.Handle) (uint32, bool) {
	var information memoryPriorityInformation
	ret, _, _ := procGetProcessInformation.Call(uintptr(handle), processMemoryPriorityClass,
		uintptr(unsafe.Pointer(&information)), unsafe.Sizeof(information))
	if ret == 0 || information.MemoryPriority < 1 || information.MemoryPriority > 5 {
		return 0, false
	}
	return information.MemoryPriority, true
}

// ApplicationWindows maps the processes that own a visible top-level window to
// the window's title. The process page uses it to split the table into the
// applications a person can see and the background processes behind them, the
// way the reference task manager does.
func ApplicationWindows() (map[uint32]string, error) {
	out := make(map[uint32]string, 32)
	callback := windows.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
			return 1
		}
		// Owned dialogs and tool windows belong to their parent application;
		// counting them separately would list the same app twice.
		style, _, _ := procGetWindowLongPtrW.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE = -20
		if uint32(style)&0x00000080 != 0 {                            // WS_EX_TOOLWINDOW
			return 1
		}
		var pid uint32
		procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			return 1
		}
		var title [512]uintptr
		count, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		if count == 0 {
			return 1
		}
		text := windows.UTF16ToString((*[512]uint16)(unsafe.Pointer(&title[0]))[:count])
		text = strings.TrimSpace(text)
		if text == "" {
			return 1
		}
		if _, ok := out[pid]; !ok {
			out[pid] = text
		}
		return 1
	})
	if ret, _, _ := procEnumWindows.Call(callback, 0); ret == 0 {
		return out, fmt.Errorf("systemtools: EnumWindows failed")
	}
	return out, nil
}

// ProcessNames maps a PID to its executable name, for the connection table,
// without opening every process.
func ProcessNames() (map[uint32]string, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(th32csSnapProcess, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	names := make(map[uint32]string, 256)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		names[entry.ProcessID] = decodeUTF16(entry.ExeFile[:])
	}
	return names, nil
}

// KillTree ends the process and every process below it. It refuses the idle and
// system PIDs and the processes Windows itself runs on, which a task manager
// should not be talked into ending by a stray click.
func KillTree(pid uint32) (int, error) {
	if pid == 0 || pid == 4 || pid == uint32(os.Getpid()) {
		return 0, fmt.Errorf("systemtools: refusing to end PID %d", pid)
	}
	processes, err := Processes()
	if err != nil {
		return 0, err
	}
	byPID := make(map[uint32]string, len(processes))
	children := make(map[uint32][]uint32, len(processes))
	for _, p := range processes {
		byPID[p.PID] = p.Name
		children[p.ParentPID] = append(children[p.ParentPID], p.PID)
	}
	for _, p := range processes {
		if p.PID == pid && protectedProcess(p.Name) {
			return 0, fmt.Errorf("systemtools: %s is a Windows-owned process", p.Name)
		}
	}
	order := make([]uint32, 0, 16)
	visited := make(map[uint32]bool, 16)
	var walk func(uint32)
	walk = func(id uint32) {
		if visited[id] {
			return
		}
		visited[id] = true
		for _, child := range children[id] {
			walk(child)
		}
		order = append(order, id)
	}
	walk(pid)
	// The tree is all or nothing: if any process below the target is one Windows
	// owns, ending the rest of the tree would leave it half dead, so refuse the
	// whole request before touching a single handle.
	for _, id := range order {
		if id == uint32(os.Getpid()) {
			return 0, fmt.Errorf("systemtools: the tree contains Motty itself")
		}
		if protectedProcess(byPID[id]) {
			return 0, fmt.Errorf("systemtools: the tree contains %s, a Windows-owned process", byPID[id])
		}
	}
	killed := 0
	var firstErr error
	for _, id := range order {
		name := byPID[id]
		if protectedProcess(name) {
			if firstErr == nil {
				firstErr = fmt.Errorf("systemtools: %s is a Windows-owned process", name)
			}
			continue
		}
		handle, err := windows.OpenProcess(processTerminate, false, id)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		err = windows.TerminateProcess(handle, 1)
		windows.CloseHandle(handle)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		killed++
	}
	if killed == 0 && firstErr != nil {
		return 0, firstErr
	}
	return killed, nil
}

// KillProcess ends one process without its children. It keeps the same
// protections as KillTree: Motty itself, the idle/system PIDs and the processes
// Windows owns are refused before a handle is opened.
func KillProcess(pid uint32) (int, error) {
	if pid == 0 || pid == 4 || pid == uint32(os.Getpid()) {
		return 0, fmt.Errorf("systemtools: refusing to end PID %d", pid)
	}
	processes, err := Processes()
	if err != nil {
		return 0, err
	}
	for _, p := range processes {
		if p.PID == pid && protectedProcess(p.Name) {
			return 0, fmt.Errorf("systemtools: %s is a Windows-owned process", p.Name)
		}
	}
	handle, err := windows.OpenProcess(processTerminate, false, pid)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(handle)
	if err := windows.TerminateProcess(handle, 1); err != nil {
		return 0, err
	}
	return 1, nil
}

// SetProcessPriority changes the Win32 priority class of one process.
func SetProcessPriority(pid uint32, class uint32) error {
	const processSetInformation = 0x0200
	handle, err := windows.OpenProcess(processSetInformation, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	return windows.SetPriorityClass(handle, class)
}

// RestartExplorer ends the selected Explorer process and starts a fresh shell.
// It refuses a PID that is not explorer.exe, so the menu item can never restart
// something else by mistake.
func RestartExplorer(pid uint32) error {
	processes, err := Processes()
	if err != nil {
		return err
	}
	found := false
	for _, process := range processes {
		if process.PID == pid && strings.EqualFold(process.Name, "explorer.exe") {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("systemtools: PID %d is not explorer.exe", pid)
	}
	if _, err := KillProcess(pid); err != nil {
		return err
	}
	return exec.Command("explorer.exe").Start()
}

// SetProcessIOPriority sets the I/O priority hint for disk and device
// requests: 0 very low, 1 low, 2 normal, 3 high, 4 critical.
func SetProcessIOPriority(pid uint32, priority uint32) error {
	if priority > 4 {
		return fmt.Errorf("systemtools: invalid I/O priority %d", priority)
	}
	const processSetInformation = 0x0200
	handle, err := windows.OpenProcess(processSetInformation, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	value := priority
	return windows.NtSetInformationProcess(handle, windows.ProcessIoPriority, unsafe.Pointer(&value), 4)
}

// SetProcessMemoryPriority sets the page-reclaim priority: 1 very low through
// 5 normal. Lower priorities give up their pages first when memory is tight.
func SetProcessMemoryPriority(pid uint32, priority uint32) error {
	if priority < 1 || priority > 5 {
		return fmt.Errorf("systemtools: invalid memory priority %d", priority)
	}
	const processSetInformation = 0x0200
	handle, err := windows.OpenProcess(processSetInformation, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	information := memoryPriorityInformation{MemoryPriority: priority}
	ret, _, callErr := procSetProcessInformation.Call(uintptr(handle), processMemoryPriorityClass,
		uintptr(unsafe.Pointer(&information)), unsafe.Sizeof(information))
	if ret == 0 {
		return callErr
	}
	return nil
}

// CreateMemoryDump writes a MiniDump file for one process and returns its path.
// Windows may refuse the dump for elevated or protected processes. The dump is
// written beside the user's temporary files, under Motty's own directory.
func CreateMemoryDump(pid uint32) (string, error) {
	if pid == 0 || pid == 4 {
		return "", fmt.Errorf("systemtools: PID %d has no memory to dump", pid)
	}
	const processQueryInformation = 0x0400
	const processVmRead = 0x0010
	handle, err := windows.OpenProcess(processQueryInformation|processVmRead, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(handle)
	dir := filepath.Join(os.TempDir(), "Motty", "dumps")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("motty-%d-%s.dmp", pid, time.Now().Format("20060102-150405")))
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	// MiniDumpNormal is enough for a triage dump and keeps the file bounded;
	// a full-memory dump can be larger than the process itself.
	const miniDumpNormal = 0
	ret, _, callErr := procMiniDumpWriteDump.Call(uintptr(handle), uintptr(pid), file.Fd(), miniDumpNormal, 0, 0, 0)
	if ret == 0 {
		_ = os.Remove(path)
		return "", fmt.Errorf("systemtools: MiniDumpWriteDump failed: %w", callErr)
	}
	return path, nil
}

// SetProcessEfficiency toggles Windows' power-throttling execution-speed
// restriction, the switch Task Manager calls Efficiency mode.
func SetProcessEfficiency(pid uint32, on bool) error {
	const processSetInformation = 0x0200
	handle, err := windows.OpenProcess(processSetInformation, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	state := processPowerThrottlingState{
		Version:     1,
		ControlMask: processPowerThrottlingSpeed,
	}
	if on {
		state.StateMask = processPowerThrottlingSpeed
	}
	ret, _, callErr := procSetProcessInformation.Call(uintptr(handle), processPowerThrottlingClass,
		uintptr(unsafe.Pointer(&state)), unsafe.Sizeof(state))
	if ret == 0 {
		return callErr
	}
	return nil
}

// SuspendProcess and ResumeProcess use the native process-wide calls, so every
// thread is stopped and resumed together. Their NTSTATUS is zero on success.
func SuspendProcess(pid uint32) error {
	return suspendOrResume(pid, procNtSuspendProcess)
}

func ResumeProcess(pid uint32) error {
	return suspendOrResume(pid, procNtResumeProcess)
}

func suspendOrResume(pid uint32, call *windows.LazyProc) error {
	const processSuspendResume = 0x0800
	handle, err := windows.OpenProcess(processSuspendResume, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	status, _, _ := call.Call(uintptr(handle))
	if uint32(status) != 0 {
		return fmt.Errorf("systemtools: process call failed with NTSTATUS 0x%08x", uint32(status))
	}
	return nil
}

func protectedProcess(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "system", "registry", "smss.exe", "csrss.exe", "wininit.exe", "services.exe", "lsass.exe":
		return true
	}
	return false
}

func decodeUTF16(value []uint16) string {
	return windows.UTF16ToString(value)
}

func filetimeTicks(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

// SortedNames is a small helper for tables that show names before PIDs.
func SortedNames(names map[uint32]string) []uint32 {
	out := make([]uint32, 0, len(names))
	for pid := range names {
		out = append(out, pid)
	}
	sort.Slice(out, func(i, j int) bool { return names[out[i]] < names[out[j]] })
	return out
}

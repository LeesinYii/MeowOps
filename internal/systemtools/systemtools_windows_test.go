//go:build windows

package systemtools

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestProcessesReadsTheMachine(t *testing.T) {
	processes, err := Processes()
	if err != nil {
		t.Fatal(err)
	}
	if len(processes) < 10 {
		t.Fatalf("only %d processes", len(processes))
	}
	found := false
	knownSessions := 0
	for _, process := range processes {
		if process.PID == 0 || process.PID == 4 {
			found = true
		}
		if process.PID != 0 && process.Name == "" {
			t.Fatalf("PID %d has no name", process.PID)
		}
		if process.SessionIDKnown {
			knownSessions++
		}
		if process.PID == uint32(os.Getpid()) {
			if !process.SessionIDKnown || process.SessionID == 0 {
				t.Fatalf("this test runs in a user session, got known=%v session=%d", process.SessionIDKnown, process.SessionID)
			}
			if process.Handles == 0 {
				t.Fatal("this test's own process reported no handles")
			}
			if process.CommandLine == "" {
				t.Fatal("this test's own process reported no command line")
			}
		}
	}
	if knownSessions < 3 {
		t.Fatalf("only %d processes reported their session", knownSessions)
	}
	if !found {
		t.Fatal("the snapshot has neither the idle nor the system process")
	}
}

func TestConnectionsReadsEndpoints(t *testing.T) {
	connections, err := Connections()
	if err != nil {
		t.Fatal(err)
	}
	if len(connections) == 0 {
		t.Fatal("no TCP/UDP endpoints")
	}
	for _, connection := range connections {
		if connection.Protocol != "tcp" && connection.Protocol != "udp" {
			t.Fatalf("unknown protocol %q", connection.Protocol)
		}
		if connection.LocalPort == 0 {
			t.Fatalf("%s endpoint %s has no port", connection.Protocol, connection.Local)
		}
	}
}

func TestProcessesAttachServiceNames(t *testing.T) {
	processes, err := Processes()
	if err != nil {
		t.Fatal(err)
	}
	hosts := 0
	for _, process := range processes {
		if process.Service != "" {
			hosts++
		}
	}
	if hosts == 0 {
		t.Fatal("no process in the snapshot carries a service name")
	}
}

func TestServiceNamesByPIDReadsHostedServices(t *testing.T) {
	services, err := serviceNamesByPID()
	if err != nil {
		t.Skipf("service enumeration is unavailable: %v", err)
	}
	if len(services) == 0 {
		t.Fatal("no service has a live host process")
	}
	for pid, name := range services {
		if pid == 0 || name == "" {
			t.Fatalf("service map entry %d has no name", pid)
		}
		break
	}
}

func TestGPUUtilizationReadsEngineCounter(t *testing.T) {
	deadline := time.Now().Add(10 * time.Second)
	var value float64
	available := false
	for time.Now().Before(deadline) {
		var err error
		value, available, err = GPUUtilization()
		if err != nil {
			t.Skipf("GPU engine counter is unavailable: %v", err)
		}
		if available {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !available {
		t.Skip("this machine has no GPU engine counter")
	}
	if value < 0 || value > 100 {
		t.Fatalf("GPU utilization = %v, want 0..100", value)
	}
	// The sampler runs on its own clock; a later read must stay in range.
	time.Sleep(4500 * time.Millisecond)
	value, available, err := GPUUtilization()
	if err != nil || !available {
		t.Fatalf("later GPU sample failed: available=%v err=%v", available, err)
	}
	if value < 0 || value > 100 {
		t.Fatalf("later GPU utilization = %v, want 0..100", value)
	}
	usage := GPUProcessUsage()
	if len(usage) == 0 {
		t.Skip("the GPU counter did not name any process")
	}
	for pid, percent := range usage {
		if pid == 0 || percent < 0 || percent > 100 {
			t.Fatalf("GPU process usage[%d] = %v, want PID>0 and 0..100", pid, percent)
		}
	}
}

func TestGPUInstancePIDParsesPDHNames(t *testing.T) {
	cases := map[string]uint32{
		`pid_1234_luid_0x00000000_0x0000ABCD_phys_0_eng_0_engtype_3D`: 1234,
		`pid_42`:                       42,
		`luid_0x0_phys_1_engtype_Copy`: 0,
		`pid__engtype_3D`:              0,
	}
	for name, want := range cases {
		if got := gpuInstancePID(name); got != want {
			t.Errorf("gpuInstancePID(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestNetworkCountersReadsInterfaces(t *testing.T) {
	stats, err := NetworkCounters()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Active == 0 {
		t.Fatal("no active non-loopback interface")
	}
	if stats.Received == 0 {
		t.Error("active interfaces reported no received bytes")
	}
}

func TestFindLockersChecksFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "held.txt")
	if err := os.WriteFile(path, []byte("held"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := FindLockers([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	if report.FilesChecked != 1 {
		t.Fatalf("FilesChecked = %d, want 1", report.FilesChecked)
	}
}

func TestKillTreeRefusesWindowsProcesses(t *testing.T) {
	for _, pid := range []uint32{0, 4, uint32(os.Getpid())} {
		if killed, err := KillTree(pid); err == nil || killed != 0 {
			t.Fatalf("KillTree(%d) = %d, %v; want refusal", pid, killed, err)
		}
		if killed, err := KillProcess(pid); err == nil || killed != 0 {
			t.Fatalf("KillProcess(%d) = %d, %v; want refusal", pid, killed, err)
		}
	}
}

func TestProcessActionsOnAChildProcess(t *testing.T) {
	cmd := exec.Command("cmd", "/c", "ping", "-n", "20", "127.0.0.1")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := uint32(cmd.Process.Pid)
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	time.Sleep(100 * time.Millisecond)

	if err := SetProcessPriority(pid, 0x00004000); err != nil {
		t.Errorf("SetProcessPriority: %v", err)
	}
	if err := SetProcessIOPriority(pid, 1); err != nil {
		t.Errorf("SetProcessIOPriority: %v", err)
	}
	if err := SetProcessMemoryPriority(pid, 2); err != nil {
		t.Errorf("SetProcessMemoryPriority: %v", err)
	}
	if err := SetProcessEfficiency(pid, true); err != nil {
		t.Errorf("SetProcessEfficiency: %v", err)
	}
	processes, err := Processes()
	if err != nil {
		t.Fatal(err)
	}
	var child *Process
	for index := range processes {
		if processes[index].PID == pid {
			child = &processes[index]
			break
		}
	}
	if child == nil {
		t.Fatalf("child PID %d disappeared", pid)
	}
	if child.PriorityClass != 0x00004000 || !child.IOPriorityKnown || child.IOPriority != 1 || child.MemoryPriority != 2 || !child.Efficiency {
		t.Errorf("read back priority=%#x io=%d/%v memory=%d efficiency=%v",
			child.PriorityClass, child.IOPriority, child.IOPriorityKnown, child.MemoryPriority, child.Efficiency)
	}
	if child.ExecutablePath == "" {
		t.Error("child executable path is empty")
	}
	if child.CommandLine == "" {
		t.Error("child command line is empty")
	}
	if err := SuspendProcess(pid); err != nil {
		t.Errorf("SuspendProcess: %v", err)
	}
	if err := ResumeProcess(pid); err != nil {
		t.Errorf("ResumeProcess: %v", err)
	}
	if path, err := CreateMemoryDump(pid); err != nil {
		t.Errorf("CreateMemoryDump: %v", err)
	} else {
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			t.Errorf("dump %s: %v", path, err)
		}
		_ = os.Remove(path)
	}
	if killed, err := KillProcess(pid); err != nil || killed != 1 {
		t.Fatalf("KillProcess(%d) = %d, %v", pid, killed, err)
	}
}

func TestServicesReadsTheServiceDatabase(t *testing.T) {
	services, err := Services()
	if err != nil {
		t.Fatal(err)
	}
	if len(services) < 20 {
		t.Fatalf("only %d services", len(services))
	}
	running := 0
	for _, service := range services {
		if service.Name == "" || service.DisplayName == "" {
			t.Fatalf("service has no name: %+v", service)
		}
		if service.StartType == "Unknown" {
			t.Fatalf("service %s has an unknown start type", service.Name)
		}
		if strings.HasPrefix(service.DisplayName, "@") {
			t.Fatalf("service %s kept its resource reference %q", service.Name, service.DisplayName)
		}
		if service.StateCode == 4 {
			running++
		}
	}
	if running == 0 {
		t.Fatal("no running service")
	}
}

func TestStartupReadsRunKeysOrFolders(t *testing.T) {
	items, err := StartupItems()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Skip("this machine has no startup entries")
	}
	for _, item := range items {
		if item.Name == "" || item.Command == "" {
			t.Fatalf("incomplete startup item: %+v", item)
		}
		if item.Kind != "registry" && item.Kind != "folder" {
			t.Fatalf("unknown startup kind %q", item.Kind)
		}
	}
}

func TestMachineSampleReadsCPUAndMemory(t *testing.T) {
	first, err := MachineSample()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	second, err := MachineSample()
	if err != nil {
		t.Fatal(err)
	}
	if second.MemoryTotal == 0 || second.MemoryUsed == 0 {
		t.Fatalf("memory sample = %+v", second)
	}
	if second.CPUPercent < 0 || second.CPUPercent > 100 {
		t.Fatalf("CPU = %f", second.CPUPercent)
	}
	if first.DiskRead == 0 && second.DiskRead == 0 {
		t.Fatal("disk counters are empty")
	}
}

func TestStartupApprovalBytes(t *testing.T) {
	enabled := startupApprovalBytes(true, time.Now())
	if len(enabled) != 12 || enabled[0] != 2 {
		t.Fatalf("enabled approval = %v", enabled)
	}
	disabled := startupApprovalBytes(false, time.Unix(100, 0))
	if len(disabled) != 12 || disabled[0] != 3 {
		t.Fatalf("disabled approval = %v", disabled)
	}
	if got := binary.LittleEndian.Uint64(disabled[4:]); got == 0 {
		t.Fatal("disabled approval has no timestamp")
	}
}

func TestStartupToggleRoundTrip(t *testing.T) {
	name := fmt.Sprintf("MottyStartupTest-%d", time.Now().UnixNano())
	runPath := `Software\Microsoft\Windows\CurrentVersion\Run`
	key, err := registry.OpenKey(registry.CURRENT_USER, runPath, registry.SET_VALUE)
	if err != nil {
		t.Skipf("cannot write HKCU Run for the test: %v", err)
	}
	if err := key.SetStringValue(name, `"C:\Windows\System32\notepad.exe"`); err != nil {
		key.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		key.DeleteValue(name)
		key.Close()
		for _, path := range []string{
			`Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`,
			`Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run32`,
		} {
			if approval, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE); err == nil {
				approval.DeleteValue(name)
				approval.Close()
			}
		}
	})
	find := func() *StartupItem {
		items, err := StartupItems()
		if err != nil {
			t.Fatal(err)
		}
		for i := range items {
			if items[i].Name == name && items[i].Source == "HKCU Run" {
				return &items[i]
			}
		}
		return nil
	}
	item := find()
	if item == nil {
		t.Fatalf("the temporary Run value was not enumerated")
	}
	if !item.Enabled {
		t.Fatalf("a fresh Run value started disabled: %+v", item)
	}
	if err := SetStartupEnabled(*item, false); err != nil {
		t.Fatal(err)
	}
	if item = find(); item == nil || item.Enabled {
		t.Fatalf("disable did not take effect: %+v", item)
	}
	if err := SetStartupEnabled(*item, true); err != nil {
		t.Fatal(err)
	}
	if item = find(); item == nil || !item.Enabled {
		t.Fatalf("enable did not take effect: %+v", item)
	}
}

func TestMemoryInfoReadsPhysicalModules(t *testing.T) {
	info, err := MemoryInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.Visible == 0 || info.Installed < info.Visible || info.Used > info.Visible {
		t.Fatalf("memory counters are inconsistent: %+v", info)
	}
	if len(info.Modules) == 0 || info.Type == "" || info.Speed == 0 {
		t.Fatalf("SMBIOS memory devices are missing: %+v", info)
	}
	if info.HardwareReserved != info.Installed-info.Visible {
		t.Fatalf("hardware reservation = %d, want %d", info.HardwareReserved, info.Installed-info.Visible)
	}
	t.Logf("installed=%d visible=%d used=%d type=%s speed=%d modules=%d gpu=%s reserved=%d",
		info.Installed, info.Visible, info.Used, info.Type, info.Speed, len(info.Modules), info.GPUName, info.GPUReserved)
}

func TestScConsoleTextDecodesGBKAccessDenied(t *testing.T) {
	const text = "拒绝访问。"
	encoded, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeScConsoleText(encoded)
	if decoded != text {
		t.Fatalf("decoded = %q, want %q", decoded, text)
	}
	if !scAccessDenied(nil, decoded) {
		t.Fatalf("access-denied text was not recognized: %q", decoded)
	}
	if scAccessDenied(nil, "服务不存在。") {
		t.Fatal("unrelated sc error was treated as access denied")
	}
}

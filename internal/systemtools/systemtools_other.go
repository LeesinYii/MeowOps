//go:build !windows

package systemtools

// Supported reports whether this build can answer the page's queries. The
// System tools page is Windows-only, so every other target leaves it out.
func Supported() bool { return false }

func isElevated() bool { return false }

func Processes() ([]Process, error) { return nil, ErrUnsupported }

func ProcessNames() (map[uint32]string, error) { return nil, ErrUnsupported }

func ApplicationWindows() (map[uint32]string, error) { return nil, ErrUnsupported }

func NetworkCounters() (NetworkStats, error) { return NetworkStats{}, ErrUnsupported }

func GPUUtilization() (float64, bool, error) { return 0, false, ErrUnsupported }

func GPUProcessUsage() map[uint32]float64 { return nil }

func Connections() ([]Connection, error) { return nil, ErrUnsupported }

func FindLockers([]string) (LockReport, error) { return LockReport{}, ErrUnsupported }

func KillTree(uint32) (int, error) { return 0, ErrUnsupported }

func KillProcess(uint32) (int, error) { return 0, ErrUnsupported }

func SetProcessPriority(uint32, uint32) error { return ErrUnsupported }

func SetProcessIOPriority(uint32, uint32) error { return ErrUnsupported }

func SetProcessMemoryPriority(uint32, uint32) error { return ErrUnsupported }

func CreateMemoryDump(uint32) (string, error) { return "", ErrUnsupported }

func RestartExplorer(uint32) error { return ErrUnsupported }

func SetProcessEfficiency(uint32, bool) error { return ErrUnsupported }

func SuspendProcess(uint32) error { return ErrUnsupported }

func ResumeProcess(uint32) error { return ErrUnsupported }

func Services() ([]Service, error) { return nil, ErrUnsupported }

func StartupItems() ([]StartupItem, error) { return nil, ErrUnsupported }

func StartService(string) error { return ErrUnsupported }

func StopService(string) error { return ErrUnsupported }

func RestartService(string) error { return ErrUnsupported }

func SetServiceStart(string, string) error { return ErrUnsupported }

func OpenStartupItem(StartupItem) error { return ErrUnsupported }

func OpenStartupFolder() error { return ErrUnsupported }

func SetStartupEnabled(StartupItem, bool) error { return ErrUnsupported }

func MachineSample() (MachineState, error) { return MachineState{}, ErrUnsupported }

func MemoryInfo() (MemoryDetails, error) { return MemoryDetails{}, ErrUnsupported }

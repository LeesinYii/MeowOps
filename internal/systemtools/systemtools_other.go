//go:build !windows

package systemtools

// Supported reports whether this build can answer the page's queries. The
// System tools page is Windows-only, so every other target leaves it out.
func Supported() bool { return false }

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

// Package systemtools reads the local Windows machine for the System tools page:
// its process tree, the files a process holds open, and its TCP/UDP endpoints.
//
// It is deliberately a set of one-shot queries. Nothing here starts a goroutine,
// polls in the background, or keeps a cache: the workbench asks only while the
// page is on show, and the page is left out of builds that are not for Windows.
package systemtools

import "errors"

// ErrUnsupported is what the non-Windows build returns for every query, so a
// caller that forgets its availability check gets nothing rather than a panic.
var ErrUnsupported = errors.New("system tools are Windows-only")

// Process is one row of the process tree.
type Process struct {
	PID       uint32
	ParentPID uint32
	Name      string
	Threads   uint32
	// WorkingSet is the process's current working set, in bytes.
	WorkingSet uint64
	// PrivateBytes is the private commit charge, in bytes.
	PrivateBytes uint64
	// CPUTime is kernel plus user time in 100-nanosecond ticks. Callers subtract
	// two samples to show a rate.
	CPUTime uint64
	// DiskRead and DiskWrite are cumulative bytes transferred for the process,
	// from GetProcessIoCounters. Callers subtract two samples to show a rate.
	DiskRead  uint64
	DiskWrite uint64
	// CreateTime is the process creation time in 100-nanosecond ticks since
	// 1601, which tells a reused PID from the process seen before.
	CreateTime uint64
	// ExecutablePath is the image path when Windows lets this process open its
	// query handle; protected processes leave it empty.
	ExecutablePath string
	// CommandLine is the command line Windows recorded for the process, empty
	// when the process is protected or the query is refused.
	CommandLine string
	// Service is the service name, or names joined by commas, when the process
	// hosts one or more Windows services. Empty for ordinary programs.
	Service string
	// PriorityClass is the Win32 priority class, zero when it could not be read.
	PriorityClass uint32
	// Efficiency is the process's power-throttling execution-speed state.
	Efficiency bool
	// IOPriority is the I/O priority hint (0 very low, 1 low, 2 normal, 3 high,
	// 4 critical). IOPriorityKnown is false when Windows refused the query.
	IOPriority      uint32
	IOPriorityKnown bool
	// MemoryPriority is the page-reclaim priority (1 very low through 5 normal),
	// zero when Windows refused the query.
	MemoryPriority uint32
	// SessionID is the Windows session the process runs in. System and service
	// processes live in session 0; user applications have their own session.
	SessionID      uint32
	SessionIDKnown bool
	// Handles is the number of kernel handles the process holds, zero when
	// Windows refused the query.
	Handles uint32
}

// NetworkStats is the machine's cumulative interface traffic. Callers subtract
// two samples to show a rate; Active counts the interfaces that are up and are
// not loopback or tunnel endpoints.
type NetworkStats struct {
	Received uint64
	Sent     uint64
	Active   int
}

// Connection is one TCP or UDP endpoint, with the process that owns it.
type Connection struct {
	Protocol   string // "tcp" or "udp"
	IPv6       bool
	Local      string
	LocalPort  uint16
	Remote     string
	RemotePort uint16
	State      string // TCP only; empty for UDP
	PID        uint32
}

// Locker is one process the Restart Manager says holds a file open.
type Locker struct {
	PID        uint32
	AppName    string
	Service    string
	Kind       string // "window", "service", "explorer", "console", "critical", "other"
	CreateTime int64  // unix milliseconds
}

// LockReport is what one lookup found.
type LockReport struct {
	Lockers      []Locker
	FilesChecked int
	// Unchecked counts files the Restart Manager refused to inspect, which
	// usually means a protected process holds them.
	Unchecked int
	// Truncated says the folder held more files than the lookup checked.
	Truncated bool
	// HandleScan says the privileged handle scan backed the Restart Manager up.
	// The Go port does not implement that scan yet, so it is always false.
	HandleScan bool
}

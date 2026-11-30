//go:build windows

package systemtools

import (
	"fmt"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	tcpTableOwnerPIDAll     = 5
	udpTableOwnerPID        = 1
	afInet                  = 2
	afInet6                 = 23
	errorInsufficientBuffer = 122
)

var (
	iphlpapi                = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTCPTable = iphlpapi.NewProc("GetExtendedTcpTable")
	procGetExtendedUDPTable = iphlpapi.NewProc("GetExtendedUdpTable")
)

type tcpRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPID  uint32
}

type tcp6RowOwnerPID struct {
	LocalAddr     [16]byte
	LocalScopeID  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeID uint32
	RemotePort    uint32
	State         uint32
	OwningPID     uint32
}

type udpRowOwnerPID struct {
	LocalAddr uint32
	LocalPort uint32
	OwningPID uint32
}

type udp6RowOwnerPID struct {
	LocalAddr    [16]byte
	LocalScopeID uint32
	LocalPort    uint32
	OwningPID    uint32
}

// Connections reads the IPv4 and IPv6 TCP and UDP tables, as netstat -ano does.
// It is one pass over four tables and opens no processes.
func Connections() ([]Connection, error) {
	out := make([]Connection, 0, 256)
	var firstErr error
	collect := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	collect(tcp4(&out))
	collect(tcp6(&out))
	collect(udp4(&out))
	collect(udp6(&out))
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func tcp4(out *[]Connection) error {
	buf, err := ipTable(procGetExtendedTCPTable, afInet, tcpTableOwnerPIDAll)
	if err != nil {
		return err
	}
	count := tableCount(buf)
	size := int(unsafe.Sizeof(tcpRowOwnerPID{}))
	rows := unsafe.Slice((*tcpRowOwnerPID)(unsafe.Pointer(&buf[4])), min(count, (len(buf)-4)/size))
	for _, row := range rows {
		listening := row.State == 2
		conn := Connection{
			Protocol:  "tcp",
			Local:     ipv4String(row.LocalAddr),
			LocalPort: portNumber(row.LocalPort),
			State:     tcpState(row.State),
			PID:       row.OwningPID,
		}
		if !listening {
			conn.Remote = ipv4String(row.RemoteAddr)
			conn.RemotePort = portNumber(row.RemotePort)
		}
		*out = append(*out, conn)
	}
	return nil
}

func tcp6(out *[]Connection) error {
	buf, err := ipTable(procGetExtendedTCPTable, afInet6, tcpTableOwnerPIDAll)
	if err != nil {
		return err
	}
	count := tableCount(buf)
	size := int(unsafe.Sizeof(tcp6RowOwnerPID{}))
	rows := unsafe.Slice((*tcp6RowOwnerPID)(unsafe.Pointer(&buf[4])), min(count, (len(buf)-4)/size))
	for _, row := range rows {
		listening := row.State == 2
		conn := Connection{
			Protocol:  "tcp",
			IPv6:      true,
			Local:     net.IP(row.LocalAddr[:]).String(),
			LocalPort: portNumber(row.LocalPort),
			State:     tcpState(row.State),
			PID:       row.OwningPID,
		}
		if !listening {
			conn.Remote = net.IP(row.RemoteAddr[:]).String()
			conn.RemotePort = portNumber(row.RemotePort)
		}
		*out = append(*out, conn)
	}
	return nil
}

func udp4(out *[]Connection) error {
	buf, err := ipTable(procGetExtendedUDPTable, afInet, udpTableOwnerPID)
	if err != nil {
		return err
	}
	count := tableCount(buf)
	size := int(unsafe.Sizeof(udpRowOwnerPID{}))
	rows := unsafe.Slice((*udpRowOwnerPID)(unsafe.Pointer(&buf[4])), min(count, (len(buf)-4)/size))
	for _, row := range rows {
		*out = append(*out, Connection{
			Protocol:  "udp",
			Local:     ipv4String(row.LocalAddr),
			LocalPort: portNumber(row.LocalPort),
			PID:       row.OwningPID,
		})
	}
	return nil
}

func udp6(out *[]Connection) error {
	buf, err := ipTable(procGetExtendedUDPTable, afInet6, udpTableOwnerPID)
	if err != nil {
		return err
	}
	count := tableCount(buf)
	size := int(unsafe.Sizeof(udp6RowOwnerPID{}))
	rows := unsafe.Slice((*udp6RowOwnerPID)(unsafe.Pointer(&buf[4])), min(count, (len(buf)-4)/size))
	for _, row := range rows {
		*out = append(*out, Connection{
			Protocol:  "udp",
			IPv6:      true,
			Local:     net.IP(row.LocalAddr[:]).String(),
			LocalPort: portNumber(row.LocalPort),
			PID:       row.OwningPID,
		})
	}
	return nil
}

// ipTable allocates and fills one MIB table. GetExtendedTcpTable and
// GetExtendedUdpTable share the same call shape.
func ipTable(proc *windows.LazyProc, af, class uint32) ([]byte, error) {
	var size uint32
	ret, _, _ := proc.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(af), uintptr(class), 0)
	if ret != 0 && ret != errorInsufficientBuffer {
		return nil, fmt.Errorf("systemtools: table query failed: %w", windows.Errno(ret))
	}
	for try := 0; try < 3; try++ {
		buf := make([]byte, int(size)+4096)
		ret, _, _ = proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(af), uintptr(class), 0)
		switch ret {
		case 0:
			return buf, nil
		case errorInsufficientBuffer:
			continue
		default:
			return nil, fmt.Errorf("systemtools: table read failed: %w", windows.Errno(ret))
		}
	}
	return nil, fmt.Errorf("systemtools: table kept growing")
}

func tableCount(buf []byte) int {
	if len(buf) < 4 {
		return 0
	}
	return int(*(*uint32)(unsafe.Pointer(&buf[0])))
}

func portNumber(raw uint32) uint16 {
	port := uint16(raw & 0xffff)
	return port<<8 | port>>8
}

func ipv4String(raw uint32) string {
	return net.IPv4(byte(raw), byte(raw>>8), byte(raw>>16), byte(raw>>24)).String()
}

func tcpState(state uint32) string {
	switch state {
	case 1:
		return "closed"
	case 2:
		return "listen"
	case 3:
		return "synSent"
	case 4:
		return "synReceived"
	case 5:
		return "established"
	case 6:
		return "finWait1"
	case 7:
		return "finWait2"
	case 8:
		return "closeWait"
	case 9:
		return "closing"
	case 10:
		return "lastAck"
	case 11:
		return "timeWait"
	}
	return "closed"
}

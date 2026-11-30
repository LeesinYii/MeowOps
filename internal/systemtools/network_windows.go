//go:build windows

package systemtools

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// NetworkCounters sums the machine's up, non-loopback interfaces. The values
// are cumulative since boot, so the page subtracts two samples to show a rate.
func NetworkCounters() (NetworkStats, error) {
	var table *windows.MibIfTable2
	if err := windows.GetIfTable2Ex(windows.MibIfTableNormal, &table); err != nil {
		return NetworkStats{}, err
	}
	if table == nil {
		return NetworkStats{}, fmt.Errorf("systemtools: GetIfTable2Ex returned no table")
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	rows := unsafe.Slice(&table.Table[0], int(table.NumEntries))
	out := NetworkStats{}
	for _, row := range rows {
		if row.OperStatus != windows.IfOperStatusUp || row.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK ||
			row.TunnelType != 0 {
			continue
		}
		out.Active++
		out.Received += row.InOctets
		out.Sent += row.OutOctets
	}
	return out, nil
}

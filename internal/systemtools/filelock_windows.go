//go:build windows

package systemtools

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	rmSessionKeySize = 32
	rmMaxAppName     = 255
	rmMaxServiceName = 63
	maxLockFiles     = 20000
	rmRegisterBatch  = 500
	errorMoreData    = 234
)

var (
	rstrtmgr                = windows.NewLazySystemDLL("rstrtmgr.dll")
	procRmStartSession      = rstrtmgr.NewProc("RmStartSession")
	procRmRegisterResources = rstrtmgr.NewProc("RmRegisterResources")
	procRmGetList           = rstrtmgr.NewProc("RmGetList")
	procRmEndSession        = rstrtmgr.NewProc("RmEndSession")
)

type rmUniqueProcess struct {
	ProcessID        uint32
	ProcessStartTime windows.Filetime
}

type rmProcessInfo struct {
	Process         rmUniqueProcess
	AppName         [rmMaxAppName + 1]uint16
	ServiceName     [rmMaxServiceName + 1]uint16
	ApplicationType uint32
	AppStatus       uint32
	TSSessionID     uint32
	Restartable     int32
}

// FindLockers answers "who is using these files?" through the Restart Manager,
// which works without elevation for files the caller may inspect. A folder is
// walked file by file up to maxLockFiles; a query the manager rejects is split in
// half, each half in a session of its own, so one protected file does not hide
// the answer for all the others.
func FindLockers(paths []string) (LockReport, error) {
	var files []string
	truncated := false
	for _, path := range paths {
		path = filepath.Clean(path)
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				return LockReport{}, fmt.Errorf("systemtools: %s does not exist", path)
			}
			return LockReport{}, err
		}
		if !info.IsDir() {
			files = append(files, path)
		} else {
			var walkTruncated bool
			files, walkTruncated = walkFiles(path, files)
			truncated = truncated || walkTruncated
		}
		if len(files) >= maxLockFiles {
			files = files[:maxLockFiles]
			truncated = true
			break
		}
	}
	if len(files) == 0 {
		return LockReport{Truncated: truncated}, nil
	}
	wide := make([][]uint16, len(files))
	for i, path := range files {
		value, err := windows.UTF16FromString(path)
		if err != nil {
			return LockReport{}, err
		}
		wide[i] = value
	}
	infos := make([]rmProcessInfo, 0, 64)
	unchecked := 0
	querySplit(wide, &infos, &unchecked)
	lockers := make([]Locker, 0, len(infos))
	for _, info := range infos {
		lockers = append(lockers, Locker{
			PID:        info.Process.ProcessID,
			AppName:    windows.UTF16ToString(info.AppName[:]),
			Service:    windows.UTF16ToString(info.ServiceName[:]),
			Kind:       lockerKind(info.ApplicationType),
			CreateTime: filetimeUnixMillis(info.Process.ProcessStartTime),
		})
	}
	sort.Slice(lockers, func(i, j int) bool {
		if lockers[i].PID != lockers[j].PID {
			return lockers[i].PID < lockers[j].PID
		}
		return lockers[i].CreateTime < lockers[j].CreateTime
	})
	deduped := lockers[:0]
	for _, locker := range lockers {
		if len(deduped) > 0 {
			last := deduped[len(deduped)-1]
			if last.PID == locker.PID && last.CreateTime == locker.CreateTime {
				continue
			}
		}
		deduped = append(deduped, locker)
	}
	return LockReport{
		Lockers:      deduped,
		FilesChecked: len(files) - unchecked,
		Unchecked:    unchecked,
		Truncated:    truncated,
	}, nil
}

func walkFiles(root string, files []string) ([]string, bool) {
	truncated := false
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		files = append(files, path)
		if len(files) >= maxLockFiles {
			truncated = true
			return fs.SkipAll
		}
		return nil
	})
	return files, truncated
}

func querySplit(files [][]uint16, out *[]rmProcessInfo, unchecked *int) {
	if len(files) == 0 {
		return
	}
	infos, err := query(files)
	if err == nil {
		*out = append(*out, infos...)
		return
	}
	if len(files) == 1 {
		*unchecked = *unchecked + 1
		return
	}
	half := len(files) / 2
	querySplit(files[:half], out, unchecked)
	querySplit(files[half:], out, unchecked)
}

// query opens one Restart Manager session over files, asks it who holds them,
// and ends it. Every split starts a new session: the manager fails a whole
// session when one registered file is held by a process it may not inspect.
func query(files [][]uint16) ([]rmProcessInfo, error) {
	var session uint32
	key := make([]uint16, rmSessionKeySize+1)
	if ret, _, _ := procRmStartSession.Call(uintptr(unsafe.Pointer(&session)), 0, uintptr(unsafe.Pointer(&key[0]))); ret != 0 {
		return nil, windows.Errno(ret)
	}
	defer procRmEndSession.Call(uintptr(session))

	for start := 0; start < len(files); start += rmRegisterBatch {
		end := min(start+rmRegisterBatch, len(files))
		chunk := files[start:end]
		pointers := make([]*uint16, len(chunk))
		for i := range chunk {
			pointers[i] = &chunk[i][0]
		}
		ret, _, _ := procRmRegisterResources.Call(
			uintptr(session), uintptr(len(pointers)), uintptr(unsafe.Pointer(&pointers[0])),
			0, 0, 0, 0,
		)
		if ret != 0 {
			return nil, windows.Errno(ret)
		}
	}
	return queryList(session)
}

func queryList(session uint32) ([]rmProcessInfo, error) {
	var needed, count, reasons uint32
	count = 64
	for try := 0; try < 5; try++ {
		info := make([]rmProcessInfo, count)
		ret, _, _ := procRmGetList.Call(
			uintptr(session), uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&count)),
			uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(&reasons)),
		)
		switch ret {
		case 0:
			if count < uint32(len(info)) {
				info = info[:count]
			}
			return info, nil
		case errorMoreData:
			count = needed + 8
		default:
			return nil, windows.Errno(ret)
		}
	}
	return nil, fmt.Errorf("systemtools: Restart Manager list kept growing")
}

func lockerKind(applicationType uint32) string {
	switch applicationType {
	case 1, 2:
		return "window"
	case 3:
		return "service"
	case 4:
		return "explorer"
	case 5:
		return "console"
	case 1000:
		return "critical"
	}
	return "other"
}

func filetimeUnixMillis(ft windows.Filetime) int64 {
	ticks := uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
	if ticks == 0 {
		return 0
	}
	return int64(ticks/10000) - 11644473600000
}

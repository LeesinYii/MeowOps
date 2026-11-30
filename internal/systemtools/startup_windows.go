//go:build windows

package systemtools

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type startupScope struct {
	Kind     string
	Source   string
	Key      registry.Key
	Path     string
	Approved string
}

var startupScopes = []startupScope{
	{Kind: "registry", Source: "HKCU Run", Key: registry.CURRENT_USER, Path: `Software\Microsoft\Windows\CurrentVersion\Run`, Approved: `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`},
	{Kind: "registry", Source: "HKLM Run", Key: registry.LOCAL_MACHINE, Path: `Software\Microsoft\Windows\CurrentVersion\Run`, Approved: `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`},
	{Kind: "registry", Source: "HKLM Run (32-bit)", Key: registry.LOCAL_MACHINE, Path: `Software\Wow6432Node\Microsoft\Windows\CurrentVersion\Run`, Approved: `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run32`},
	{Kind: "registry", Source: "HKCU Run (32-bit)", Key: registry.CURRENT_USER, Path: `Software\Wow6432Node\Microsoft\Windows\CurrentVersion\Run`, Approved: `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run32`},
}

// StartupItems lists the programs Windows launches when the user signs in.
// Run keys and the two Startup folders are both included, with the
// StartupApproved flag folded in so a disabled entry still shows as disabled.
func StartupItems() ([]StartupItem, error) {
	var out []StartupItem
	for _, scope := range startupScopes {
		items := registryStartupItems(scope)
		out = append(out, items...)
	}
	out = append(out, folderStartupItems()...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Enabled != out[j].Enabled {
			return out[i].Enabled
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func registryStartupItems(scope startupScope) []StartupItem {
	key, err := registry.OpenKey(scope.Key, scope.Path, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return nil
	}
	approved := readStartupApproved(scope)
	var out []StartupItem
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		value, _, err := key.GetStringValue(name)
		if err != nil || strings.TrimSpace(value) == "" {
			continue
		}
		enabled := true
		if state, ok := approved[strings.ToLower(name)]; ok {
			enabled = state
		}
		out = append(out, StartupItem{
			Name: name, Command: value, Kind: scope.Kind, Source: scope.Source, Enabled: enabled,
		})
	}
	return out
}

func readStartupApproved(scope startupScope) map[string]bool {
	out := map[string]bool{}
	key, err := registry.OpenKey(scope.Key, scope.Approved, registry.QUERY_VALUE)
	if err != nil {
		return out
	}
	defer key.Close()
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return out
	}
	for _, name := range names {
		value, _, err := key.GetBinaryValue(name)
		if err != nil || len(value) == 0 {
			continue
		}
		// The first byte is 2 for enabled and 3 for disabled; the remaining
		// bytes hold the disable timestamp.
		out[strings.ToLower(name)] = value[0] != 3
	}
	return out
}

func folderStartupItems() []StartupItem {
	var out []StartupItem
	seen := map[string]bool{}
	for _, root := range startupFolders() {
		entries, err := os.ReadDir(root.path)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			full := filepath.Join(root.path, entry.Name())
			if seen[strings.ToLower(full)] {
				continue
			}
			seen[strings.ToLower(full)] = true
			out = append(out, StartupItem{
				Name: name, Command: full, Kind: "folder", Source: root.source,
				Enabled: startupFolderEnabled(full), Path: full,
			})
		}
	}
	return out
}

type startupFolder struct {
	path   string
	source string
}

func startupFolders() []startupFolder {
	var out []startupFolder
	if appData := os.Getenv("APPDATA"); appData != "" {
		out = append(out, startupFolder{
			path:   filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"),
			source: "Startup folder",
		})
	}
	if programData := os.Getenv("ProgramData"); programData != "" {
		out = append(out, startupFolder{
			path:   filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs", "Startup"),
			source: "Common startup",
		})
	}
	return out
}

func startupFolderEnabled(path string) bool {
	// Windows records folder entries in StartupApproved\StartupFolder under the
	// file name. The binary may live in either the user's or the machine hive.
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		key, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder`, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, _, err := key.GetBinaryValue(filepath.Base(path))
		key.Close()
		if err == nil && len(value) > 0 {
			return value[0] != 3
		}
	}
	return true
}

// OpenStartupItem reveals an entry in Explorer. Registry entries often hold a
// command line; the executable in it is selected when it exists.
func OpenStartupItem(item StartupItem) error {
	path := item.Path
	if path == "" {
		path = executableFromCommand(item.Command)
	}
	if path == "" {
		return fmt.Errorf("systemtools: no file location for %s", item.Name)
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("systemtools: %s: %w", path, err)
	}
	command := exec.Command("explorer.exe", "/select,", path)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := command.Start(); err != nil {
		return fmt.Errorf("systemtools: open location: %w", err)
	}
	return nil
}

func executableFromCommand(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	if command[0] == '"' {
		if end := strings.Index(command[1:], `"`); end >= 0 {
			return expandWindowsEnv(command[1 : end+1])
		}
	}
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	candidate := strings.Trim(fields[0], `"`)
	if strings.Contains(candidate, `\`) || strings.HasSuffix(strings.ToLower(candidate), ".exe") {
		return expandWindowsEnv(candidate)
	}
	return ""
}

// OpenStartupFolder opens the current user's Startup folder, which is the
// place a person usually wants when adding an entry by hand.
func OpenStartupFolder() error {
	folders := startupFolders()
	if len(folders) == 0 {
		return fmt.Errorf("systemtools: startup folder not found")
	}
	command := exec.Command("explorer.exe", folders[0].path)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := command.Start(); err != nil {
		return fmt.Errorf("systemtools: open startup folder: %w", err)
	}
	return nil
}

// SetStartupEnabled writes the StartupApproved flag Task Manager uses. The
// entry itself is left in place, so the change is reversible and the same
// program can be enabled again from this page.
func SetStartupEnabled(item StartupItem, enabled bool) error {
	root := registry.CURRENT_USER
	approved := ""
	name := item.Name
	if item.Kind == "folder" {
		name = filepath.Base(item.Path)
		approved = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder`
		if item.Source == "Common startup" {
			root = registry.LOCAL_MACHINE
		}
	} else {
		for _, scope := range startupScopes {
			if scope.Source == item.Source {
				root, approved = scope.Key, scope.Approved
				break
			}
		}
		if approved == "" {
			return fmt.Errorf("systemtools: unknown startup source %q", item.Source)
		}
	}
	key, _, err := registry.CreateKey(root, approved, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrStartupAccessDenied
		}
		return fmt.Errorf("systemtools: open startup approvals: %w", err)
	}
	defer key.Close()
	value := startupApprovalBytes(enabled, time.Now())
	if err := key.SetBinaryValue(name, value); err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrStartupAccessDenied
		}
		return fmt.Errorf("systemtools: write startup approvals: %w", err)
	}
	return nil
}

func startupApprovalBytes(enabled bool, now time.Time) []byte {
	value := []byte{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	if !enabled {
		value[0] = 3
		ticks := uint64(now.Unix()+11644473600) * 10000000
		binary.LittleEndian.PutUint64(value[4:], ticks)
	}
	return value
}

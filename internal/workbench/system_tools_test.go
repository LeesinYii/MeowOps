//go:build windows

package workbench

import (
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"motty/internal/i18n"
	"motty/internal/systemtools"
)

func TestSystemToolsPageNavigationAndTabs(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.Click(hitSystemTools)
	if state.activeSection != sectionSystemTools {
		t.Fatalf("active section = %d, want system tools", state.activeSection)
	}
	state.Click(hitSystemToolsTabFileLocks)
	if state.systemTools.tab != systemToolFileLocks {
		t.Fatalf("tab = %d, want file locks", state.systemTools.tab)
	}
	state.Click(hitSystemToolsTabConnections)
	if state.systemTools.tab != systemToolConnections {
		t.Fatalf("tab = %d, want connections", state.systemTools.tab)
	}
	state.Click(hitSystemToolsTabProcesses)
	if state.systemTools.tab != systemToolProcesses {
		t.Fatalf("tab = %d, want processes", state.systemTools.tab)
	}
}

func TestSystemToolsSecondStageTabsAndFilters(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.Click(hitSystemTools)
	state.Click(hitSystemToolsTabServices)
	if state.systemTools.tab != systemToolServices {
		t.Fatalf("tab = %d, want services", state.systemTools.tab)
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolServices, at: time.Now(),
		services: []systemtools.Service{
			{Name: "Spooler", DisplayName: "Print Spooler", StateCode: 4, Status: "Running", PID: 1200, StartCode: 2},
			{Name: "DiagTrack", DisplayName: "Diagnostics", StateCode: 1, Status: "Stopped", StartCode: 4},
		},
	})
	state.systemTools.serviceFilter = systemToolRunningServices
	if rows := state.buildSystemToolServiceRows(); len(rows) != 1 || rows[0].Name != "Spooler" {
		t.Fatalf("running filter rows = %+v", rows)
	}
	state.Click(hitSystemToolsServiceStopped)
	if rows := state.buildSystemToolServiceRows(); len(rows) != 1 || rows[0].Name != "DiagTrack" {
		t.Fatalf("stopped filter rows = %+v", rows)
	}
	state.Click(hitSystemToolsTabStartup)
	if state.systemTools.tab != systemToolStartup {
		t.Fatalf("tab = %d, want startup", state.systemTools.tab)
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolStartup, at: time.Now(),
		startup: []systemtools.StartupItem{
			{Name: "Motty", Command: `C:\motty.exe`, Kind: "registry", Source: "HKCU Run", Enabled: true},
			{Name: "Old", Command: `C:\old.exe`, Kind: "folder", Source: "Startup folder", Enabled: false},
		},
	})
	state.systemTools.startupFilter = systemToolFolderStartup
	state.systemTools.startupRows = buildSystemToolStartupRows(state.systemTools.startupItems, "", state.systemTools.startupFilter)
	if len(state.systemTools.startupRows) != 1 || state.systemTools.startupRows[0].item.Name != "Old" {
		t.Fatalf("folder startup rows = %+v", state.systemTools.startupRows)
	}
	state.Click(hitSystemToolsTabMemory)
	if state.systemTools.tab != systemToolMemory {
		t.Fatalf("tab = %d, want memory", state.systemTools.tab)
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolMemory, at: time.Now(),
		memory: systemtools.MemoryDetails{
			Installed: 32 << 30, Visible: 16 << 30, Used: 4 << 30, Available: 12 << 30,
			GPUReserved: 16 << 30, Type: "LPDDR5", Speed: 8000,
		},
	})
	if state.systemTools.memory.Type != "LPDDR5" || state.systemTools.memory.Visible != 16<<30 {
		t.Fatalf("memory snapshot = %+v", state.systemTools.memory)
	}
	state.Click(hitSystemToolsTabHistory)
	if state.systemTools.tab != systemToolHistory {
		t.Fatalf("tab = %d, want history", state.systemTools.tab)
	}
	state.Click(hitSystemToolsHistoryWeek)
	if state.systemTools.historyRange != systemToolHistoryWeek {
		t.Fatalf("history range = %d, want week", state.systemTools.historyRange)
	}
}

func TestSystemToolsProcessSelectionAndKillConfirmation(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	processes, err := systemtools.Processes()
	if err != nil {
		t.Fatal(err)
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{kind: systemToolProcesses, at: time.Now(), processes: processes})
	if len(state.systemTools.processRows) < 2 {
		t.Fatal("not enough process rows")
	}
	row := state.systemTools.processRows[1]
	state.Click(hitSystemToolsProcessRow.At(1))
	if state.systemTools.selectedPID != row.process.PID {
		t.Fatalf("selected PID = %d, want %d", state.systemTools.selectedPID, row.process.PID)
	}
	state.Click(hitSystemToolsKill)
	if state.systemTools.confirmKill != row.process.PID {
		t.Fatalf("confirmation = %d, want %d", state.systemTools.confirmKill, row.process.PID)
	}
	state.Click(hitSystemToolsKillCancel)
	if state.systemTools.confirmKill != 0 {
		t.Fatalf("confirmation survived cancel: %d", state.systemTools.confirmKill)
	}
}

func TestSystemToolsMenuRowVisibility(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	var group *sidebarGroup
	for index := range sidebarGroups {
		if sidebarGroups[index].id == hitSystemTools {
			group = &sidebarGroups[index]
			break
		}
	}
	if group == nil {
		t.Fatal("the System tools first-level menu is missing")
	}
	pages := state.navGroupVisiblePages(group)
	if len(pages) != 1 || pages[0] != navPageSystemTools {
		t.Fatalf("visible pages = %v, want the System tools page", pages)
	}
}

func TestSystemToolsProcessTreeExpandsAndFolds(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	processes := []systemtools.Process{
		{PID: 4, Name: "System", WorkingSet: 10 << 20},
		{PID: 100, ParentPID: 4, Name: "explorer.exe", WorkingSet: 100 << 20},
		{PID: 101, ParentPID: 100, Name: "child.exe", WorkingSet: 20 << 20},
		{PID: 200, ParentPID: 100, Name: "firefox.exe", WorkingSet: 200 << 20},
		{PID: 201, ParentPID: 200, Name: "helper.exe", WorkingSet: 30 << 20},
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: processes,
		applications: map[uint32]string{100: "Explorer", 200: "Firefox"},
	})
	groupIndex, explorerIndex := -1, -1
	for index, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessGroup && row.group == 0 {
			groupIndex = index
		}
		if row.kind == systemToolProcessLine && row.process.PID == 100 {
			explorerIndex = index
		}
	}
	if groupIndex < 0 || explorerIndex < 0 {
		t.Fatalf("app group or Explorer row missing: %+v", state.systemTools.processRows)
	}
	wantMemory := uint64(350 << 20)
	if got := state.systemTools.processRows[groupIndex].memory; got != wantMemory {
		t.Fatalf("app group memory = %d, want %d (each node must count once)", got, wantMemory)
	}
	state.Click(hitSystemToolsProcessRow.At(explorerIndex))
	if state.systemTools.selectedPID != 100 {
		t.Fatalf("selected PID = %d, want 100", state.systemTools.selectedPID)
	}
	childVisible := false
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.process.PID == 101 && row.depth == 1 {
			childVisible = true
		}
	}
	if !childVisible {
		t.Fatalf("child did not appear under the expanded app: %+v", state.systemTools.processRows)
	}
	state.Click(hitSystemToolsProcessRow.At(groupIndex))
	if state.systemTools.collapsedGroups[0] != true {
		t.Fatal("app group did not fold")
	}
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.depth == 0 && row.group == 0 {
			t.Fatalf("an app root survived the folded group: %+v", row)
		}
	}
}

func TestSystemToolsSidebarStartsOpen(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	if state.navGroupCollapsed(hitServerManagement) {
		t.Fatal("the server management menu starts folded")
	}
	state.toggleNavGroup(hitServerManagement)
	if !state.navGroupCollapsed(hitServerManagement) {
		t.Fatal("the server management menu did not fold")
	}
}

func TestSystemToolsHorizontalMenuStartsOpen(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setSidebarLayout(sidebarMenuLayoutHorizontal)
	if state.navGroupCollapsed(hitServerManagement) {
		t.Fatal("the horizontal menu starts folded")
	}
}

func TestSystemToolsRightClickPinsInsideItsGroup(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.Click(hitSystemTools)
	processes := []systemtools.Process{
		{PID: 4, Name: "System", WorkingSet: 10 << 20},
		{PID: 100, ParentPID: 4, Name: "explorer.exe", WorkingSet: 100 << 20},
		{PID: 200, ParentPID: 4, Name: "firefox.exe", WorkingSet: 200 << 20},
		{PID: 300, ParentPID: 4, Name: "service.exe", WorkingSet: 50 << 20},
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: processes,
		applications: map[uint32]string{100: "Explorer", 200: "Firefox"},
	})
	index := -1
	for rowIndex, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.process.PID == 200 {
			index = rowIndex
			break
		}
	}
	if index < 0 {
		t.Fatal("Firefox row missing")
	}
	if result, handled := state.systemToolsPointer(gfx.PointerEvent{
		Kind: gfx.PointerDown, Button: gfx.PointerButtonSecondary,
		Target: hitSystemToolsProcessRow.At(index), X: 400, Y: 300,
	}); !handled || !result.Handled {
		t.Fatal("right click did not open the process menu")
	}
	if !state.systemTools.processMenu || state.systemTools.processMenuPID != 200 ||
		state.systemTools.selectedPID != 200 {
		t.Fatalf("menu target = %d open=%v selected=%d",
			state.systemTools.processMenuPID, state.systemTools.processMenu, state.systemTools.selectedPID)
	}
	state.chooseSystemToolProcessMenu(hitSystemToolsMenuPin)
	if !state.systemTools.pinnedProcesses[200] {
		t.Fatal("Firefox was not pinned")
	}
	savedPins := state.savedSystemToolPins()
	if len(savedPins) != 1 || savedPins[0] != "firefox.exe" {
		t.Fatalf("saved pins = %v", savedPins)
	}
	if key := systemToolPinKey(systemtools.Process{Name: "firefox.exe", ExecutablePath: `C:\Program Files\Mozilla Firefox\firefox.exe`}); key != `c:\program files\mozilla firefox\firefox.exe` {
		t.Fatalf("path pin key = %q", key)
	}
	firstApp := uint32(0)
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.depth == 0 && row.group == 0 {
			firstApp = row.process.PID
			break
		}
	}
	if firstApp != 200 {
		t.Fatalf("first app root = %d, want pinned Firefox 200", firstApp)
	}
	backgroundGroup := -1
	for rowIndex, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessGroup && row.group == 1 {
			backgroundGroup = rowIndex
			break
		}
	}
	if backgroundGroup < 0 {
		t.Fatal("background group missing")
	}
	for rowIndex, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.process.PID == 100 && rowIndex > backgroundGroup {
			t.Fatal("pinning Firefox moved the app group below the background group")
		}
	}
	state.systemTools.processMenu = true
	state.chooseSystemToolProcessMenu(hitSystemToolsMenuPin)
	if state.systemTools.pinnedProcesses[200] {
		t.Fatal("second choice did not unpin Firefox")
	}

	state.systemTools.processMenu = true
	state.chooseSystemToolProcessMenu(hitSystemToolsMenuKillOne)
	if state.systemTools.confirmKill != 200 || state.systemTools.killTree {
		t.Fatalf("single kill confirmation=%d tree=%v", state.systemTools.confirmKill, state.systemTools.killTree)
	}
	state.systemTools.processMenu = true
	state.chooseSystemToolProcessMenu(hitSystemToolsMenuKill)
	if state.systemTools.confirmKill != 200 || !state.systemTools.killTree {
		t.Fatalf("tree kill confirmation=%d tree=%v", state.systemTools.confirmKill, state.systemTools.killTree)
	}

	if got := state.systemToolPriorityName(systemToolPriorityHigh); got != "高" {
		t.Fatalf("high priority name = %q", got)
	}
	copied := ""
	state.options.SetClipboardText = func(value string) error {
		copied = value
		return nil
	}
	state.copySystemToolText(`C:\Windows\System32\notepad.exe`)
	if copied != `C:\Windows\System32\notepad.exe` {
		t.Fatalf("copied %q", copied)
	}

	state.systemTools.processQuery.SetText("firefox")
	state.systemTools.processQueryShown = "firefox"
	state.rebuildSystemToolProcessRows()
	lines := 0
	for _, row := range state.systemTools.processRows {
		if row.kind != systemToolProcessLine {
			continue
		}
		lines++
		if row.process.PID != 200 {
			t.Fatalf("search showed PID %d, want Firefox only", row.process.PID)
		}
	}
	if lines != 1 || state.systemTools.processShown != 1 {
		t.Fatalf("search rows=%d shown=%d", lines, state.systemTools.processShown)
	}
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessGroup && row.group == 0 && row.memory != 200<<20 {
			t.Fatalf("filtered app group memory = %d, want Firefox's 200 MB", row.memory)
		}
	}
}

func TestSystemToolsProcessViewsAndSort(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.Click(hitSystemTools)
	processes := []systemtools.Process{
		{PID: 4, Name: "System", WorkingSet: 10 << 20, SessionID: 0, SessionIDKnown: true},
		{PID: 100, ParentPID: 4, Name: "explorer.exe", WorkingSet: 100 << 20, SessionID: 1, SessionIDKnown: true},
		{PID: 101, ParentPID: 100, Name: "child.exe", WorkingSet: 20 << 20, SessionID: 1, SessionIDKnown: true},
		{PID: 200, ParentPID: 100, Name: "firefox.exe", WorkingSet: 200 << 20, SessionID: 1, SessionIDKnown: true},
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: processes,
		applications: map[uint32]string{100: "Explorer", 200: "Firefox"},
	})
	if state.systemTools.processShown != 3 {
		t.Fatalf("application view shows %d, want the three roots", state.systemTools.processShown)
	}
	state.Click(hitSystemToolsViewList)
	if state.systemTools.processView != systemToolViewList {
		t.Fatal("list view did not apply")
	}
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessGroup {
			t.Fatal("list view still has a group header")
		}
		if row.depth != 0 {
			t.Fatalf("list row indented to %d", row.depth)
		}
	}
	if state.systemTools.processShown != 4 {
		t.Fatalf("list view shows %d, want all 4 processes", state.systemTools.processShown)
	}
	state.Click(hitSystemToolsSortMemory)
	first := state.systemTools.processRows[0]
	if first.kind != systemToolProcessLine || first.memory >= 100<<20 {
		t.Fatalf("ascending memory starts at %d, want System's 10 MB", first.memory)
	}
	state.Click(hitSystemToolsSortMemory)
	first = state.systemTools.processRows[0]
	if first.memory != 200<<20 {
		t.Fatalf("descending memory starts at %d, want Firefox's 200 MB", first.memory)
	}
	state.Click(hitSystemToolsViewTree)
	if state.systemTools.processView != systemToolViewTree {
		t.Fatal("tree view did not apply")
	}
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessGroup {
			t.Fatal("tree view still has an application group header")
		}
	}
	if len(state.systemTools.processRows) < 2 || state.systemTools.processRows[0].process.PID != 4 ||
		!state.systemTools.processRows[0].expanded {
		t.Fatalf("tree = %+v, want an expanded System root and its first level", state.systemTools.processRows)
	}
	if state.systemTools.processRows[1].process.PID != 100 || state.systemTools.processRows[1].depth != 1 {
		t.Fatalf("tree's first child = %+v, want Explorer at depth 1", state.systemTools.processRows[1])
	}
	if state.systemTools.processRows[0].children == 0 {
		t.Fatal("the expanded tree root has no child count, so it has no chevron")
	}
}

func TestSystemToolsHideSystemProcessesAndRefreshInterval(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.Click(hitSystemTools)
	processes := []systemtools.Process{
		{PID: 4, Name: "System", WorkingSet: 10 << 20, SessionID: 0, SessionIDKnown: true},
		{PID: 100, ParentPID: 4, Name: "explorer.exe", WorkingSet: 100 << 20, SessionID: 1, SessionIDKnown: true},
		{PID: 200, ParentPID: 4, Name: "firefox.exe", WorkingSet: 200 << 20, SessionID: 1, SessionIDKnown: true},
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: processes,
		applications: map[uint32]string{100: "Explorer", 200: "Firefox"},
	})
	state.Click(hitSystemToolsHideSystem)
	if !state.systemTools.hideSystem {
		t.Fatal("hide system did not turn on")
	}
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.process.PID == 4 {
			t.Fatal("session 0 System is still visible")
		}
	}
	if state.systemTools.processShown != 2 {
		t.Fatalf("hidden count = %d, want 2", state.systemTools.processShown)
	}
	if state.systemTools.metricMemory != 300<<20 {
		t.Fatalf("hidden metric memory = %d, want the two user processes", state.systemTools.metricMemory)
	}
	if state.systemTools.machineMemory != 310<<20 {
		t.Fatalf("machine memory = %d, want every process in the snapshot", state.systemTools.machineMemory)
	}
	state.Click(hitSystemToolsHideSystem)
	if state.systemTools.processShown != 3 {
		t.Fatalf("show system count = %d, want 3", state.systemTools.processShown)
	}
	if got := systemToolRefreshSeconds(state.systemToolRefreshInterval()); got != 2 {
		t.Fatalf("default interval = %d, want 2", got)
	}
	state.Click(hitSystemToolsRefreshInterval)
	if got := systemToolRefreshSeconds(state.systemToolRefreshInterval()); got != 5 {
		t.Fatalf("first interval = %d, want 5", got)
	}
	state.Click(hitSystemToolsRefreshInterval)
	state.Click(hitSystemToolsRefreshInterval)
	state.Click(hitSystemToolsRefreshInterval)
	if got := systemToolRefreshSeconds(state.systemToolRefreshInterval()); got != 2 {
		t.Fatalf("interval wrapped to %d, want 2", got)
	}
}

func TestSystemToolsProcessViewsAndFiltersPersist(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.systemTools.processView = systemToolViewList
	state.systemTools.hideSystem = true
	state.systemTools.refreshInterval = 10 * time.Second
	saved := state.snapshot()
	if saved.SystemToolsView != "list" || !saved.SystemToolsHideSystem || saved.SystemToolsRefreshSeconds != 10 {
		t.Fatalf("saved view = %q hide=%v seconds=%d", saved.SystemToolsView, saved.SystemToolsHideSystem, saved.SystemToolsRefreshSeconds)
	}
	restored := newTestState(t, options)
	restored.restoreLocal(saved)
	if restored.systemTools.processView != systemToolViewList || !restored.systemTools.hideSystem ||
		systemToolRefreshSeconds(restored.systemToolRefreshInterval()) != 10 {
		t.Fatalf("restored view = %d hide=%v seconds=%d", restored.systemTools.processView,
			restored.systemTools.hideSystem, systemToolRefreshSeconds(restored.systemToolRefreshInterval()))
	}
}

func TestSystemToolsSearchFindsCommandLine(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.Click(hitSystemTools)
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: []systemtools.Process{
			{PID: 4, Name: "System", WorkingSet: 10 << 20},
			{PID: 100, ParentPID: 4, Name: "explorer.exe", WorkingSet: 100 << 20, CommandLine: `C:\Windows\explorer.exe`},
			{PID: 200, ParentPID: 4, Name: "agent.exe", WorkingSet: 20 << 20, CommandLine: `C:\Tools\agent.exe --profile nightly`, Service: "MottyAgent"},
		},
	})
	state.systemTools.processQuery.SetText("nightly")
	state.systemTools.processQueryShown = "nightly"
	state.rebuildSystemToolProcessRows()
	if state.systemTools.processShown != 2 {
		t.Fatalf("command-line search shows %d rows, want the match and its System parent: %+v", state.systemTools.processShown, state.systemTools.processRows)
	}
	matched := false
	for _, row := range state.systemTools.processRows {
		if row.kind != systemToolProcessLine {
			continue
		}
		if row.process.PID == 200 {
			matched = true
		}
		if row.process.PID == 100 {
			t.Fatalf("command-line search kept explorer.exe")
		}
	}
	if !matched {
		t.Fatal("command-line search dropped the matching process")
	}
	state.systemTools.processQuery.SetText("MottyAgent")
	state.systemTools.processQueryShown = "MottyAgent"
	state.rebuildSystemToolProcessRows()
	serviceMatched := false
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.process.PID == 200 {
			serviceMatched = true
		}
	}
	if !serviceMatched {
		t.Fatal("service search dropped the process that hosts MottyAgent")
	}
}

func TestSystemToolsPinsRestoreByImagePath(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: []systemtools.Process{
			{PID: 4, Name: "System", WorkingSet: 10 << 20},
			{PID: 200, Name: "firefox.exe", WorkingSet: 200 << 20, ExecutablePath: `C:\Program Files\Mozilla Firefox\firefox.exe`},
		},
	})
	state.systemTools.processMenu = true
	state.systemTools.processMenuPID = 200
	state.systemTools.pinnedProcesses = nil
	state.systemTools.pinnedKeys = nil
	state.toggleSystemToolPin(200)
	if !state.systemTools.pinnedKeys[`c:\program files\mozilla firefox\firefox.exe`] {
		t.Fatalf("pin was not keyed by the image path: keys=%v pid=%d rows=%+v", state.systemTools.pinnedKeys, state.systemTools.processMenuPID, state.systemTools.processRows)
	}
	saved := state.snapshot()
	restored := newTestState(t, options)
	restored.restoreLocal(saved)
	restored.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: []systemtools.Process{
			{PID: 4, Name: "System", WorkingSet: 10 << 20},
			{PID: 900, Name: "firefox.exe", WorkingSet: 200 << 20, ExecutablePath: `C:\Program Files\Mozilla Firefox\firefox.exe`},
		},
	})
	if !restored.systemTools.pinnedProcesses[900] {
		t.Fatal("a new PID of the pinned image did not restore the pin")
	}
}

func TestSystemToolsNetworkRateFollowsSamples(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	processes := []systemtools.Process{{PID: 4, Name: "System"}}
	start := time.Now()
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: start, processes: processes,
		network: systemtools.NetworkStats{Received: 100, Sent: 50, Active: 1},
	})
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: start.Add(time.Second), processes: processes,
		network: systemtools.NetworkStats{Received: 1100, Sent: 550, Active: 1},
	})
	if state.systemTools.metricReceived != 1000 || state.systemTools.metricSent != 500 {
		t.Fatalf("network rate = %v/%v, want 1000/500 bytes per second",
			state.systemTools.metricReceived, state.systemTools.metricSent)
	}
	if len(state.systemTools.metricHistoryNetwork) != 2 {
		t.Fatalf("network history = %v", state.systemTools.metricHistoryNetwork)
	}
}

func TestSystemToolsTreeToleratesParentCycle(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: []systemtools.Process{
			{PID: 10, ParentPID: 20, Name: "a.exe"},
			{PID: 20, ParentPID: 10, Name: "b.exe"},
		},
	})
	state.Click(hitSystemToolsViewTree)
	if len(state.systemTools.processRows) != 2 {
		t.Fatalf("cycle rows = %+v, want both processes treated as roots", state.systemTools.processRows)
	}
}

func TestSystemToolsGPUColumnFollowsTheSnapshot(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: []systemtools.Process{
			{PID: 4, Name: "System", WorkingSet: 10 << 20},
			{PID: 200, ParentPID: 4, Name: "firefox.exe", WorkingSet: 200 << 20},
			{PID: 300, ParentPID: 4, Name: "svchost.exe", WorkingSet: 60 << 20},
		},
		applications: map[uint32]string{200: "Firefox"},
		gpu:          9.9,
		gpuProcesses: map[uint32]float64{200: 9.9, 300: 0},
		gpuAvailable: true,
	})
	state.Click(hitSystemToolsViewList)
	for _, row := range state.systemTools.processRows {
		if row.kind != systemToolProcessLine || row.process.PID != 200 {
			continue
		}
		if row.gpu != 9.9 {
			t.Fatalf("firefox GPU = %v, want 9.9", row.gpu)
		}
		if state.systemTools.metricGPU != 9.9 {
			t.Fatalf("header GPU = %v, want 9.9", state.systemTools.metricGPU)
		}
		return
	}
	t.Fatal("firefox row is missing")
}

func TestSystemToolsProcessMenuClickReachesTheAction(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.Click(hitSystemTools)
	state.applySystemToolsSnapshot(systemToolsSnapshot{
		kind: systemToolProcesses, at: time.Now(), processes: []systemtools.Process{
			{PID: 4, Name: "System", WorkingSet: 10 << 20},
			{PID: 200, ParentPID: 4, Name: "firefox.exe", WorkingSet: 200 << 20},
		},
		applications: map[uint32]string{200: "Firefox"},
	})
	state.systemTools.processMenu = true
	state.systemTools.processMenuPID = 200
	state.systemTools.processMenuAt = gfx.Point{X: 460, Y: 330}
	view, err := headless.Open(state.WindowConfig(app.Config{Title: "System tools menu", Width: 1400, Height: 900,
		Tree: Tree(), Paint: state.Paint, OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key}), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	if err = view.Click(520, 350); err != nil {
		t.Fatal(err)
	}
	if state.systemTools.confirmKill != 200 || state.systemTools.killTree {
		t.Fatalf("clicked single kill: confirmation=%d tree=%v", state.systemTools.confirmKill, state.systemTools.killTree)
	}
}

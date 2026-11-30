//go:build windows

package workbench

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/systemtools"
)

// The Win32 priority classes. They are stable values, not enum names from
// x/sys, because the context menu passes them straight to SetPriorityClass.
const (
	systemToolPriorityIdle        uint32 = 0x00000040
	systemToolPriorityBelowNormal uint32 = 0x00004000
	systemToolPriorityNormal      uint32 = 0x00000020
	systemToolPriorityAboveNormal uint32 = 0x00008000
	systemToolPriorityHigh        uint32 = 0x00000080
	systemToolPriorityRealtime    uint32 = 0x00000100
)

type systemToolPriorityOption struct {
	class uint32
	label string
}

func (state *State) systemToolPriorities() []systemToolPriorityOption {
	m := state.messages
	return []systemToolPriorityOption{
		{class: systemToolPriorityRealtime, label: m.SystemToolsPriorityRealtime},
		{class: systemToolPriorityHigh, label: m.SystemToolsPriorityHigh},
		{class: systemToolPriorityAboveNormal, label: m.SystemToolsPriorityAbove},
		{class: systemToolPriorityNormal, label: m.SystemToolsPriorityNormal},
		{class: systemToolPriorityBelowNormal, label: m.SystemToolsPriorityBelow},
		{class: systemToolPriorityIdle, label: m.SystemToolsPriorityIdle},
	}
}

func (state *State) systemToolPriorityName(class uint32) string {
	for _, option := range state.systemToolPriorities() {
		if option.class == class {
			return option.label
		}
	}
	return "—"
}

func (state *State) systemToolIOPriorities() []systemToolPriorityOption {
	m := state.messages
	return []systemToolPriorityOption{
		{class: 0, label: m.SystemToolsIOPriorityVeryLow},
		{class: 1, label: m.SystemToolsIOPriorityLow},
		{class: 2, label: m.SystemToolsIOPriorityNormal},
		{class: 3, label: m.SystemToolsIOPriorityHigh},
		{class: 4, label: m.SystemToolsIOPriorityCritical},
	}
}

func (state *State) systemToolIOPriorityName(class uint32) string {
	for _, option := range state.systemToolIOPriorities() {
		if option.class == class {
			return option.label
		}
	}
	return "—"
}

func (state *State) systemToolMemoryPriorities() []systemToolPriorityOption {
	m := state.messages
	return []systemToolPriorityOption{
		{class: 1, label: m.SystemToolsMemoryVeryLow},
		{class: 2, label: m.SystemToolsMemoryLow},
		{class: 3, label: m.SystemToolsMemoryMedium},
		{class: 4, label: m.SystemToolsMemoryBelow},
		{class: 5, label: m.SystemToolsMemoryNormal},
	}
}

func (state *State) systemToolMemoryPriorityName(class uint32) string {
	for _, option := range state.systemToolMemoryPriorities() {
		if option.class == class {
			return option.label
		}
	}
	return "—"
}

// systemToolsPointer opens the process actions on a secondary press. The rows
// keep their primary press for selection and expansion; a right press only
// selects the process the menu acts on.
func (state *State) systemToolsPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	if state.modal != modalNone || state.activeSection != sectionSystemTools ||
		state.systemTools.tab != systemToolProcesses {
		return gfx.EventResult{}, false
	}
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonSecondary {
		return gfx.EventResult{}, false
	}
	if event.Target.Scope() != hitSystemToolsProcessRow {
		return gfx.EventResult{}, false
	}
	index := item(event.Target)
	tools := &state.systemTools
	if index < 0 || index >= len(tools.processRows) || tools.processRows[index].kind == systemToolProcessGroup {
		return gfx.EventResult{}, false
	}
	state.selectSystemToolProcess(index)
	tools.processMenu = true
	tools.processMenuPID = tools.processRows[index].process.PID
	tools.processMenuAt = gfx.Point{X: event.X, Y: event.Y}
	return gfx.EventResult{Handled: true, Repaint: true}, true
}

func (state *State) systemToolMenuProcess() (systemToolProcessRow, bool) {
	tools := &state.systemTools
	for index := range tools.processRows {
		row := tools.processRows[index]
		if row.kind != systemToolProcessGroup && row.process.PID == tools.processMenuPID {
			return row, true
		}
	}
	return systemToolProcessRow{}, false
}

// declareSystemToolProcessMenu draws the row's actions over the table. A row
// menu names the pid when it opens, so a refresh while the menu is up cannot
// retarget it.
func (state *State) declareSystemToolProcessMenu(c ui.C) {
	tools := &state.systemTools
	if !tools.processMenu || tools.processMenuPID == 0 {
		return
	}
	row, ok := state.systemToolMenuProcess()
	if !ok {
		tools.processMenu = false
		return
	}
	m := state.messages
	pinned := tools.pinnedProcesses[row.process.PID]
	pinLabel, pinIcon := m.SystemToolsPin, uint8(iconPin)
	if pinned {
		pinLabel, pinIcon = m.SystemToolsUnpin, iconPinOff
	}
	suspended := tools.suspended[row.process.PID]
	suspendLabel, suspendIcon := m.SystemToolsSuspend, uint8(iconPause)
	if suspended {
		suspendLabel, suspendIcon = m.SystemToolsResume, iconPlay
	}
	var rows menuRows
	rows.add(components.ContextMenuItem{
		ID: hitSystemToolsMenuKillOne, Label: m.SystemToolsKill, Icon: lucideIcons[iconStop],
		Variant: components.ContextMenuItemDestructive,
	})
	rows.add(components.ContextMenuItem{
		ID: hitSystemToolsMenuKill, Label: m.SystemToolsKillTree, Icon: lucideIcons[iconTrash],
	})
	if strings.EqualFold(row.exe, "explorer.exe") {
		rows.add(components.ContextMenuItem{
			ID: hitSystemToolsMenuRestartShell, Label: m.SystemToolsRestartExplorer, Icon: lucideIcons[iconRefresh],
		})
	}
	rows.separate()
	rows.addSubmenu(components.ContextMenuItem{
		Label: m.SystemToolsPriority, Icon: lucideIcons[iconGauge],
	}, func(menu *ui.MenuItems) {
		state.declareSystemToolPrioritySubmenu(c, menu, row)
	})
	rows.addSubmenu(components.ContextMenuItem{
		Label: m.SystemToolsIOPriority, Icon: lucideIcons[iconHardDrive],
	}, func(menu *ui.MenuItems) {
		state.declareSystemToolIOPrioritySubmenu(c, menu, row)
	})
	rows.addSubmenu(components.ContextMenuItem{
		Label: m.SystemToolsMemoryPriority, Icon: lucideIcons[iconProcess],
	}, func(menu *ui.MenuItems) {
		state.declareSystemToolMemoryPrioritySubmenu(c, menu, row)
	})
	rows.add(components.ContextMenuItem{
		ID: hitSystemToolsMenuEfficiency, Label: m.SystemToolsEfficiency, Icon: lucideIcons[iconSparkles],
		Kind: components.ContextMenuCheckbox, Checked: row.process.Efficiency,
	})
	rows.add(components.ContextMenuItem{ID: hitSystemToolsMenuSuspend, Label: suspendLabel, Icon: lucideIcons[suspendIcon]})
	rows.separate()
	rows.add(components.ContextMenuItem{ID: hitSystemToolsMenuPin, Label: pinLabel, Icon: lucideIcons[pinIcon]})
	rows.addSubmenu(components.ContextMenuItem{Label: m.SystemToolsCopy, Icon: lucideIcons[iconCopy]}, func(menu *ui.MenuItems) {
		state.declareSystemToolCopySubmenu(c, menu, row)
	})
	rows.add(components.ContextMenuItem{
		ID: hitSystemToolsMenuOpenLocation, Label: m.SystemToolsOpenLocation, Icon: lucideIcons[iconFolderOpen],
		Disabled: row.process.ExecutablePath == "",
	})
	rows.add(components.ContextMenuItem{
		ID: hitSystemToolsMenuDump, Label: m.SystemToolsCreateDump, Icon: lucideIcons[iconFileDown],
		Disabled: row.process.PID == 0 || row.process.PID == 4,
	})
	rows.add(components.ContextMenuItem{ID: hitSystemToolsMenuDetails, Label: m.SystemToolsDetails, Icon: lucideIcons[iconInfo]})
	state.declareRowsMenu(c, &tools.processMenu, tools.processMenuAt, hitSystemToolsMenuDismiss, &rows, state.chooseSystemToolProcessMenu)
}

func (state *State) declareSystemToolPrioritySubmenu(c ui.C, menu *ui.MenuItems, row systemToolProcessRow) {
	for _, option := range state.systemToolPriorities() {
		option := option
		item := menu.Item(option.label).Chosen(row.process.PriorityClass == option.class)
		if item.Clicked() {
			c.After(func() {
				state.applySystemToolPriority(row.process.PID, option.class, option.label)
			})
		}
	}
}

func (state *State) declareSystemToolIOPrioritySubmenu(c ui.C, menu *ui.MenuItems, row systemToolProcessRow) {
	for _, option := range state.systemToolIOPriorities() {
		option := option
		item := menu.Item(option.label)
		if row.process.IOPriorityKnown {
			item.Chosen(row.process.IOPriority == option.class)
		}
		if item.Clicked() {
			c.After(func() {
				if err := systemtools.SetProcessIOPriority(row.process.PID, option.class); err != nil {
					state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
					state.closeSystemToolProcessMenu()
					return
				}
				state.status = fmt.Sprintf("%s: %s", state.messages.SystemToolsIOPriority, option.label)
				state.closeSystemToolProcessMenu()
			})
		}
	}
}

func (state *State) declareSystemToolMemoryPrioritySubmenu(c ui.C, menu *ui.MenuItems, row systemToolProcessRow) {
	for _, option := range state.systemToolMemoryPriorities() {
		option := option
		item := menu.Item(option.label)
		if row.process.MemoryPriority != 0 {
			item.Chosen(row.process.MemoryPriority == option.class)
		}
		if item.Clicked() {
			c.After(func() {
				if err := systemtools.SetProcessMemoryPriority(row.process.PID, option.class); err != nil {
					state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
					state.closeSystemToolProcessMenu()
					return
				}
				state.status = fmt.Sprintf("%s: %s", state.messages.SystemToolsMemoryPriority, option.label)
				state.closeSystemToolProcessMenu()
			})
		}
	}
}

func (state *State) declareSystemToolCopySubmenu(c ui.C, menu *ui.MenuItems, row systemToolProcessRow) {
	copyLabel := func(label, value string) {
		if item := menu.Item(label); item.Clicked() {
			c.After(func() {
				state.copySystemToolText(value)
				state.closeSystemToolProcessMenu()
			})
		}
	}
	copyLabel(state.messages.SystemToolsCopyName, row.display)
	copyLabel(state.messages.SystemToolsCopyImage, row.exe)
	copyLabel(state.messages.SystemToolsCopyPID, fmt.Sprint(row.process.PID))
	if row.process.ExecutablePath != "" {
		copyLabel(state.messages.SystemToolsCopyPath, row.process.ExecutablePath)
	} else {
		menu.Item(state.messages.SystemToolsCopyPath).Disabled(true)
	}
	menu.Separator()
	copyLabel(state.messages.SystemToolsCopyDetails, state.systemToolProcessDetailsText(row))
}

func (state *State) chooseSystemToolProcessMenu(id gfx.ID) {
	tools := &state.systemTools
	tools.processMenu = false
	if tools.processMenuPID == 0 {
		return
	}
	row, ok := state.systemToolMenuProcess()
	if !ok {
		tools.processMenuPID = 0
		return
	}
	pid := row.process.PID
	switch id {
	case hitSystemToolsMenuDetails:
		if index := state.indexOfSystemToolProcess(pid); index >= 0 {
			state.selectSystemToolProcess(index)
		}
	case hitSystemToolsMenuOpenLocation:
		if row.process.ExecutablePath != "" {
			if err := state.options.RevealPath(row.process.ExecutablePath); err != nil {
				state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
			}
		}
	case hitSystemToolsMenuRestartShell:
		if err := systemtools.RestartExplorer(pid); err != nil {
			state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
			return
		}
		state.status = state.messages.SystemToolsRestartExplorer
	case hitSystemToolsMenuDump:
		path, err := systemtools.CreateMemoryDump(pid)
		if err != nil {
			state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
			return
		}
		state.status = fmt.Sprintf(state.messages.SystemToolsDumpDoneFmt, path)
	case hitSystemToolsMenuSuspend:
		state.toggleSystemToolSuspend(pid)
	case hitSystemToolsMenuEfficiency:
		on := !row.process.Efficiency
		if err := systemtools.SetProcessEfficiency(pid, on); err != nil {
			state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
			return
		}
		state.status = fmt.Sprintf("%s: %s", state.messages.SystemToolsEfficiency, state.systemToolOnOff(on))
	case hitSystemToolsMenuPin:
		state.toggleSystemToolPin(pid)
	case hitSystemToolsMenuKillOne:
		tools.selectedPID = pid
		tools.confirmKill = pid
		tools.killTree = false
	case hitSystemToolsMenuKill:
		tools.selectedPID = pid
		tools.confirmKill = pid
		tools.killTree = true
	}
}

func (state *State) systemToolOnOff(on bool) string {
	if on {
		return state.messages.SystemToolsOn
	}
	return state.messages.SystemToolsOff
}

func (state *State) applySystemToolPriority(pid uint32, class uint32, label string) {
	if err := systemtools.SetProcessPriority(pid, class); err != nil {
		state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
		return
	}
	state.status = fmt.Sprintf("%s: %s", state.messages.SystemToolsPriority, label)
	state.closeSystemToolProcessMenu()
}

func (state *State) toggleSystemToolSuspend(pid uint32) {
	tools := &state.systemTools
	if tools.suspended == nil {
		tools.suspended = map[uint32]bool{}
	}
	row, ok := state.systemToolMenuProcess()
	if !ok {
		return
	}
	if tools.suspended[pid] {
		if err := systemtools.ResumeProcess(pid); err != nil {
			state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
			return
		}
		delete(tools.suspended, pid)
		state.status = fmt.Sprintf(state.messages.SystemToolsResumedFmt, row.display)
	} else {
		if err := systemtools.SuspendProcess(pid); err != nil {
			state.status = fmt.Sprintf("%s: %v", state.messages.SystemToolsFailed, err)
			return
		}
		tools.suspended[pid] = true
		state.status = fmt.Sprintf(state.messages.SystemToolsSuspendedFmt, row.display)
	}
	state.rebuildSystemToolProcessRows()
	state.closeSystemToolProcessMenu()
}

func (state *State) copySystemToolText(value string) {
	if state.options.SetClipboardText == nil {
		return
	}
	if err := state.options.SetClipboardText(value); err != nil {
		state.status = fmt.Sprintf(state.messages.StatusClipboardFailedFmt, err)
		return
	}
	state.status = state.messages.StatusClipboardCopied
}

func (state *State) systemToolProcessDetailsText(row systemToolProcessRow) string {
	priority := state.systemToolPriorityName(row.process.PriorityClass)
	text := fmt.Sprintf("%s\nPID: %d\n%s: %s\n%s: %s",
		row.process.Name, row.process.PID, state.messages.SystemToolsPath, row.process.ExecutablePath,
		state.messages.SystemToolsPriority, priority)
	if row.process.CommandLine != "" {
		text += fmt.Sprintf("\n%s: %s", state.messages.SystemToolsCommandLine, row.process.CommandLine)
	}
	if row.process.Service != "" {
		text += fmt.Sprintf("\n%s: %s", state.messages.SystemToolsService, row.process.Service)
	}
	return text
}

func (state *State) closeSystemToolProcessMenu() {
	state.systemTools.processMenu = false
	state.systemTools.processMenuPID = 0
}

// toggleSystemToolPin keeps a process at the head of its own sibling list.
// A pinned root rises to the top of its application or background group; a
// pinned child rises inside its parent's subtree, never above another group.
func (state *State) toggleSystemToolPin(pid uint32) {
	tools := &state.systemTools
	if tools.pinnedProcesses == nil {
		tools.pinnedProcesses = map[uint32]bool{}
	}
	if tools.pinnedKeys == nil {
		tools.pinnedKeys = map[string]bool{}
	}
	row, ok := state.systemToolMenuProcess()
	if !ok {
		return
	}
	key := systemToolPinKey(row.process)
	if tools.pinnedProcesses[pid] {
		delete(tools.pinnedProcesses, pid)
		delete(tools.pinnedKeys, key)
		state.status = fmt.Sprintf(state.messages.SystemToolsUnpinnedFmt, row.display)
	} else {
		tools.pinnedProcesses[pid] = true
		tools.pinnedKeys[key] = true
		state.expandSystemToolAncestors(pid)
		state.status = fmt.Sprintf(state.messages.SystemToolsPinnedFmt, row.display)
	}
	state.rebuildSystemToolProcessRows()
	if index := state.indexOfSystemToolProcess(pid); index >= 0 {
		state.systemTools.processList.Select(index)
	}
	state.save()
}

// expandSystemToolAncestors opens the subtree from the group root to a pinned
// descendant, so the pinned row is visible where it moved.
func (state *State) expandSystemToolAncestors(pid uint32) {
	tools := &state.systemTools
	if tools.expandedProcesses == nil {
		tools.expandedProcesses = map[uint32]bool{}
	}
	byPID := make(map[uint32]int, len(tools.processNodes))
	for index := range tools.processNodes {
		byPID[tools.processNodes[index].process.PID] = index
	}
	index, ok := byPID[pid]
	if !ok {
		return
	}
	group := tools.processNodes[index].groupID
	tools.collapsedGroups[group] = false
	seen := map[uint32]bool{pid: true}
	for parent := tools.processNodes[index].process.ParentPID; parent != 0; {
		if seen[parent] {
			return
		}
		seen[parent] = true
		parentIndex, ok := byPID[parent]
		if !ok || tools.processNodes[parentIndex].groupID != group {
			return
		}
		tools.expandedProcesses[parent] = true
		parent = tools.processNodes[parentIndex].process.ParentPID
	}
}

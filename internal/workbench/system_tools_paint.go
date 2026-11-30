package workbench

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/perfhistory"
	"motty/internal/systemtools"
)

const (
	systemToolPIDWidth            = float32(52)
	systemToolServiceStateWidth   = float32(86)
	systemToolServiceStartWidth   = float32(118)
	systemToolServiceAccountWidth = float32(158)
	systemToolCPUWidth            = float32(58)
	systemToolMemoryWidth         = float32(78)
	systemToolReadWidth           = float32(88)
	systemToolWriteWidth          = float32(88)
	systemToolIOWidth             = float32(72)
	systemToolGPUWidth            = float32(48)
	systemToolThreadsWidth        = float32(48)
	systemToolKindWidth           = float32(88)
	systemToolProtoWidth          = float32(52)
	systemToolAddrWidth           = float32(148)
	systemToolStateWidth          = float32(92)
	systemToolConnectionPID       = float32(48)
	systemToolAggregateHeight     = float32(22)
)

// declareSystemToolsWorkspace declares the System tools page. On a target whose
// systemtools package has no data source it declares nothing: the page also has
// no menu row there, so this is only a guard for a section restored from a
// configuration written by a Windows build.
func (state *State) declareSystemToolsWorkspace(c ui.C) {
	if !systemToolsSupported() {
		ui.Column(c).Fill()
		return
	}
	state.pumpSystemTools()
	tools := &state.systemTools
	pal, m := state.pal, state.messages

	if tools.tab == systemToolFileLocks {
		state.systemToolsDroppedFiles()
	} else if canvas := c.Canvas(); canvas != nil {
		// One wake-up per interval while the page is visible; the page asks for
		// nothing at all once another section is active.
		canvas.RequestFrameIn(state.systemToolRefreshInterval())
	}

	body := ui.Column(c).Fill().PadSides(12, 18, 0, 18)
	body.Children(func() {
		ui.Row(c).Height(38).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
			ui.Text(c, m.SystemToolsTitle).FontSize(18).Weight(gfx.WeightSemibold).Color(pal.text).Shrink(0)
			if state.systemTools.tab == systemToolProcesses {
				ui.TextField(c, &state.systemTools.processQuery, m.SystemToolsSearch, m.SystemToolsSearch, ui.WithID(hitSystemToolsProcessSearch)).
					Icon(lucideIcons[iconSearch]).Height(28).Grow(1).MaxWidth(360).MinWidth(140)
			}
			if state.systemTools.tab == systemToolServices {
				ui.TextField(c, &state.systemTools.serviceQuery, m.SystemToolsSearchServices, m.SystemToolsSearchServices, ui.WithID(hitSystemToolsServiceSearch)).
					Icon(lucideIcons[iconSearch]).Height(28).Grow(1).MaxWidth(360).MinWidth(140)
			}
			if state.systemTools.tab == systemToolStartup {
				ui.TextField(c, &state.systemTools.startupQuery, m.SystemToolsSearchStartup, m.SystemToolsSearchStartup, ui.WithID(hitSystemToolsStartupSearch)).
					Icon(lucideIcons[iconSearch]).Height(28).Grow(1).MaxWidth(360).MinWidth(140)
			}
			refreshWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsRefresh, false)
			state.declareButtonSized(c, hitSystemToolsRefresh, m.SystemToolsRefresh, iconRefresh, false, false, true, toolbarFont, false).
				Size(refreshWidth, 28)
			if state.systemTools.tab == systemToolProcesses {
				killWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsKill, false)
				state.declareButtonSized(c, hitSystemToolsKill, m.SystemToolsKill, 0, false, true, state.systemTools.selectedPID != 0, toolbarFont, false).
					Size(killWidth, 28)
			}
		})

		state.declareSystemToolsTabs(c)
		if tools.tab == systemToolProcesses {
			state.declareSystemToolProcessToolbar(c)
		}

		switch tools.tab {
		case systemToolFileLocks:
			state.declareSystemToolFileLocks(c)
		case systemToolConnections:
			state.declareSystemToolConnections(c)
		case systemToolServices:
			state.declareSystemToolServices(c)
		case systemToolStartup:
			state.declareSystemToolStartup(c)
		case systemToolMemory:
			state.declareSystemToolMemory(c)
		case systemToolHistory:
			state.declareSystemToolHistory(c)
		default:
			state.declareSystemToolProcesses(c)
		}
	})
}

func (state *State) declareSystemToolsTabs(c ui.C) {
	pal, m := state.pal, state.messages
	ui.Row(c).Height(systemToolsTabHeight).Shrink(0).Gap(16).MarginSides(0, 0, 12, 0).Items(ui.Center).
		Children(func() {
			state.declareSystemToolsTab(c, hitSystemToolsTabProcesses, m.SystemToolsProcesses, systemToolProcesses)
			state.declareSystemToolsTab(c, hitSystemToolsTabServices, m.SystemToolsServices, systemToolServices)
			state.declareSystemToolsTab(c, hitSystemToolsTabStartup, m.SystemToolsStartup, systemToolStartup)
			state.declareSystemToolsTab(c, hitSystemToolsTabMemory, m.SystemToolsMemory, systemToolMemory)
			state.declareSystemToolsTab(c, hitSystemToolsTabFileLocks, m.SystemToolsFileLocks, systemToolFileLocks)
			state.declareSystemToolsTab(c, hitSystemToolsTabConnections, m.SystemToolsConnections, systemToolConnections)
			state.declareSystemToolsTab(c, hitSystemToolsTabHistory, m.SystemToolsHistory, systemToolHistory)
		})
	ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(pal.line)
}

func (state *State) declareSystemToolProcessToolbar(c ui.C) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	ui.Row(c).Height(30).Shrink(0).FillWidth().Gap(8).MarginSides(0, 0, 8, 0).Items(ui.Center).Children(func() {
		ui.Row(c).Height(28).Shrink(0).Gap(2).PadSides(2, 2, 2, 2).Radius(radius.control).
			Background(withAlpha(pal.text, 0.04)).Children(func() {
			state.declareSystemToolViewButton(c, hitSystemToolsViewApplications, m.SystemToolsApplications, systemToolViewApplications)
			state.declareSystemToolViewButton(c, hitSystemToolsViewTree, m.SystemToolsProcessTree, systemToolViewTree)
			state.declareSystemToolViewButton(c, hitSystemToolsViewList, m.SystemToolsList, systemToolViewList)
		})
		ui.Slot(c).Grow(1).MinWidth(4)
		eyeIcon, eyeLabel := uint8(iconEye), m.SystemToolsHideSystem
		if tools.hideSystem {
			eyeIcon, eyeLabel = iconEyeOff, m.SystemToolsShowSystem
		}
		eyeWidth := toolbarButtonWidth(c.Canvas(), eyeLabel, false)
		state.declareButtonSized(c, hitSystemToolsHideSystem, eyeLabel, eyeIcon, false, false, true, toolbarFont, false).
			Size(eyeWidth, 28)
		interval := systemToolRefreshSeconds(state.systemToolRefreshInterval())
		intervalLabel := fmt.Sprintf(m.SystemToolsRefreshEveryFmt, interval)
		intervalWidth := toolbarButtonWidth(c.Canvas(), intervalLabel, false)
		state.declareButtonSized(c, hitSystemToolsRefreshInterval, intervalLabel, 0, false, false, true, toolbarFont, false).
			Size(intervalWidth, 28)
	})
}

func (state *State) declareSystemToolViewButton(c ui.C, id gfx.ID, label string, view systemToolProcessView) {
	pal := state.pal
	active := state.systemTools.processView == view
	foreground := pal.muted
	background := gfx.Color{}
	if active {
		foreground = pal.text
		background = withAlpha(pal.accent, 0.16)
	}
	width := toolbarButtonWidth(c.Canvas(), label, false)
	if width < 48 {
		width = 48
	}
	ui.Row(c).Height(24).Width(width).Shrink(0).Radius(4).Background(background).
		Items(ui.Center).Justify(ui.Center).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active}).Children(func() {
		ui.Text(c, label).FontSize(metrics.FontSizeS).Weight(gfx.WeightMedium).Color(foreground).Ellipsis()
	})
}

func (state *State) declareSystemToolChip(c ui.C, id gfx.ID, label string, active bool) {
	pal := state.pal
	foreground := pal.muted
	background := gfx.Color{}
	if active {
		foreground = pal.text
		background = withAlpha(pal.accent, 0.16)
	}
	width := toolbarButtonWidth(c.Canvas(), label, false) + 14
	if width < 48 {
		width = 48
	}
	ui.Row(c).Height(26).Width(width).Shrink(0).Radius(4).Background(background).
		Items(ui.Center).Justify(ui.Center).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active}).Children(func() {
		ui.Text(c, label).FontSize(metrics.FontSizeS).Weight(gfx.WeightMedium).Color(foreground).Ellipsis()
	})
}

func (state *State) declareSystemToolsTab(c ui.C, id gfx.ID, label string, tab systemToolTab) {
	pal := state.pal
	active := state.systemTools.tab == tab
	width := toolbarButtonWidth(c.Canvas(), label, false) + 12
	if width < 52 {
		width = 52
	}
	foreground := pal.muted
	underline := gfx.Color{}
	weight := gfx.WeightRegular
	if active {
		foreground, underline, weight = pal.text, pal.accent, gfx.WeightSemibold
	}
	tabBox := ui.Column(c).Height(systemToolsTabHeight-1).Width(width).Shrink(0).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active})
	tabBox.Children(func() {
		ui.Column(c).Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(metrics.FontSizeS + 1).Weight(weight).Color(foreground).Ellipsis()
		})
		ui.Slot(c).Height(2).Shrink(0).FillWidth().Background(underline)
	})
}

func (state *State) declareSystemToolProcesses(c ui.C) {
	m := state.messages
	tools := &state.systemTools
	if query := strings.TrimSpace(tools.processQuery.Text()); query != tools.processQueryShown {
		tools.processQueryShown = query
		state.rebuildSystemToolProcessRows()
	}
	state.declareSystemToolProcessMetrics(c)
	if tools.confirmKill != 0 {
		state.declareSystemToolKillStrip(c)
	}
	if len(tools.processRows) == 0 {
		if tools.jobRunning {
			state.declareSystemToolsEmpty(c, iconRefresh, m.SystemToolsLoading)
		} else if tools.processQueryShown != "" {
			state.declareSystemToolsEmpty(c, iconSearch, m.SystemToolsNoMatch)
		} else {
			state.declareSystemToolsEmpty(c, iconGauge, m.SystemToolsNoProcesses)
		}
		return
	}
	if tools.processList.Selected() != state.indexOfSystemToolProcess(tools.selectedPID) {
		tools.processList.Select(state.indexOfSystemToolProcess(tools.selectedPID))
	}
	board := ui.Row(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Gap(12)
	board.Children(func() {
		table := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().
			Border(1, withAlpha(state.pal.line, 0.8)).Radius(radius.control).Clip()
		table.Children(func() {
			ui.Row(c).Height(systemToolAggregateHeight).Shrink(0).FillWidth().Gap(0).Items(ui.Center).
				Background(state.pal.surfaceSoft).PadSides(0, 20, 0, 10).Children(func() {
				ui.Text(c, fmt.Sprintf(m.SystemToolsProcessCountFmt, func() int {
					if tools.processQueryShown != "" || tools.hideSystem {
						return tools.processVisible
					}
					return tools.processCount
				}())).
					FontSize(metrics.FontSizeS - 1).Color(state.pal.muted).Grow(1).MinWidth(0).Ellipsis()
				state.declareSystemToolAggregateCell(c, fmt.Sprintf("%.0f%%", tools.metricCPU), systemToolCPUWidth)
				state.declareSystemToolAggregateCell(c, formatSystemToolBytes(tools.metricMemory), systemToolMemoryWidth)
				state.declareSystemToolAggregateCell(c, formatSystemToolRate(tools.metricRead), systemToolReadWidth)
				state.declareSystemToolAggregateCell(c, formatSystemToolRate(tools.metricWrite), systemToolWriteWidth)
				state.declareSystemToolAggregateCell(c, formatSystemToolRate(tools.metricRead+tools.metricWrite), systemToolIOWidth)
				state.declareSystemToolAggregateCell(c, fmt.Sprintf("%.0f%%", tools.metricGPU), systemToolGPUWidth)
			})
			ui.Row(c).Height(systemToolsHeaderHeight-systemToolAggregateHeight).Shrink(0).FillWidth().Gap(0).
				Items(ui.Center).Background(state.pal.surfaceSoft).PadSides(0, 20, 0, 10).Children(func() {
				state.declareSystemToolSortHeader(c, m.SystemToolsName, 0, systemToolSortName, hitSystemToolsSortName)
				state.declareSystemToolSortHeader(c, m.SystemToolsPID, systemToolPIDWidth, systemToolSortPID, hitSystemToolsSortPID)
				state.declareSystemToolSortHeader(c, m.SystemToolsCPU, systemToolCPUWidth, systemToolSortCPU, hitSystemToolsSortCPU)
				state.declareSystemToolSortHeader(c, m.SystemToolsMemory, systemToolMemoryWidth, systemToolSortMemory, hitSystemToolsSortMemory)
				state.declareSystemToolSortHeader(c, m.SystemToolsDiskRead, systemToolReadWidth, systemToolSortRead, hitSystemToolsSortRead)
				state.declareSystemToolSortHeader(c, m.SystemToolsDiskWrite, systemToolWriteWidth, systemToolSortWrite, hitSystemToolsSortWrite)
				state.declareSystemToolHeaderCell(c, m.SystemToolsIO, systemToolIOWidth)
				state.declareSystemToolHeaderCell(c, m.SystemToolsGPU, systemToolGPUWidth)
			})
			ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(withAlpha(state.pal.line, 0.9)).Draw(func(d *ui.DrawContext) {
				d.Canvas.Fill(d.Rect, withAlpha(state.pal.line, 0.9))
			})
			list := ui.List(c, &tools.processList, len(tools.processRows), state.declareSystemToolProcessRow).
				Grow(1).Shrink(1).MinHeight(0).FillWidth()
			list.AlwaysScrollbars().ScrollbarSize(catalogBarGutter).Label(m.SystemToolsProcesses)
		})
		state.declareSystemToolProcessDetails(c)
	})
	state.declareSystemToolProcessMenu(c)
}

func (state *State) declareSystemToolProcessDetails(c ui.C) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	panel := ui.Column(c).Width(296).Shrink(0).FillHeight().Background(pal.surface).
		Border(1, withAlpha(pal.line, 0.8)).Radius(radius.control).PadSides(14, 14, 14, 14)
	panel.Children(func() {
		ui.Row(c).Height(28).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Icon(c, lucideIcons[iconGauge]).Size(18, 18).Color(pal.muted).Shrink(0)
			ui.Text(c, m.SystemToolsThisMachine).FontSize(metrics.FontSizeS + 2).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis()
		})
		state.declareSystemToolDetailRow(c, "CPU", fmt.Sprintf(m.SystemToolsLogicalCoresFmt, runtime.NumCPU()))
		state.declareSystemToolDetailRow(c, m.SystemToolsMemory, formatSystemToolBytes(tools.machineMemory)+" "+m.SystemToolsUsed)
		state.declareSystemToolDetailRow(c, m.SystemToolsProcesses, fmt.Sprintf("%d", tools.processCount))
		ui.Slot(c).Height(1).Shrink(0).FillWidth().MarginSides(8, 0, 8, 0).Draw(func(d *ui.DrawContext) {
			d.Canvas.Fill(d.Rect, withAlpha(pal.line, 0.7))
		})
		ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Scrollbars().Children(func() {
			ui.Text(c, m.SystemToolsProcessDetails).FontSize(metrics.FontSizeS + 1).Weight(gfx.WeightSemibold).
				Color(pal.text).Height(26).Shrink(0)
			process, ok := state.selectedSystemToolProcess()
			if !ok {
				ui.Text(c, m.SystemToolsSelectProcess).FontSize(metrics.FontSizeS).Color(pal.faint).Height(24).Shrink(0)
				return
			}
			state.declareSystemToolDetailRow(c, m.SystemToolsName, process.Name)
			state.declareSystemToolDetailRow(c, m.SystemToolsPID, fmt.Sprintf("%d", process.PID))
			state.declareSystemToolDetailRow(c, m.SystemToolsParentPID, fmt.Sprintf("%d", process.ParentPID))
			if process.SessionIDKnown {
				state.declareSystemToolDetailRow(c, m.SystemToolsSession, fmt.Sprintf("%d", process.SessionID))
			}
			state.declareSystemToolDetailRow(c, m.SystemToolsThreads, fmt.Sprintf("%d", process.Threads))
			if process.Handles != 0 {
				state.declareSystemToolDetailRow(c, m.SystemToolsHandles, fmt.Sprintf("%d", process.Handles))
			}
			if started := formatSystemToolStart(process.CreateTime); started != "" {
				state.declareSystemToolDetailRow(c, m.SystemToolsStarted, started)
			}
			state.declareSystemToolDetailRow(c, m.SystemToolsMemory, formatSystemToolBytes(process.WorkingSet))
			if process.ExecutablePath != "" {
				state.declareSystemToolDetailRow(c, m.SystemToolsPath, process.ExecutablePath)
			}
			if process.CommandLine != "" {
				state.declareSystemToolDetailRow(c, m.SystemToolsCommandLine, process.CommandLine)
			}
			if process.Service != "" {
				state.declareSystemToolDetailRow(c, m.SystemToolsService, process.Service)
			}
			state.declareSystemToolDetailRow(c, m.SystemToolsPriority, state.systemToolPriorityName(process.PriorityClass))
			state.declareSystemToolDetailRow(c, m.SystemToolsEfficiency, state.systemToolOnOff(process.Efficiency))
			if process.IOPriorityKnown {
				state.declareSystemToolDetailRow(c, m.SystemToolsIOPriority, state.systemToolIOPriorityName(process.IOPriority))
			}
			if process.MemoryPriority != 0 {
				state.declareSystemToolDetailRow(c, m.SystemToolsMemoryPriority, state.systemToolMemoryPriorityName(process.MemoryPriority))
			}
			if row, found := state.systemToolProcessRow(process.PID); found {
				state.declareSystemToolDetailRow(c, "CPU", fmt.Sprintf("%.1f%%", row.cpu))
				state.declareSystemToolDetailRow(c, m.SystemToolsDiskRead, formatSystemToolRate(row.readRate))
				state.declareSystemToolDetailRow(c, m.SystemToolsDiskWrite, formatSystemToolRate(row.writeRate))
				state.declareSystemToolDetailRow(c, m.SystemToolsIO, formatSystemToolRate(row.readRate+row.writeRate))
				state.declareSystemToolDetailRow(c, m.SystemToolsGPU, formatSystemToolPercent(row.gpu))
			}
		})
	})
}

func (state *State) declareSystemToolDetailRow(c ui.C, label, value string) {
	ui.Row(c).Height(26).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(metrics.FontSizeS).Color(state.pal.muted).Shrink(0)
		ui.Row(c).Grow(1).MinWidth(0).Items(ui.Center).Justify(ui.End).Children(func() {
			ui.Text(c, value).FontSize(metrics.FontSizeS).Color(state.pal.text).Ellipsis()
		})
	})
}

func (state *State) systemToolProcessRow(pid uint32) (systemToolProcessRow, bool) {
	for _, row := range state.systemTools.processRows {
		if row.kind == systemToolProcessLine && row.process.PID == pid {
			return row, true
		}
	}
	return systemToolProcessRow{}, false
}

func (state *State) declareSystemToolProcessMetrics(c ui.C) {
	tools := &state.systemTools
	pal := state.pal
	ui.Row(c).Height(96).Shrink(0).FillWidth().Gap(10).MarginSides(0, 0, 8, 0).Children(func() {
		state.declareSystemToolMetricCard(c, "CPU", fmt.Sprintf("%.0f%%", tools.machineCPU),
			fmt.Sprintf(state.messages.SystemToolsLogicalCoresFmt, runtime.NumCPU()), tools.metricHistoryCPU, pal.accent)
		state.declareSystemToolMetricCard(c, state.messages.SystemToolsMemory,
			formatSystemToolBytes(tools.machineMemory), state.messages.SystemToolsWorkingSet, tools.metricHistoryMemory, pal.warning)
		state.declareSystemToolMetricCard(c, state.messages.SystemToolsDisk,
			formatSystemToolRate(tools.machineRead+tools.machineWrite), state.messages.SystemToolsReadWrite, tools.metricHistoryDisk, pal.success)
		state.declareSystemToolMetricCard(c, state.messages.SystemToolsNetwork,
			formatSystemToolRate(tools.metricReceived+tools.metricSent),
			fmt.Sprintf(state.messages.SystemToolsNetworkSubtitleFmt, formatSystemToolRate(tools.metricReceived), formatSystemToolRate(tools.metricSent)),
			tools.metricHistoryNetwork, withAlpha(pal.accent, 0.62))
		gpuValue, gpuNote := "—", state.messages.SystemToolsGPUUnavailable
		if tools.gpuAvailable {
			gpuValue, gpuNote = fmt.Sprintf("%.0f%%", tools.machineGPU), state.messages.SystemToolsGPUUsage
		} else if tools.gpuErr == nil {
			gpuNote = state.messages.SystemToolsGPUStarting
		}
		state.declareSystemToolMetricCard(c, state.messages.SystemToolsGPU,
			gpuValue, gpuNote, tools.metricHistoryGPU, withAlpha(pal.accentHot, 0.55))
	})
}

func (state *State) declareSystemToolMetricCard(c ui.C, title, value, subtitle string, history []float64, tint gfx.Color) {
	pal := state.pal
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Height(96).PadSides(12, 12, 10, 10).
		Background(pal.surface).Border(1, withAlpha(pal.line, 0.7)).Radius(radius.control).Children(func() {
		ui.Row(c).Height(18).Shrink(0).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Slot(c).Size(7, 7).Shrink(0).Draw(func(d *ui.DrawContext) {
				d.Canvas.Rounded(d.Rect, 3.5, tint)
			})
			ui.Text(c, title).FontSize(metrics.FontSizeS).Color(pal.muted).Grow(1).MinWidth(0).Ellipsis()
		})
		ui.Row(c).Height(34).Shrink(0).FillWidth().Gap(6).Items(ui.End).Children(func() {
			ui.Text(c, value).FontSize(22).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis().Shrink(1)
			ui.Text(c, subtitle).FontSize(metrics.FontSizeS - 1).Color(pal.faint).Ellipsis().Shrink(1)
		})
		ui.Slot(c).Grow(1).MinHeight(10).FillWidth().Draw(func(d *ui.DrawContext) {
			paintSystemToolSparkline(d, history, tint)
		})
	})
}

func paintSystemToolSparkline(d *ui.DrawContext, history []float64, tint gfx.Color) {
	area := d.Rect
	if area.Width < 8 || area.Height < 4 || len(history) < 2 {
		return
	}
	peak := float64(0)
	for _, value := range history {
		if value > peak {
			peak = value
		}
	}
	peak = max(peak, 1)
	builder := d.Canvas.PathBuilder()
	for index, value := range history {
		x := area.Width * float32(index) / float32(len(history)-1)
		y := area.Height - area.Height*float32(value/peak)
		if index == 0 {
			builder.MoveTo(x, y)
			continue
		}
		builder.LineTo(x, y)
	}
	d.Canvas.DrawPath(builder.Path(area.Width, area.Height), area, gfx.PathStyle{
		Stroke: withAlpha(tint, 0.95), StrokeWidth: 1.5, Cap: gfx.CapRound, Join: gfx.JoinRound,
	})
}

func (state *State) declareSystemToolProcessRow(item ui.ListRow) {
	index := item.Index
	c := item.C
	tools := &state.systemTools
	if index < 0 || index >= len(tools.processRows) {
		return
	}
	row := tools.processRows[index]
	pal := state.pal
	if row.kind == systemToolProcessGroup {
		state.declareSystemToolProcessGroupRow(item, row)
		return
	}
	selected := row.process.PID != 0 && row.process.PID == tools.selectedPID
	background := pal.surface
	if selected {
		background = pal.surfaceHot
	}
	line := item.Element.Height(systemToolsRowHeight).FillWidth().Gap(0).Items(ui.Center).Background(background).
		PadSides(0, 16, 0, 8).
		HitWith(hitSystemToolsProcessRow.At(index), row.display, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected})
	line.Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).
			Children(func() {
				if row.depth > 0 {
					ui.Slot(c).Width(float32(row.depth) * 24).Height(systemToolsRowHeight).Shrink(0).Draw(func(d *ui.DrawContext) {
						guide := withAlpha(pal.muted, 0.32)
						for level := 0; level < row.depth; level++ {
							x := d.Rect.X + float32(level)*24 + 9
							d.Canvas.Fill(gfx.Rect{X: x, Y: d.Rect.Y, Width: 1, Height: d.Rect.Height}, guide)
							if level == row.depth-1 {
								d.Canvas.Fill(gfx.Rect{X: x, Y: d.Rect.Y + d.Rect.Height/2, Width: 11, Height: 1}, guide)
							}
						}
					})
				}
				chevron := uint8(0)
				if row.children > 0 {
					chevron = iconChevronRight
					if row.expanded {
						chevron = iconChevronDown
					}
				}
				ui.Slot(c).Size(14, 14).Shrink(0).Children(func() {
					if chevron != 0 {
						ui.Icon(c, lucideIcons[chevron]).Size(12, 12).Color(pal.muted)
					}
				})
				state.declareSystemToolProcessIcon(c, row.display, row.group)
				if row.depth == 0 {
					ui.Text(c, row.display).FontSize(metrics.FontSizeS + 1).Weight(gfx.WeightSemibold).
						Color(pal.text).Ellipsis().Shrink(1)
					if !strings.EqualFold(strings.TrimSuffix(row.exe, ".exe"), row.display) {
						ui.Text(c, row.exe).FontSize(metrics.FontSizeS - 1).Color(pal.faint).Ellipsis().Shrink(1)
					}
					if tools.pinnedProcesses[row.process.PID] {
						ui.Icon(c, lucideIcons[iconPin]).Size(12, 12).Color(withAlpha(pal.accent, 0.95)).Shrink(0)
					}
					if tools.suspended[row.process.PID] {
						ui.Icon(c, lucideIcons[iconPause]).Size(12, 12).Color(withAlpha(pal.warning, 0.95)).Shrink(0)
					}
					if row.children > 0 {
						state.declareSystemToolCountBadge(c, row.children)
					}
				} else {
					ui.Text(c, row.exe).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis().Grow(1).MinWidth(0)
					if tools.pinnedProcesses[row.process.PID] {
						ui.Icon(c, lucideIcons[iconPin]).Size(12, 12).Color(withAlpha(pal.accent, 0.95)).Shrink(0)
					}
					if tools.suspended[row.process.PID] {
						ui.Icon(c, lucideIcons[iconPause]).Size(12, 12).Color(withAlpha(pal.warning, 0.95)).Shrink(0)
					}
				}
			})
		state.declareSystemToolMetricCell(c, fmt.Sprintf("%d", row.process.PID), systemToolPIDWidth, pal.muted, false)
		state.declareSystemToolMetricCell(c, fmt.Sprintf("%.1f%%", row.cpu), systemToolCPUWidth, pal.text, row.cpu >= 2)
		state.declareSystemToolMetricCell(c, formatSystemToolBytes(row.memory), systemToolMemoryWidth, pal.text, row.memory >= 300<<20)
		state.declareSystemToolMetricCell(c, formatSystemToolRate(row.readRate), systemToolReadWidth, pal.muted, row.readRate >= 200<<10)
		state.declareSystemToolMetricCell(c, formatSystemToolRate(row.writeRate), systemToolWriteWidth, pal.muted, row.writeRate >= 200<<10)
		state.declareSystemToolMetricCell(c, formatSystemToolRate(row.readRate+row.writeRate), systemToolIOWidth, pal.muted, row.readRate+row.writeRate >= 400<<10)
		state.declareSystemToolMetricCell(c, formatSystemToolPercent(row.gpu), systemToolGPUWidth, pal.muted, row.gpu >= 10)
	})
}

func (state *State) declareSystemToolProcessGroupRow(item ui.ListRow, row systemToolProcessRow) {
	pal := state.pal
	c := item.C
	tint := withAlpha(pal.accent, 0.13)
	if row.group != 0 {
		tint = withAlpha(pal.danger, 0.10)
	}
	line := item.Element.Height(systemToolsRowHeight).FillWidth().Gap(0).Items(ui.Center).Background(tint).
		PadSides(0, 16, 0, 8).HitWith(hitSystemToolsProcessRow.At(item.Index), row.display, gfx.HitOptions{Role: gfx.RoleButton})
	line.Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
			chevron := iconChevronDown
			if state.systemTools.collapsedGroups[row.group] {
				chevron = iconChevronRight
			}
			ui.Icon(c, lucideIcons[chevron]).Size(13, 13).Color(pal.muted).Shrink(0)
			ui.Slot(c).Size(8, 8).Shrink(0).Draw(func(d *ui.DrawContext) {
				d.Canvas.Rounded(d.Rect, 2, pal.accent)
			})
			ui.Text(c, row.display).FontSize(metrics.FontSizeS + 1).Weight(gfx.WeightSemibold).Color(pal.text).Shrink(0)
			state.declareSystemToolCountBadge(c, row.children)
		})
		state.declareSystemToolGroupMetricCell(c, fmt.Sprintf("%.0f%%", row.cpu), systemToolCPUWidth)
		state.declareSystemToolGroupMetricCell(c, formatSystemToolBytes(row.memory), systemToolMemoryWidth)
		state.declareSystemToolGroupMetricCell(c, formatSystemToolRate(row.readRate), systemToolReadWidth)
		state.declareSystemToolGroupMetricCell(c, formatSystemToolRate(row.writeRate), systemToolWriteWidth)
		state.declareSystemToolGroupMetricCell(c, formatSystemToolRate(row.readRate+row.writeRate), systemToolIOWidth)
		state.declareSystemToolGroupMetricCell(c, formatSystemToolPercent(row.gpu), systemToolGPUWidth)
	})
}

func (state *State) declareSystemToolProcessIcon(c ui.C, name string, group int) {
	pal := state.pal
	color := systemToolIconColor(name, group, pal)
	initial := "?"
	for _, r := range name {
		initial = strings.ToUpper(string(r))
		break
	}
	ui.Column(c).Size(20, 20).Shrink(0).Radius(4).Background(withAlpha(color, 0.88)).
		Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, initial).FontSize(metrics.FontSizeS - 1).Weight(gfx.WeightSemibold).Color(pal.onAccent)
	})
}

func (state *State) declareSystemToolCountBadge(c ui.C, count int) {
	pal := state.pal
	if count <= 0 {
		return
	}
	ui.Column(c).Height(18).Shrink(0).PadSides(5, 6, 5, 6).Radius(4).
		Background(withAlpha(pal.text, 0.10)).Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("%d", count)).FontSize(metrics.FontSizeS - 2).Color(pal.muted)
	})
}

func systemToolIconColor(name string, group int, pal *palette) gfx.Color {
	hash := 0
	for _, r := range name {
		hash = hash*31 + int(r)
	}
	choices := []gfx.Color{pal.accent, pal.success, pal.warning, pal.danger, withAlpha(pal.accent, 0.7)}
	if group > 0 {
		choices = []gfx.Color{pal.muted, pal.faint}
	}
	if hash < 0 {
		hash = -hash
	}
	return choices[hash%len(choices)]
}

func (state *State) declareSystemToolConnections(c ui.C) {
	m := state.messages
	tools := &state.systemTools
	state.declareSystemToolToolbar(c, len(tools.connectionRows), m.SystemToolsConnectionCountFmt, tools.connectionError, false)
	if len(tools.connectionRows) == 0 {
		if tools.jobRunning {
			state.declareSystemToolsEmpty(c, iconRefresh, m.SystemToolsLoading)
		} else {
			state.declareSystemToolsEmpty(c, iconGlobe, m.SystemToolsNoConnections)
		}
		return
	}
	if tools.connectionList.Selected() != tools.selectedConnection {
		tools.connectionList.Select(tools.selectedConnection)
	}
	table := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Border(1, withAlpha(state.pal.line, 0.8)).Radius(radius.control).Clip()
	table.Children(func() {
		ui.Row(c).Height(36).Shrink(0).FillWidth().Gap(0).Items(ui.Center).
			Background(state.pal.surfaceSoft).PadSides(0, 16, 0, 12).Children(func() {
			state.declareSystemToolHeaderCell(c, m.SystemToolsName, 0)
			state.declareSystemToolHeaderCell(c, m.SystemToolsPID, systemToolConnectionPID)
			state.declareSystemToolHeaderCell(c, m.SystemToolsProtocol, systemToolProtoWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsLocal, systemToolAddrWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsRemote, systemToolAddrWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsState, systemToolStateWidth)
		})
		list := ui.List(c, &tools.connectionList, len(tools.connectionRows), state.declareSystemToolConnectionRow).
			Grow(1).Shrink(1).MinHeight(0).FillWidth()
		list.AlwaysScrollbars().ScrollbarSize(catalogBarGutter).Label(m.SystemToolsConnections)
	})
}

func (state *State) declareSystemToolConnectionRow(item ui.ListRow) {
	index := item.Index
	c := item.C
	tools := &state.systemTools
	if index < 0 || index >= len(tools.connectionRows) {
		return
	}
	row := tools.connectionRows[index]
	pal := state.pal
	selected := tools.connectionPicked && index == tools.selectedConnection
	background := pal.surface
	if selected {
		background = pal.surfaceHot
	}
	connection := row.connection
	name := row.name
	if name == "" {
		name = "—"
	}
	line := item.Element.Height(systemToolsRowHeight).FillWidth().Gap(0).Items(ui.Center).Background(background).
		PadSides(0, 16, 0, 12).
		HitWith(hitSystemToolsConnectionRow.At(index), name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected})
	line.Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
			state.declareSystemToolProcessIcon(c, name, -1)
			ui.Text(c, name).FontSize(metrics.FontSizeS + 1).Color(pal.text).Ellipsis().Grow(1).MinWidth(0)
		})
		state.declareSystemToolCell(c, fmt.Sprintf("%d", connection.PID), systemToolConnectionPID, true, pal.muted)
		state.declareSystemToolCell(c, connection.Protocol, systemToolProtoWidth, false, pal.muted)
		state.declareSystemToolCell(c, formatSystemEndpoint(connection.Local, connection.LocalPort), systemToolAddrWidth, false, pal.muted)
		state.declareSystemToolCell(c, formatSystemEndpoint(connection.Remote, connection.RemotePort), systemToolAddrWidth, false, pal.muted)
		state.declareSystemToolCell(c, connection.State, systemToolStateWidth, false, connectionStateColor(connection, pal))
	})
}

func (state *State) declareSystemToolServices(c ui.C) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	query := strings.TrimSpace(tools.serviceQuery.Text())
	if query != tools.serviceQueryShown {
		tools.serviceQueryShown = query
		tools.servicePicked = false
		tools.selectedService = 0
	}
	rows := state.buildSystemToolServiceRows()
	tools.serviceRows = rows
	ui.Row(c).Height(34).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		text := fmt.Sprintf(m.SystemToolsServiceCountFmt, len(rows))
		if tools.serviceActionErr != "" {
			ui.Text(c, tools.serviceActionErr).FontSize(metrics.FontSizeS).Color(pal.danger).Ellipsis().Grow(1)
		} else if tools.serviceBusy != "" {
			ui.Text(c, fmt.Sprintf("%s %s…", m.SystemToolsLoading, tools.serviceBusy)).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis().Grow(1)
		} else {
			ui.Text(c, text).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis().Grow(1)
		}
		state.declareSystemToolChip(c, hitSystemToolsServiceAll, m.SystemToolsAll, tools.serviceFilter == systemToolAllServices)
		state.declareSystemToolChip(c, hitSystemToolsServiceRunning, m.SystemToolsRunning, tools.serviceFilter == systemToolRunningServices)
		state.declareSystemToolChip(c, hitSystemToolsServiceStopped, m.SystemToolsStopped, tools.serviceFilter == systemToolStoppedServices)
	})
	ui.Slot(c).Height(8).Shrink(0)
	if len(rows) == 0 {
		if tools.jobRunning {
			state.declareSystemToolsEmpty(c, iconRefresh, m.SystemToolsLoading)
		} else {
			state.declareSystemToolsEmpty(c, iconSettings, m.SystemToolsNoServices)
		}
		return
	}
	if tools.serviceList.Selected() != tools.selectedService {
		tools.serviceList.Select(tools.selectedService)
	}
	table := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Border(1, withAlpha(pal.line, 0.8)).Radius(radius.control).Clip()
	table.Children(func() {
		ui.Row(c).Height(36).Shrink(0).FillWidth().Gap(0).Items(ui.Center).
			Background(pal.surfaceSoft).PadSides(0, 16, 0, 12).Children(func() {
			state.declareSystemToolHeaderCell(c, m.SystemToolsName, 0)
			state.declareSystemToolHeaderCell(c, m.SystemToolsState, systemToolServiceStateWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsStartType, systemToolServiceStartWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsPID, systemToolPIDWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsAccount, systemToolServiceAccountWidth)
		})
		ui.List(c, &tools.serviceList, len(rows), state.declareSystemToolServiceRow).
			Grow(1).Shrink(1).MinHeight(0).FillWidth().
			AlwaysScrollbars().ScrollbarSize(catalogBarGutter).Label(m.SystemToolsServices)
	})
	if service, ok := state.selectedSystemToolService(); ok {
		state.declareSystemToolServiceDetails(c, service)
	}
}

func (state *State) declareSystemToolServiceRow(item ui.ListRow) {
	index := item.Index
	c := item.C
	tools := &state.systemTools
	rows := tools.serviceRows
	if index < 0 || index >= len(rows) {
		return
	}
	service := rows[index]
	pal := state.pal
	selected := tools.servicePicked && index == tools.selectedService
	background := pal.surface
	if selected {
		background = pal.surfaceHot
	}
	line := item.Element.Height(systemToolsRowHeight).FillWidth().Gap(0).Items(ui.Center).Background(background).
		PadSides(0, 16, 0, 12).
		HitWith(hitSystemToolsServiceRow.At(index), service.DisplayName, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected})
	line.Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
			state.declareSystemToolServiceDot(c, service)
			ui.Text(c, service.DisplayName).FontSize(metrics.FontSizeS + 1).Color(pal.text).Ellipsis().Grow(1).MinWidth(0)
		})
		state.declareSystemToolCell(c, state.systemToolServiceStatus(service), systemToolServiceStateWidth, false, serviceStatusColor(service, pal))
		state.declareSystemToolCell(c, state.systemToolServiceStartType(service), systemToolServiceStartWidth, false, pal.muted)
		state.declareSystemToolCell(c, fmt.Sprintf("%d", service.PID), systemToolPIDWidth, true, pal.muted)
		state.declareSystemToolCell(c, service.Account, systemToolServiceAccountWidth, false, pal.muted)
	})
}

func (state *State) declareSystemToolServiceDot(c ui.C, service systemtools.Service) {
	ui.Slot(c).Width(8).Height(8).Shrink(0).Radius(4).Background(serviceStatusColor(service, state.pal))
}

func (state *State) declareSystemToolServiceDetails(c ui.C, service systemtools.Service) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	running := service.StateCode == 4
	stopped := service.StateCode == 1
	ui.Column(c).Height(168).Shrink(0).FillWidth().MarginSides(0, 0, 8, 0).
		Background(pal.surface).Border(1, withAlpha(pal.line, 0.8)).Radius(radius.control).PadSides(14, 14, 10, 10).Children(func() {
		ui.Row(c).Height(26).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			state.declareSystemToolServiceDot(c, service)
			ui.Text(c, service.DisplayName).FontSize(metrics.FontSizeS + 2).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis().Grow(1)
			ui.Text(c, service.Name).FontSize(metrics.FontSizeS).Color(pal.muted).Shrink(0)
		})
		state.declareSystemToolDetailRowLeft(c, m.SystemToolsState, state.systemToolServiceStatus(service)+" · "+state.systemToolServiceStartType(service))
		if service.Account != "" {
			state.declareSystemToolDetailRowLeft(c, m.SystemToolsAccount, service.Account)
		}
		if service.BinaryPath != "" {
			state.declareSystemToolDetailRowLeft(c, m.SystemToolsPath, service.BinaryPath)
		}
		if service.Description != "" {
			state.declareSystemToolDetailRowLeft(c, m.SystemToolsServiceDescription, service.Description)
		}
		ui.Slot(c).Grow(1).MinHeight(2)
		ui.Row(c).Height(28).Shrink(0).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			startWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsStart, false)
			state.declareButtonSized(c, hitSystemToolsServiceStart, m.SystemToolsStart, 0, false, true, stopped && tools.serviceBusy == "", toolbarFont, false).Size(startWidth, 26)
			stopWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsStop, false)
			state.declareButtonSized(c, hitSystemToolsServiceStop, m.SystemToolsStop, 0, false, true, running && tools.serviceBusy == "", toolbarFont, false).Size(stopWidth, 26)
			restartWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsRestart, false)
			state.declareButtonSized(c, hitSystemToolsServiceRestart, m.SystemToolsRestart, 0, false, true, running && tools.serviceBusy == "", toolbarFont, false).Size(restartWidth, 26)
			ui.Slot(c).Grow(1)
			autoWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsSetAutomatic, false)
			state.declareButtonSized(c, hitSystemToolsServiceAuto, m.SystemToolsSetAutomatic, 0, false, false, tools.serviceBusy == "", toolbarFont, false).Size(autoWidth, 26)
			manualWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsSetManual, false)
			state.declareButtonSized(c, hitSystemToolsServiceManual, m.SystemToolsSetManual, 0, false, false, tools.serviceBusy == "", toolbarFont, false).Size(manualWidth, 26)
			disableWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsDisable, false)
			state.declareButtonSized(c, hitSystemToolsServiceDisabled, m.SystemToolsDisable, 0, false, true, tools.serviceBusy == "", toolbarFont, false).Size(disableWidth, 26)
		})
	})
}

func (state *State) systemToolServiceStatus(service systemtools.Service) string {
	switch service.StateCode {
	case 1:
		return state.messages.SystemToolsStopped
	case 2, 3, 5, 6:
		return state.messages.SystemToolsLoading
	case 4:
		return state.messages.SystemToolsRunning
	case 7:
		return "Paused"
	}
	return service.Status
}

func (state *State) systemToolServiceStartType(service systemtools.Service) string {
	switch service.StartCode {
	case 2:
		if strings.Contains(service.StartType, "Delayed") {
			return state.messages.SystemToolsStartDelayed
		}
		return state.messages.SystemToolsStartAutomatic
	case 3:
		return state.messages.SystemToolsStartManual
	case 4:
		return state.messages.SystemToolsStartDisabled
	}
	return service.StartType
}

func serviceStatusColor(service systemtools.Service, pal *palette) gfx.Color {
	switch service.StateCode {
	case 4:
		return pal.success
	case 2, 3, 5, 6:
		return pal.warning
	case 1:
		return pal.faint
	}
	return pal.muted
}

func (state *State) declareSystemToolStartup(c ui.C) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	query := strings.TrimSpace(tools.startupQuery.Text())
	if query != tools.startupQueryShown {
		tools.startupQueryShown = query
		tools.startupRows = buildSystemToolStartupRows(tools.startupItems, query, tools.startupFilter)
		tools.startupPicked = false
		tools.selectedStartup = 0
	}
	ui.Row(c).Height(34).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		text := fmt.Sprintf(m.SystemToolsStartupCountFmt, len(tools.startupRows))
		if tools.startupActionErr != "" {
			ui.Text(c, tools.startupActionErr).FontSize(metrics.FontSizeS).Color(pal.danger).Ellipsis().Grow(1)
		} else {
			ui.Text(c, text).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis().Grow(1)
		}
		state.declareSystemToolChip(c, hitSystemToolsStartupAll, m.SystemToolsAll, tools.startupFilter == systemToolAllStartup)
		state.declareSystemToolChip(c, hitSystemToolsStartupRegistry, m.SystemToolsRegistry, tools.startupFilter == systemToolRegistryStartup)
		state.declareSystemToolChip(c, hitSystemToolsStartupFolder, m.SystemToolsStartupFolder, tools.startupFilter == systemToolFolderStartup)
		width := toolbarButtonWidth(c.Canvas(), m.SystemToolsOpenStartupFolder, false)
		state.declareButtonSized(c, hitSystemToolsStartupOpenDir, m.SystemToolsOpenStartupFolder, 0, false, false, true, toolbarFont, false).Size(width, 26)
	})
	ui.Slot(c).Height(8).Shrink(0)
	if len(tools.startupRows) == 0 {
		if tools.jobRunning {
			state.declareSystemToolsEmpty(c, iconRefresh, m.SystemToolsLoading)
		} else {
			state.declareSystemToolsEmpty(c, iconPlay, m.SystemToolsNoStartup)
		}
		return
	}
	if tools.startupList.Selected() != tools.selectedStartup {
		tools.startupList.Select(tools.selectedStartup)
	}
	table := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Border(1, withAlpha(pal.line, 0.8)).Radius(radius.control).Clip()
	table.Children(func() {
		ui.Row(c).Height(36).Shrink(0).FillWidth().Gap(0).Items(ui.Center).
			Background(pal.surfaceSoft).PadSides(0, 16, 0, 12).Children(func() {
			state.declareSystemToolHeaderCell(c, m.SystemToolsName, 0)
			state.declareSystemToolHeaderCell(c, m.SystemToolsState, 82)
			state.declareSystemToolHeaderCell(c, m.SystemToolsKind, 112)
			state.declareSystemToolHeaderCell(c, m.SystemToolsSource, 132)
		})
		ui.List(c, &tools.startupList, len(tools.startupRows), state.declareSystemToolStartupRow).
			Grow(1).Shrink(1).MinHeight(0).FillWidth().
			AlwaysScrollbars().ScrollbarSize(catalogBarGutter).Label(m.SystemToolsStartup)
	})
	if startup, ok := state.selectedSystemToolStartup(); ok {
		state.declareSystemToolStartupDetails(c, startup)
	}
}

func (state *State) declareSystemToolStartupRow(item ui.ListRow) {
	index := item.Index
	c := item.C
	tools := &state.systemTools
	if index < 0 || index >= len(tools.startupRows) {
		return
	}
	startup := tools.startupRows[index].item
	pal := state.pal
	selected := tools.startupPicked && index == tools.selectedStartup
	background := pal.surface
	if selected {
		background = pal.surfaceHot
	}
	line := item.Element.Height(systemToolsRowHeight).FillWidth().Gap(0).Items(ui.Center).Background(background).
		PadSides(0, 16, 0, 12).
		HitWith(hitSystemToolsStartupRow.At(index), startup.Name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected})
	line.Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
			ui.Slot(c).Width(8).Height(8).Shrink(0).Radius(4).Background(systemToolStartupColor(startup, pal))
			ui.Text(c, startup.Name).FontSize(metrics.FontSizeS + 1).Color(pal.text).Ellipsis().Grow(1).MinWidth(0)
		})
		state.declareSystemToolCell(c, state.systemToolStartupEnabled(startup), 82, false, systemToolStartupColor(startup, pal))
		kind := state.messages.SystemToolsRegistry
		if startup.Kind == "folder" {
			kind = state.messages.SystemToolsStartupFolder
		}
		state.declareSystemToolCell(c, kind, 112, false, pal.muted)
		state.declareSystemToolCell(c, state.systemToolStartupSource(startup), 132, false, pal.muted)
	})
}

func (state *State) declareSystemToolStartupDetails(c ui.C, startup systemtools.StartupItem) {
	pal, m := state.pal, state.messages
	ui.Column(c).Height(150).Shrink(0).FillWidth().MarginSides(0, 0, 8, 0).
		Background(pal.surface).Border(1, withAlpha(pal.line, 0.8)).Radius(radius.control).PadSides(14, 14, 10, 10).Children(func() {
		ui.Row(c).Height(26).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Slot(c).Width(8).Height(8).Shrink(0).Radius(4).Background(systemToolStartupColor(startup, pal))
			ui.Text(c, startup.Name).FontSize(metrics.FontSizeS + 2).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis().Grow(1)
			ui.Text(c, state.systemToolStartupSource(startup)).FontSize(metrics.FontSizeS).Color(pal.muted).Shrink(0)
		})
		state.declareSystemToolDetailRowLeft(c, m.SystemToolsState, state.systemToolStartupEnabled(startup))
		state.declareSystemToolDetailRowLeft(c, m.SystemToolsCommand, startup.Command)
		if startup.Path != "" {
			state.declareSystemToolDetailRowLeft(c, m.SystemToolsPath, startup.Path)
		}
		ui.Slot(c).Grow(1).MinHeight(2)
		ui.Row(c).Height(28).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			width := toolbarButtonWidth(c.Canvas(), m.SystemToolsOpenLocation, false)
			state.declareButtonSized(c, hitSystemToolsStartupOpen, m.SystemToolsOpenLocation, 0, false, false, true, toolbarFont, false).Size(width, 26)
			ui.Slot(c).Grow(1)
			if startup.Enabled {
				disableWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsDisableStartup, false)
				state.declareButtonSized(c, hitSystemToolsStartupDisable, m.SystemToolsDisableStartup, 0, false, true, true, toolbarFont, false).Size(disableWidth, 26)
			} else {
				enableWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsEnableStartup, false)
				state.declareButtonSized(c, hitSystemToolsStartupEnable, m.SystemToolsEnableStartup, 0, false, false, true, toolbarFont, false).Size(enableWidth, 26)
			}
		})
	})
}

func (state *State) systemToolStartupEnabled(startup systemtools.StartupItem) string {
	if startup.Enabled {
		return state.messages.SystemToolsEnabled
	}
	return state.messages.SystemToolsDisabled
}

func (state *State) systemToolStartupSource(startup systemtools.StartupItem) string {
	if startup.Kind == "folder" {
		if startup.Source == "Common startup" {
			return state.messages.SystemToolsCommonStartup
		}
		return state.messages.SystemToolsStartupFolder
	}
	return startup.Source
}

func systemToolStartupColor(startup systemtools.StartupItem, pal *palette) gfx.Color {
	if startup.Enabled {
		return pal.success
	}
	return pal.faint
}

func (state *State) declareSystemToolMemory(c ui.C) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	if tools.memoryError != "" {
		ui.Text(c, fmt.Sprintf(m.SystemToolsFailed+": %s", tools.memoryError)).
			FontSize(metrics.FontSizeS).Color(pal.danger).MarginSides(8, 0, 8, 0)
		return
	}
	info := tools.memory
	if info.Visible == 0 {
		state.declareSystemToolsEmpty(c, iconGauge, m.SystemToolsLoading)
		return
	}
	ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Text(c, m.SystemToolsMemorySummary).FontSize(metrics.FontSizeS).Color(pal.muted).
			Height(24).Shrink(0).Ellipsis()
		state.declareSystemToolMemorySummary(c, info)
		ui.Slot(c).Height(10).Shrink(0)

		usedPercent, availablePercent := float64(0), float64(0)
		if info.Visible > 0 {
			usedPercent = float64(info.Used) / float64(info.Visible) * 100
			availablePercent = float64(info.Available) / float64(info.Visible) * 100
		}
		ui.Row(c).Height(76).Shrink(0).FillWidth().Gap(10).Children(func() {
			state.declareSystemToolMemoryStat(c, m.SystemToolsMemoryInUse,
				formatSystemToolBytes(info.Used), fmt.Sprintf("%.0f%%", usedPercent), pal.warning)
			state.declareSystemToolMemoryStat(c, m.SystemToolsMemoryAvailable,
				formatSystemToolBytes(info.Available), fmt.Sprintf("%.0f%%", availablePercent), pal.success)
			state.declareSystemToolMemoryStat(c, m.SystemToolsMemoryCommitted,
				formatSystemToolBytes(info.Committed),
				fmt.Sprintf("%s %s", m.SystemToolsMemoryLimit, formatSystemToolBytes(info.CommitLimit)), pal.accent)
			state.declareSystemToolMemoryStat(c, m.SystemToolsMemoryCached,
				formatSystemToolBytes(info.Cached), m.SystemToolsMemoryPagedPool+" "+
					formatSystemToolBytes(info.PagedPool), withAlpha(pal.accent, 0.62))
		})
		ui.Slot(c).Height(10).Shrink(0)

		ui.Row(c).Height(72).Shrink(0).FillWidth().Gap(16).PadSides(14, 14, 10, 10).
			Background(pal.surface).Border(1, withAlpha(pal.line, 0.7)).Radius(radius.control).
			Items(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, m.SystemToolsMemoryGPUReserved).FontSize(metrics.FontSizeS).Color(pal.muted).Shrink(0)
				ui.Row(c).Height(28).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
					ui.Text(c, formatSystemToolBytes(info.GPUReserved)).FontSize(20).
						Weight(gfx.WeightSemibold).Color(pal.accent).Shrink(0)
					ui.Text(c, info.GPUName).FontSize(metrics.FontSizeS).Color(pal.text).Ellipsis().Shrink(1)
				})
			})
			ui.Column(c).Width(220).Shrink(0).Children(func() {
				ui.Text(c, fmt.Sprintf("%s %s", m.SystemToolsMemoryOtherReserved,
					formatSystemToolBytes(info.OtherReserved))).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis()
				ui.Text(c, m.SystemToolsMemoryReservedNote).FontSize(metrics.FontSizeS - 1).
					Color(pal.faint).Ellipsis()
			})
			if info.NonPagedPool > 0 {
				ui.Column(c).Width(190).Shrink(0).Children(func() {
					ui.Text(c, m.SystemToolsMemoryNonPagedPool).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis()
					ui.Text(c, formatSystemToolBytes(info.NonPagedPool)).FontSize(metrics.FontSizeS + 1).
						Color(pal.text).Ellipsis()
				})
			}
		})
		ui.Slot(c).Height(12).Shrink(0)
		state.declareSystemToolMemoryModules(c, info)
	})
}

func (state *State) declareSystemToolMemorySummary(c ui.C, info systemtools.MemoryDetails) {
	pal, m := state.pal, state.messages
	ui.Column(c).Height(132).Shrink(0).FillWidth().PadSides(16, 16, 12, 12).
		Background(pal.surface).Border(1, withAlpha(pal.line, 0.7)).Radius(radius.control).Children(func() {
		ui.Row(c).Height(32).Shrink(0).FillWidth().Gap(8).Items(ui.End).Children(func() {
			ui.Text(c, m.SystemToolsMemoryPhysical).FontSize(metrics.FontSizeS).Color(pal.muted).Shrink(0)
			ui.Text(c, formatSystemToolBytes(info.Installed)).FontSize(23).Weight(gfx.WeightSemibold).
				Color(pal.text).Shrink(0)
			ui.Slot(c).Grow(1).MinWidth(12)
			ui.Text(c, m.SystemToolsMemoryUsable).FontSize(metrics.FontSizeS).Color(pal.muted).Shrink(0)
			ui.Text(c, formatSystemToolBytes(info.Visible)).FontSize(17).Weight(gfx.WeightSemibold).
				Color(pal.text).Shrink(0)
		})
		modules := len(info.Modules)
		detail := info.Type
		if info.Speed > 0 {
			detail += fmt.Sprintf(" · %d MT/s", info.Speed)
		}
		if modules > 0 {
			detail += fmt.Sprintf(" · %d × %s", modules, formatSystemToolBytes(info.Modules[0].Capacity))
			detail += " · " + state.systemToolMemoryFormFactorName(info.FormFactor)
			detail += " · " + fmt.Sprintf(m.SystemToolsMemoryChannelsFmt, modules)
		}
		ui.Row(c).Height(20).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, detail).FontSize(metrics.FontSizeS).Color(pal.muted).Grow(1).MinWidth(0).Ellipsis()
			ui.Text(c, fmt.Sprintf("%s %s", m.SystemToolsMemoryGPUReserved,
				formatSystemToolBytes(info.GPUReserved))).FontSize(metrics.FontSizeS).Color(pal.accent).Shrink(0)
		})
		ui.Slot(c).Height(12).Shrink(0)
		ui.Slot(c).Height(12).Shrink(0).FillWidth().Draw(func(d *ui.DrawContext) {
			paintSystemToolMemoryBar(d, info, pal)
		})
		ui.Row(c).Height(24).Shrink(0).FillWidth().Gap(18).Items(ui.Center).Children(func() {
			state.declareSystemToolMemoryLegend(c, m.SystemToolsMemoryInUse,
				formatSystemToolBytes(info.Used), pal.warning)
			state.declareSystemToolMemoryLegend(c, m.SystemToolsMemoryAvailable,
				formatSystemToolBytes(info.Available), withAlpha(pal.text, 0.16))
			if info.GPUReserved > 0 {
				state.declareSystemToolMemoryLegend(c, m.SystemToolsMemoryGPUReserved,
					formatSystemToolBytes(info.GPUReserved), pal.accent)
			}
			if info.OtherReserved > 0 {
				state.declareSystemToolMemoryLegend(c, m.SystemToolsMemoryOtherReserved,
					formatSystemToolBytes(info.OtherReserved), pal.faint)
			}
			ui.Slot(c).Grow(1)
		})
	})
}

func (state *State) declareSystemToolMemoryLegend(c ui.C, label, value string, tint gfx.Color) {
	ui.Row(c).Gap(6).Shrink(0).Items(ui.Center).Children(func() {
		ui.Slot(c).Size(7, 7).Shrink(0).Draw(func(d *ui.DrawContext) {
			d.Canvas.Rounded(d.Rect, 3.5, tint)
		})
		ui.Text(c, label).FontSize(metrics.FontSizeS - 1).Color(state.pal.muted).Shrink(0)
		ui.Text(c, value).FontSize(metrics.FontSizeS - 1).Color(state.pal.text).Shrink(0)
	})
}

func paintSystemToolMemoryBar(d *ui.DrawContext, info systemtools.MemoryDetails, pal *palette) {
	area := d.Rect
	if area.Width < 8 || area.Height < 4 {
		return
	}
	d.Canvas.Rounded(area, 6, withAlpha(pal.text, 0.06))
	total := info.Installed
	if total == 0 {
		total = info.Visible
	}
	if total == 0 {
		return
	}
	type segment struct {
		value uint64
		tint  gfx.Color
	}
	segments := []segment{
		{info.Used, pal.warning},
		{info.Available, withAlpha(pal.text, 0.16)},
		{info.GPUReserved, pal.accent},
		{info.OtherReserved, pal.faint},
	}
	x := float32(0)
	for _, segment := range segments {
		width := float32(float64(segment.value) / float64(total) * float64(area.Width))
		if segment.value == 0 || width < 1 {
			continue
		}
		if x+width > area.Width {
			width = area.Width - x
		}
		rect := gfx.Rect{X: area.X + x, Y: area.Y, Width: width, Height: area.Height}
		radius := min(float32(6), width/2)
		d.Canvas.Rounded(rect, radius, segment.tint)
		x += width
	}
}

func (state *State) declareSystemToolMemoryStat(c ui.C, title, value, subtitle string, tint gfx.Color) {
	pal := state.pal
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Height(76).PadSides(14, 14, 10, 10).
		Background(pal.surface).Border(1, withAlpha(pal.line, 0.7)).Radius(radius.control).Children(func() {
		ui.Row(c).Height(18).Shrink(0).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Slot(c).Size(7, 7).Shrink(0).Draw(func(d *ui.DrawContext) {
				d.Canvas.Rounded(d.Rect, 3.5, tint)
			})
			ui.Text(c, title).FontSize(metrics.FontSizeS).Color(pal.muted).Grow(1).Ellipsis()
		})
		ui.Row(c).Height(28).Shrink(0).FillWidth().Gap(8).Items(ui.End).Children(func() {
			ui.Text(c, value).FontSize(20).Weight(gfx.WeightSemibold).Color(pal.text).Shrink(1).Ellipsis()
			ui.Text(c, subtitle).FontSize(metrics.FontSizeS - 1).Color(pal.faint).Shrink(1).Ellipsis()
		})
	})
}

func (state *State) declareSystemToolMemoryModules(c ui.C, info systemtools.MemoryDetails) {
	pal, m := state.pal, state.messages
	ui.Row(c).Height(26).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, m.SystemToolsMemoryModuleTable).FontSize(metrics.FontSizeS + 1).
			Weight(gfx.WeightSemibold).Color(pal.text).Shrink(0)
		ui.Text(c, fmt.Sprintf("%d", len(info.Modules))).FontSize(metrics.FontSizeS).Color(pal.muted).Shrink(0)
		ui.Slot(c).Grow(1)
		ui.Text(c, fmt.Sprintf(m.SystemToolsMemoryChannelsFmt, len(info.Modules))).FontSize(metrics.FontSizeS).
			Color(pal.faint).Shrink(0)
	})
	if len(info.Modules) == 0 {
		state.declareSystemToolsEmpty(c, iconGauge, m.SystemToolsMemoryNoDetails)
		return
	}
	const (
		channelWidth      = float32(188)
		capacityWidth     = float32(94)
		typeWidth         = float32(82)
		speedWidth        = float32(96)
		manufacturerWidth = float32(146)
	)
	table := ui.Column(c).Shrink(0).FillWidth().Border(1, withAlpha(pal.line, 0.8)).
		Radius(radius.control).Clip()
	table.Children(func() {
		ui.Row(c).Height(30).Shrink(0).FillWidth().Gap(0).Items(ui.Center).
			Background(pal.surfaceSoft).PadSides(0, 12, 0, 8).Children(func() {
			ui.Text(c, m.SystemToolsMemoryChannel).Width(channelWidth).FontSize(metrics.FontSizeS - 1).
				Color(pal.muted).Ellipsis()
			ui.Text(c, m.SystemToolsMemoryCapacity).Width(capacityWidth).FontSize(metrics.FontSizeS - 1).
				Color(pal.muted).Ellipsis()
			ui.Text(c, m.SystemToolsMemoryType).Width(typeWidth).FontSize(metrics.FontSizeS - 1).
				Color(pal.muted).Ellipsis()
			ui.Text(c, m.SystemToolsMemorySpeed).Width(speedWidth).FontSize(metrics.FontSizeS - 1).
				Color(pal.muted).Ellipsis()
			ui.Text(c, m.SystemToolsMemoryManufacturer).Width(manufacturerWidth).FontSize(metrics.FontSizeS - 1).
				Color(pal.muted).Ellipsis()
			ui.Text(c, m.SystemToolsMemoryPartNumber).Grow(1).FontSize(metrics.FontSizeS - 1).
				Color(pal.muted).Ellipsis()
		})
		for _, module := range info.Modules {
			module := module
			ui.Row(c).Height(30).Shrink(0).FillWidth().Gap(0).Items(ui.Center).
				Background(pal.surface).PadSides(0, 12, 0, 8).Children(func() {
				channel := strings.TrimSpace(module.Bank)
				if channel == "" {
					channel = strings.TrimSpace(module.Locator)
				}
				ui.Text(c, channel).Width(channelWidth).FontSize(metrics.FontSizeS).
					Color(pal.text).Ellipsis()
				ui.Text(c, formatSystemToolBytes(module.Capacity)).Width(capacityWidth).
					FontSize(metrics.FontSizeS).Color(pal.text).Ellipsis()
				ui.Text(c, module.Type).Width(typeWidth).FontSize(metrics.FontSizeS).Color(pal.text).Ellipsis()
				speed := "—"
				if module.ConfiguredSpeed > 0 {
					speed = fmt.Sprintf("%d MT/s", module.ConfiguredSpeed)
				}
				ui.Text(c, speed).Width(speedWidth).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis()
				ui.Text(c, module.Manufacturer).Width(manufacturerWidth).FontSize(metrics.FontSizeS).
					Color(pal.text).Ellipsis()
				ui.Text(c, module.PartNumber).Grow(1).FontSize(metrics.FontSizeS).Color(pal.faint).Ellipsis()
			})
			ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(withAlpha(pal.line, 0.45))
		}
	})
}

func (state *State) systemToolMemoryFormFactorName(formFactor string) string {
	m := state.messages
	switch formFactor {
	case "dimm":
		return m.SystemToolsMemoryDIMM
	case "sodimm":
		return m.SystemToolsMemorySODIMM
	}
	return m.SystemToolsMemoryOnboard
}

func (state *State) declareSystemToolHistory(c ui.C) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	since := time.Now().Add(-tools.historyRange.duration())
	samples := perfhistory.Samples(since)
	if len(samples) < 2 {
		state.declareSystemToolsEmpty(c, iconClock, m.SystemToolsHistoryEmpty)
		return
	}
	ui.Row(c).Height(34).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, m.SystemToolsHistorySummary).FontSize(metrics.FontSizeS).Color(pal.muted).Grow(1).Ellipsis()
		state.declareSystemToolChip(c, hitSystemToolsHistory5, m.SystemToolsRangeFiveMinutes, tools.historyRange == systemToolHistoryFiveMinutes)
		state.declareSystemToolChip(c, hitSystemToolsHistoryHour, m.SystemToolsRangeHour, tools.historyRange == systemToolHistoryHour)
		state.declareSystemToolChip(c, hitSystemToolsHistoryDay, m.SystemToolsRangeDay, tools.historyRange == systemToolHistoryDay)
		state.declareSystemToolChip(c, hitSystemToolsHistoryWeek, m.SystemToolsRangeWeek, tools.historyRange == systemToolHistoryWeek)
	})
	ui.Row(c).Height(22).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(m.SystemToolsHistorySamplesFmt, len(samples))).FontSize(metrics.FontSizeS - 1).Color(pal.faint).Shrink(0)
		ui.Text(c, m.SystemToolsHistoryNote).FontSize(metrics.FontSizeS - 1).Color(pal.faint).Ellipsis().Grow(1)
	})
	ui.Slot(c).Height(6).Shrink(0)
	if len(samples) < 2 {
		state.declareSystemToolsEmpty(c, iconClock, m.SystemToolsHistoryEmpty)
		return
	}
	value := func(sample perfhistory.Sample, metric int) float64 {
		switch metric {
		case 0:
			return sample.CPU
		case 1:
			return float64(sample.Memory)
		case 2:
			return sample.Disk
		}
		return sample.Network
	}
	format := func(value float64, metric int) string {
		switch metric {
		case 0:
			return formatSystemToolPercent(value)
		case 1:
			return formatSystemToolBytes(uint64(value))
		}
		return formatSystemToolRate(value)
	}
	rangeLayout := "15:04"
	if tools.historyRange == systemToolHistoryDay || tools.historyRange == systemToolHistoryWeek {
		rangeLayout = "01-02 15:04"
	}
	cards := []struct {
		title string
		tint  gfx.Color
		scale float64
	}{
		{title: m.SystemToolsCPU, tint: pal.accent, scale: 100},
		{title: m.SystemToolsMemory, tint: pal.warning, scale: 0},
		{title: m.SystemToolsDisk, tint: pal.success, scale: 0},
		{title: m.SystemToolsNetwork, tint: withAlpha(pal.accent, 0.62), scale: 0},
	}
	grid := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Gap(10)
	grid.Children(func() {
		for row := 0; row < 2; row++ {
			ui.Row(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Gap(10).Children(func() {
				for column := 0; column < 2; column++ {
					index := row*2 + column
					card := cards[index]
					state.declareSystemToolHistoryCard(c, card.title, samples, value, format, index, card.scale, card.tint, rangeLayout)
				}
			})
		}
	})
}

func (state *State) declareSystemToolHistoryCard(c ui.C, title string, samples []perfhistory.Sample, value func(perfhistory.Sample, int) float64, format func(float64, int) string, metric int, fixedScale float64, tint gfx.Color, timeLayout string) {
	pal, m := state.pal, state.messages
	latest := value(samples[len(samples)-1], metric)
	peak, total := 0.0, 0.0
	values := make([]float64, len(samples))
	for index, sample := range samples {
		values[index] = value(sample, metric)
		peak = math.Max(peak, values[index])
		total += values[index]
	}
	average := total / float64(len(samples))
	scale := fixedScale
	if scale == 0 {
		scale = math.Max(peak*1.15, 1)
	}
	series := downsampleSystemToolHistory(values, 360)
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).MinHeight(0).PadSides(12, 12, 8, 8).
		Background(pal.surface).Border(1, withAlpha(pal.line, 0.7)).Radius(radius.control).Children(func() {
		ui.Row(c).Height(20).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(metrics.FontSizeS).Weight(gfx.WeightSemibold).Color(pal.text).Shrink(0)
			ui.Slot(c).Grow(1)
			ui.Text(c, m.SystemToolsCurrent+" "+format(latest, metric)).FontSize(metrics.FontSizeS).Color(tint).Shrink(0)
		})
		ui.Row(c).Height(18).Shrink(0).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("%s %s", m.SystemToolsAverage, format(average, metric))).FontSize(metrics.FontSizeS - 1).Color(pal.muted).Shrink(0)
			ui.Text(c, fmt.Sprintf("%s %s", m.SystemToolsPeak, format(peak, metric))).FontSize(metrics.FontSizeS - 1).Color(pal.faint).Shrink(0)
		})
		ui.Slot(c).Grow(1).Shrink(1).MinHeight(20).FillWidth().Draw(func(d *ui.DrawContext) {
			paintSystemToolHistoryChart(d, series, scale, tint)
		})
		ui.Row(c).Height(16).Shrink(0).FillWidth().Gap(4).Items(ui.Center).Children(func() {
			ui.Text(c, samples[0].At.Local().Format(timeLayout)).FontSize(metrics.FontSizeS - 2).Color(pal.faint).Shrink(0)
			ui.Slot(c).Grow(1)
			ui.Text(c, samples[len(samples)-1].At.Local().Format(timeLayout)).FontSize(metrics.FontSizeS - 2).Color(pal.faint).Shrink(0)
		})
	})
}

func downsampleSystemToolHistory(values []float64, limit int) []float64 {
	if len(values) <= limit {
		return values
	}
	buckets := (len(values) + limit - 1) / limit
	out := make([]float64, 0, limit)
	for start := 0; start < len(values); start += buckets {
		end := min(len(values), start+buckets)
		sum := 0.0
		for _, value := range values[start:end] {
			sum += value
		}
		out = append(out, sum/float64(end-start))
	}
	return out
}

func paintSystemToolHistoryChart(d *ui.DrawContext, values []float64, scale float64, tint gfx.Color) {
	area := d.Rect
	if area.Width < 8 || area.Height < 8 || len(values) < 2 || scale <= 0 {
		return
	}
	for _, fraction := range []float32{0.25, 0.5, 0.75} {
		y := area.Height * fraction
		d.Canvas.Fill(gfx.Rect{X: area.X, Y: area.Y + y, Width: area.Width, Height: 1},
			withAlpha(tint, 0.08))
	}
	builder := d.Canvas.PathBuilder()
	step := area.Width / float32(len(values)-1)
	for index, value := range values {
		x := step * float32(index)
		ratio := math.Min(1, math.Max(0, value/scale))
		y := area.Height - area.Height*float32(ratio)
		if index == 0 {
			builder.MoveTo(x, y)
			continue
		}
		builder.LineTo(x, y)
	}
	d.Canvas.DrawPath(builder.Path(area.Width, area.Height), area, gfx.PathStyle{
		Stroke: withAlpha(tint, 0.95), StrokeWidth: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	})
}

func (state *State) declareSystemToolDetailRowLeft(c ui.C, label, value string) {
	ui.Row(c).Height(26).Shrink(0).FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Text(c, label).Width(72).Shrink(0).FontSize(metrics.FontSizeS).Color(state.pal.muted).Ellipsis()
		ui.Text(c, value).FontSize(metrics.FontSizeS).Color(state.pal.text).Ellipsis().Grow(1).MinWidth(0)
	})
}

func (state *State) declareSystemToolFileLocks(c ui.C) {
	pal, m := state.pal, state.messages
	tools := &state.systemTools
	dropping := tools.drop.Over()
	border, background := pal.line, pal.surface
	if dropping {
		border, background = pal.accent, pal.surfaceHot
	}
	zone := ui.Column(c).Height(86).Shrink(0).FillWidth().MarginSides(0, 0, 10, 0).
		Border(1, border).Background(background).Radius(radius.control).Items(ui.Center).Justify(ui.Center).
		DropFiles(&tools.drop).
		Hit(hitSystemToolsChooseFile, m.SystemToolsChooseFile)
	zone.Children(func() {
		ui.Icon(c, lucideIcons[iconFolderOpen]).Size(20, 20).Color(pal.muted)
		ui.Text(c, m.SystemToolsDrop).FontSize(metrics.FontSizeM).Weight(gfx.WeightSemibold).Color(pal.text).MarginSides(8, 0, 0, 0)
		ui.Text(c, m.SystemToolsDropHint).FontSize(metrics.FontSizeS).Color(pal.muted).MarginSides(4, 0, 0, 0)
	})

	if len(tools.lockPaths) > 0 {
		path := strings.Join(tools.lockPaths, "   ")
		ui.Text(c, path).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis().Height(20).Shrink(0)
	}

	if tools.lockRunning {
		state.declareSystemToolsEmpty(c, iconSearch, m.SystemToolsLoading)
		return
	}
	if tools.lockError != "" {
		ui.Text(c, fmt.Sprintf(m.SystemToolsFailed+": %s", tools.lockError)).FontSize(metrics.FontSizeS).Color(pal.danger).MarginSides(8, 0, 8, 0)
		return
	}
	if tools.lockPaths == nil {
		ui.Column(c).Grow(1).Shrink(1).MinHeight(0)
		return
	}
	report := tools.lockReport
	summary := fmt.Sprintf(m.SystemToolsLockCountFmt, report.FilesChecked, len(report.Lockers))
	ui.Text(c, summary).FontSize(metrics.FontSizeS).Color(pal.muted).MarginSides(8, 0, 4, 0).Shrink(0)
	if report.Unchecked > 0 {
		ui.Text(c, fmt.Sprintf(m.SystemToolsLockUncheckedFmt, report.Unchecked)).FontSize(metrics.FontSizeS).Color(pal.faint).MarginSides(4, 0, 8, 0).Ellipsis()
	}
	if len(report.Lockers) == 0 {
		state.declareSystemToolsEmpty(c, iconCheck, m.SystemToolsNoLocks)
		return
	}
	table := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Border(1, withAlpha(pal.line, 0.8)).Radius(radius.control).Clip()
	table.Children(func() {
		ui.Row(c).Height(36).Shrink(0).FillWidth().Gap(0).Items(ui.Center).
			Background(pal.surfaceSoft).PadSides(0, 16, 0, 12).Children(func() {
			state.declareSystemToolHeaderCell(c, m.SystemToolsLocker, 0)
			state.declareSystemToolHeaderCell(c, m.SystemToolsPID, systemToolPIDWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsKind, systemToolKindWidth)
			state.declareSystemToolHeaderCell(c, m.SystemToolsService, systemToolKindWidth)
			ui.Row(c).Width(72).Shrink(0)
		})
		ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Clip().Children(func() {
			for index := range report.Lockers {
				locker := report.Lockers[index]
				ui.Row(c).FillWidth().Height(systemToolsRowHeight).Items(ui.Center).PadSides(0, 16, 0, 12).Children(func() {
					ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
						state.declareSystemToolProcessIcon(c, locker.AppName, -1)
						ui.Text(c, locker.AppName).FontSize(metrics.FontSizeS + 1).Color(pal.text).Ellipsis().Grow(1).MinWidth(0)
					})
					state.declareSystemToolCell(c, fmt.Sprintf("%d", locker.PID), systemToolPIDWidth, true, pal.muted)
					state.declareSystemToolCell(c, locker.Kind, systemToolKindWidth, false, pal.muted)
					state.declareSystemToolCell(c, locker.Service, systemToolKindWidth, false, pal.muted)
					state.declareButtonSized(c, hitSystemToolsLockerKill.At(index), m.SystemToolsKillOne, 0, false, true, true, toolbarFont, false).
						Size(64, 24)
				})
			}
		})
	})
}

func (state *State) declareSystemToolToolbar(c ui.C, count int, countFormat, errText string, canKill bool) {
	pal, m := state.pal, state.messages
	ui.Row(c).Height(systemToolsToolbarHeight).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		text := fmt.Sprintf(countFormat, count)
		if errText != "" {
			ui.Text(c, fmt.Sprintf(m.SystemToolsFailed+": %s", errText)).FontSize(metrics.FontSizeS).Color(pal.danger).Ellipsis().Grow(1)
		} else {
			ui.Text(c, text).FontSize(metrics.FontSizeS).Color(pal.muted).Grow(1)
		}
		if state.systemTools.tab == systemToolProcesses {
			killWidth := toolbarButtonWidth(c.Canvas(), m.SystemToolsKill, false)
			state.declareButtonSized(c, hitSystemToolsKill, m.SystemToolsKill, 0, false, true, canKill, toolbarFont, false).
				Size(killWidth, toolbarHeight)
		}
	})
	ui.Slot(c).Height(6).Shrink(0)
}

func (state *State) declareSystemToolKillStrip(c ui.C) {
	pal, m := state.pal, state.messages
	process, ok := state.selectedSystemToolProcess()
	if !ok {
		return
	}
	ui.Row(c).Height(40).Shrink(0).FillWidth().Gap(8).Items(ui.Center).PadSides(8, 8, 8, 8).
		Background(pal.surfaceHot).Radius(radius.control).MarginSides(0, 0, 6, 0).Children(func() {
		label := fmt.Sprintf(m.SystemToolsKillConfirmFmt, process.Name, process.PID)
		if !state.systemTools.killTree {
			label = fmt.Sprintf(m.SystemToolsKillOneConfirmFmt, process.Name, process.PID)
		}
		ui.Text(c, label).FontSize(metrics.FontSizeS).Color(pal.danger).Ellipsis().Grow(1)
		state.declareButtonSized(c, hitSystemToolsKillConfirm, m.SystemToolsKillOne, 0, false, true, true, toolbarFont, false).Size(64, 28)
		state.declareButtonSized(c, hitSystemToolsKillCancel, m.Cancel, 0, false, false, true, toolbarFont, false).Size(64, 28)
	})
}

func (state *State) declareSystemToolsEmpty(c ui.C, icon uint8, text string) {
	pal := state.pal
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Icon(c, lucideIcons[icon]).Size(24, 24).Color(pal.faint)
		ui.Text(c, text).FontSize(metrics.FontSizeS).Color(pal.muted).MarginSides(8, 0, 0, 0)
	})
}

func (state *State) declareSystemToolSortHeader(c ui.C, label string, width float32, key systemToolProcessSort, id gfx.ID) {
	pal := state.pal
	active := state.systemTools.processSort == key
	foreground := pal.muted
	if active {
		foreground = pal.text
	}
	arrow := " ↓"
	if !state.systemTools.processSortDesc {
		arrow = " ↑"
	}
	if !active {
		arrow = ""
	}
	if width == 0 {
		ui.Row(c).Grow(1).MinWidth(0).Items(ui.Center).Justify(ui.Start).
			HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active}).Children(func() {
			ui.Text(c, label+arrow).FontSize(metrics.FontSizeS).Weight(gfx.WeightSemibold).Color(foreground).Ellipsis()
		})
		return
	}
	ui.Row(c).Width(width).Shrink(0).Items(ui.Center).Justify(ui.End).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active}).Children(func() {
		ui.Text(c, label+arrow).FontSize(metrics.FontSizeS).Weight(gfx.WeightSemibold).Color(foreground).Ellipsis()
	})
}

func (state *State) declareSystemToolHeaderCell(c ui.C, label string, width float32) {
	pal := state.pal
	if width == 0 {
		ui.Text(c, label).FontSize(metrics.FontSizeS).Weight(gfx.WeightSemibold).Color(pal.muted).Grow(1).MinWidth(0).Ellipsis()
		return
	}
	ui.Row(c).Width(width).Shrink(0).Items(ui.Center).Justify(ui.End).Children(func() {
		ui.Text(c, label).FontSize(metrics.FontSizeS).Weight(gfx.WeightSemibold).Color(pal.muted).Ellipsis()
	})
}

func (state *State) declareSystemToolAggregateCell(c ui.C, text string, width float32) {
	ui.Row(c).Width(width).Shrink(0).Items(ui.Center).Justify(ui.End).Children(func() {
		ui.Text(c, text).FontSize(metrics.FontSizeS - 1).Weight(gfx.WeightSemibold).Color(state.pal.text).Ellipsis()
	})
}

func (state *State) declareSystemToolGroupMetricCell(c ui.C, text string, width float32) {
	ui.Row(c).Width(width).Shrink(0).Items(ui.Center).Justify(ui.End).Children(func() {
		ui.Text(c, text).FontSize(metrics.FontSizeS - 1).Weight(gfx.WeightSemibold).Color(state.pal.muted).Ellipsis()
	})
}

func (state *State) declareSystemToolMetricCell(c ui.C, text string, width float32, color gfx.Color, heat bool) {
	background := gfx.Color{}
	if heat {
		background = withAlpha(state.pal.warning, 0.18)
	}
	ui.Row(c).Width(width).Height(systemToolsRowHeight - 8).Shrink(0).Radius(3).
		Background(background).Items(ui.Center).Justify(ui.End).Children(func() {
		ui.Text(c, text).FontSize(metrics.FontSizeS).Color(color).Ellipsis()
	})
}

func formatSystemToolRate(bytes float64) string {
	if bytes <= 0 {
		return "0"
	}
	return formatSystemToolBytes(uint64(bytes)) + "/s"
}

func formatSystemToolPercent(value float64) string {
	if value <= 0 {
		return "0%"
	}
	if value < 10 {
		return fmt.Sprintf("%.1f%%", value)
	}
	return fmt.Sprintf("%.0f%%", value)
}

func (state *State) declareSystemToolCell(c ui.C, text string, width float32, numeric bool, color gfx.Color) {
	align := ui.Start
	if numeric {
		align = ui.End
	}
	ui.Row(c).Width(width).Shrink(0).Items(ui.Center).Justify(align).Children(func() {
		ui.Text(c, text).FontSize(metrics.FontSizeS).Color(color).Ellipsis().Grow(1).MinWidth(0)
	})
}

func formatSystemEndpoint(address string, port uint16) string {
	if address == "" && port == 0 {
		return "—"
	}
	if address == "" {
		return fmt.Sprintf(":%d", port)
	}
	return fmt.Sprintf("%s:%d", address, port)
}

func connectionStateColor(connection systemtools.Connection, pal *palette) gfx.Color {
	switch connection.State {
	case "Established":
		return pal.success
	case "TimeWait", "CloseWait":
		return pal.faint
	case "Listen", "Bound":
		return pal.muted
	}
	return pal.muted
}

func formatSystemToolStart(ticks uint64) string {
	if ticks == 0 {
		return ""
	}
	// CreateTime is 100-nanosecond ticks since 1601. The Unix epoch is 11644473600
	// seconds later; dividing first keeps a modern timestamp inside int64.
	const ticksPerSecond = 10000000
	seconds := int64(ticks/ticksPerSecond) - 11644473600
	nanos := int64(ticks%ticksPerSecond) * 100
	return time.Unix(seconds, nanos).Local().Format("2006-01-02 15:04:05")
}

func formatSystemToolBytes(bytes uint64) string {
	if bytes == 0 {
		return "—"
	}
	const (
		kib = 1024
		mib = kib * 1024
		gib = mib * 1024
	)
	switch {
	case bytes >= gib:
		return fmt.Sprintf("%.1f GB", float64(bytes)/gib)
	case bytes >= mib:
		return fmt.Sprintf("%.1f MB", float64(bytes)/mib)
	case bytes >= kib:
		return fmt.Sprintf("%.0f KB", float64(bytes)/kib)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

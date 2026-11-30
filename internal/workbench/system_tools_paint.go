package workbench

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/systemtools"
)

const (
	systemToolPIDWidth        = float32(52)
	systemToolCPUWidth        = float32(58)
	systemToolMemoryWidth     = float32(78)
	systemToolReadWidth       = float32(88)
	systemToolWriteWidth      = float32(88)
	systemToolIOWidth         = float32(72)
	systemToolGPUWidth        = float32(48)
	systemToolThreadsWidth    = float32(48)
	systemToolKindWidth       = float32(88)
	systemToolProtoWidth      = float32(52)
	systemToolAddrWidth       = float32(148)
	systemToolStateWidth      = float32(92)
	systemToolConnectionPID   = float32(48)
	systemToolAggregateHeight = float32(22)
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
		default:
			state.declareSystemToolProcesses(c)
		}
	})
}

func (state *State) declareSystemToolsTabs(c ui.C) {
	pal, m := state.pal, state.messages
	ui.Row(c).Height(systemToolsTabHeight).Shrink(0).Gap(22).MarginSides(0, 0, 12, 0).Items(ui.Center).
		Children(func() {
			state.declareSystemToolsTab(c, hitSystemToolsTabProcesses, m.SystemToolsProcesses, systemToolProcesses)
			state.declareSystemToolsTab(c, hitSystemToolsTabFileLocks, m.SystemToolsFileLocks, systemToolFileLocks)
			state.declareSystemToolsTab(c, hitSystemToolsTabConnections, m.SystemToolsConnections, systemToolConnections)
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

//go:build !windows

package workbench

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (state *State) systemToolsPointer(gfx.PointerEvent) (gfx.EventResult, bool) {
	return gfx.EventResult{}, false
}

func (state *State) declareSystemToolProcessMenu(ui.C) {}

func (state *State) systemToolPriorityName(uint32) string { return "—" }

func (state *State) systemToolIOPriorityName(uint32) string { return "—" }

func (state *State) systemToolMemoryPriorityName(uint32) string { return "—" }

func (state *State) systemToolOnOff(on bool) string {
	if on {
		return state.messages.SystemToolsOn
	}
	return state.messages.SystemToolsOff
}

package workbench

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// newFeaturesSectionUI holds what the 新功能 page's last declaration left for its
// paint: the empty state's icon, which is painted by hand.
type newFeaturesSectionUI struct {
	draw  func(*ui.DrawContext)
	empty ui.Box
}

// declareNewFeaturesWorkspace declares the 新功能 page: one empty state that says
// what the menu is for until its first feature arrives.
func (state *State) declareNewFeaturesWorkspace(c ui.C) {
	m := state.messages
	bounds := state.catalogSectionBounds()
	view := &state.sectionBodies.newFeatures
	draw := view.draw
	view.empty = ui.Box{}
	if draw == nil {
		draw = func(d *ui.DrawContext) { state.paintNewFeaturesWorkspace(d.Canvas) }
	}
	view.draw = draw
	body := ui.Column(c).Fill().PadSides(12, 18, 0, 18)
	body.Children(func() {
		view.empty = state.reserveEmptyPage(c, bounds, m.NavNewFeaturesEmpty, m.NavNewFeaturesEmptyBody, "", gfx.ID{}, iconSparkles, false)
	})
	body.Clip().DrawOver(view.draw)
}

// paintNewFeaturesWorkspace paints the empty state's icon once the page has laid
// the region out.
func (state *State) paintNewFeaturesWorkspace(canvas *gfx.Canvas) {
	view := &state.sectionBodies.newFeatures
	state.drawReservedEmptyPage(canvas, view.empty, iconSparkles)
}

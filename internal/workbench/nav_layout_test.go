package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"motty/internal/i18n"
)

// The layout switch moves the first-level menus from the rail to the bar under
// the window bar, gives the rail's width back to the section, and moves back.
func TestSidebarLayoutSwitchMovesTheMenuToTheBar(t *testing.T) {
	state := newTestState(t, testOptions(t))
	// The bar this test measures holds the server menu too.
	state.hiddenGroupNav = 0
	state.setLanguage(i18n.Chinese)
	size := gfx.Size{Width: 1400, Height: 900}
	paint := func() *gfx.Canvas {
		canvas := &gfx.Canvas{}
		state.Paint(canvas, size)
		return canvas
	}
	if state.sidebarLayout != sidebarMenuLayoutVertical {
		t.Fatal("the window did not open on the vertical layout")
	}
	rail := panelHit(t, paint(), hitSettings)
	if rail.Bounds.X >= navigationWidth {
		t.Fatalf("the vertical Settings row is outside the rail: %+v", rail.Bounds)
	}

	state.Click(hitSidebarLayout)
	if state.sidebarLayout != sidebarMenuLayoutHorizontal {
		t.Fatal("the layout switch did not choose the horizontal bar")
	}
	canvas := paint()
	bar := panelHit(t, canvas, hitSettings)
	if bar.Bounds.Y < windowBarHeight || bar.Bounds.Y+bar.Bounds.Height > windowBarHeight+navigationBarHeight {
		t.Fatalf("the horizontal Settings button is outside the bar: %+v", bar.Bounds)
	}
	group, ok := hitByID(canvas, hitServerManagement)
	if !ok {
		t.Fatal("the horizontal bar has no 服务器管理（SSH） button")
	}
	if group.Bounds.Y < windowBarHeight {
		t.Fatalf("the bar's group button overlaps the window bar: %+v", group.Bounds)
	}
	slot := state.chrome.workspaceSlot.Rect()
	if slot.X+slot.Width > size.Width+1 {
		t.Fatalf("the workspace spills out of the window: %+v", slot)
	}
	if slot.X >= navigationWidth {
		t.Fatalf("the workspace did not take the rail's room: %+v", slot)
	}
	if slot.Y < windowBarHeight+navigationBarHeight {
		t.Fatalf("the workspace starts under the bar's buttons: %+v", slot)
	}

	state.Click(hitSidebarLayout)
	if state.sidebarLayout != sidebarMenuLayoutVertical {
		t.Fatal("the layout switch did not go back to the vertical rail")
	}
	if got := panelHit(t, paint(), hitSettings); got.Bounds.X >= navigationWidth {
		t.Fatalf("the Settings row did not come back to the rail: %+v", got.Bounds)
	}
}

// A first-level menu on the horizontal bar opens its pages as a drop-down under
// its button, with the page on show ticked, and the row opens that page.
func TestHorizontalBarGroupOpensItsPages(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.setLanguage(i18n.Chinese)
	state.setSidebarLayout(sidebarMenuLayoutHorizontal)
	size := gfx.Size{Width: 1400, Height: 900}
	paint := func() *gfx.Canvas {
		canvas := &gfx.Canvas{}
		state.Paint(canvas, size)
		return canvas
	}
	paint()
	state.Click(hitServerManagement)
	if !state.sidebarMenu.open || state.sidebarMenu.group != hitServerManagement {
		t.Fatal("the bar's group button did not open its drop-down")
	}
	paint()
	if !state.sidebarMenu.anchor.Valid() {
		t.Fatal("the open drop-down has no anchor")
	}
	anchor := state.sidebarMenu.anchor.Rect()
	if anchor.Y < windowBarHeight || anchor.Height <= 0 {
		t.Fatalf("the drop-down hangs outside the bar: %+v", anchor)
	}
	_, texts := paintedTexts(state)
	for _, page := range serverGroupPages {
		if !contains(texts, state.navPageLabel(page)) {
			t.Fatalf("%q is missing from the drop-down", state.navPageLabel(page))
		}
	}

	// Choosing a row opens its page and leaves no menu hanging over the window.
	state.Click(hitSnippets)
	if state.sidebarMenu.open {
		t.Fatal("the drop-down stayed open after choosing a page")
	}
	if state.activeSection != sectionSnippets {
		t.Fatalf("choosing 快捷命令 did not open its page: %d", state.activeSection)
	}

	// The bar's button closes the drop-down again.
	state.sidebarMenu.open = true
	state.Click(hitServerManagement)
	if state.sidebarMenu.open {
		t.Fatal("pressing the bar's group button again did not close its drop-down")
	}
}

// The chevron of a first-level menu folds its pages away without moving the page
// on show, and pressing the heading brings them back and opens the group's first
// page.
func TestVerticalGroupCollapsesWithoutMovingThePage(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.setLanguage(i18n.Chinese)
	size := gfx.Size{Width: 1400, Height: 900}
	paint := func() *gfx.Canvas {
		canvas := &gfx.Canvas{}
		state.Paint(canvas, size)
		return canvas
	}
	if state.activeSection != sectionHosts {
		t.Fatalf("the window did not open on Hosts: %d", state.activeSection)
	}
	state.Click(navGroupCollapseID(0))
	if !state.navGroupCollapsed(hitServerManagement) {
		t.Fatal("the chevron did not fold the group away")
	}
	canvas := paint()
	if _, ok := hitByID(canvas, hitHosts); ok {
		t.Fatal("a folded group still shows its pages")
	}
	if _, ok := hitByID(canvas, hitWorkspaces); ok {
		t.Fatal("a folded group still shows its second page")
	}
	if state.activeSection != sectionHosts {
		t.Fatal("folding the group moved the page on show")
	}
	state.Click(hitServerManagement)
	if state.navGroupCollapsed(hitServerManagement) {
		t.Fatal("pressing the heading did not unfold the group")
	}
	if _, ok := hitByID(paint(), hitHosts); !ok {
		t.Fatal("the unfolded group did not bring its pages back")
	}
}

// A page hidden from Settings leaves the menu in both layouts; a group whose
// every page is hidden leaves no heading and no button either.
func TestHiddenPagesLeaveBothMenuLayouts(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.setLanguage(i18n.Chinese)
	size := gfx.Size{Width: 1400, Height: 900}
	paint := func() *gfx.Canvas {
		canvas := &gfx.Canvas{}
		state.Paint(canvas, size)
		return canvas
	}
	state.hiddenNav = state.hiddenNav.set(navPageNewFeatures, true)
	if _, ok := hitByID(paint(), hitNewFeatures); ok {
		t.Fatal("a hidden page keeps its row in the vertical rail")
	}
	state.setSidebarLayout(sidebarMenuLayoutHorizontal)
	if _, ok := hitByID(paint(), hitNewFeatures); ok {
		t.Fatal("a hidden page keeps its button on the horizontal bar")
	}
	state.hiddenNav = state.hiddenNav.set(navPageNewFeatures, false)

	for _, page := range serverGroupPages {
		state.hiddenNav = state.hiddenNav.set(page, true)
	}
	if _, ok := hitByID(paint(), hitServerManagement); ok {
		t.Fatal("a group with no page on show keeps its bar button")
	}
	state.setSidebarLayout(sidebarMenuLayoutVertical)
	if _, ok := hitByID(paint(), hitServerManagement); ok {
		t.Fatal("a group with no page on show keeps its heading in the rail")
	}
}

func TestSidebarLayoutNamesRoundTrip(t *testing.T) {
	for _, layout := range []sidebarMenuLayout{sidebarMenuLayoutVertical, sidebarMenuLayoutHorizontal} {
		if got := sidebarMenuLayoutFromString(layout.String()); got != layout {
			t.Fatalf("%q came back as %q", layout, got)
		}
	}
	if got := sidebarMenuLayoutFromString(""); got != sidebarMenuLayoutVertical {
		t.Fatal("an empty saved layout is not the vertical rail")
	}
	if got := sidebarMenuLayoutFromString("sideways"); got != sidebarMenuLayoutVertical {
		t.Fatal("an unknown saved layout is not the vertical rail")
	}
}

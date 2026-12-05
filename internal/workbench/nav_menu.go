package workbench

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The horizontal menu bar under the window bar. The row is a touch taller than
// its buttons so the bar reads as a band of its own; the card margins below it
// line its buttons up with the content's own left edge.
const (
	navigationBarHeight     = float32(46)
	navigationBarItemHeight = float32(32)
	navigationBarItemPad    = float32(11)
)

// sidebarMenu is the horizontal bar's open drop-down: which first-level menu
// opened it and the button it hangs under. The anchor is filled in while the bar
// is declared, so the menu can be declared at the end of the same page.
type sidebarMenu struct {
	open   bool
	group  gfx.ID
	anchor ui.Box
}

// declareNavigationGroup adds one first-level menu and, under a container that
// is not folded away, its second-level pages.
func (state *State) declareNavigationGroup(c ui.C, group *sidebarGroup, index int) {
	if !group.container {
		if !state.navGroupShown(group) {
			return
		}
		state.navigationItem(c, group.id, group.icon, state.navGroupLabel(group), state.navGroupActive(group), 4)
		return
	}
	pages := state.navGroupVisiblePages(group)
	if len(pages) == 0 {
		return
	}
	state.declareNavigationGroupHeader(c, group, index)
	if state.navGroupCollapsed(group.id) {
		return
	}
	ui.Column(c).MarginSides(0, 0, 0, 16).Children(func() {
		for _, page := range pages {
			row := navPageRow(page)
			state.navigationItem(c, row.id, row.icon, state.navPageLabel(page), state.activeSection == row.section, 4)
		}
	})
}

// declareNavigationGroupHeader declares a container's heading, with the chevron
// that folds its pages away. Pressing the heading opens the group's first page;
// the chevron alone folds the pages, so a user cannot lose their way in by
// collapsing a group while its page is on show.
func (state *State) declareNavigationGroupHeader(c ui.C, group *sidebarGroup, index int) {
	pal := state.pal
	active := state.navGroupActive(group)
	collapse := navGroupCollapseID(index)
	collapsed := state.navGroupCollapsed(group.id)
	chevron, hint := iconChevronDown, state.messages.NavCollapseGroup
	if collapsed {
		chevron, hint = iconChevronRight, state.messages.NavExpandGroup
	}
	var fill gfx.Color
	switch {
	case active:
		fill = pal.surfaceHot
	case c.Canvas().Hovered() == group.id || c.Canvas().Hovered() == collapse:
		fill = pal.surfaceSoft
	}
	label := state.navGroupLabel(group)
	ui.Row(c).Height(36).MarginSides(0, 9, 4, 9).PadSides(0, 6, 0, 9).Gap(8).Items(ui.Center).Radius(radius.control).Background(fill).
		HitWith(group.id, label, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: active}).Children(func() {
		ui.Icon(c, lucideIcons[group.icon]).IconTransform(state.iconMotion(c.Canvas(), group.id, group.icon)).Color(pal.text)
		ui.Text(c, label).FontSize(metrics.FontSizeS).Weight(gfx.WeightMedium).Color(pal.text).Ellipsis()
		ui.Spacer(c)
		ui.Slot(c).Size(16, 16).HitWith(collapse, hint, gfx.HitOptions{Role: gfx.RoleButton}).Children(func() {
			ui.Icon(c, lucideIcons[chevron]).Size(13, 13).Color(pal.muted)
		})
	})
}

// declareNavigationBar declares the horizontal layout: the logo, the same
// first-level menus in one row under the window bar, and the layout switch and
// the ways to a local shell and to the settings at its end. A container's button
// opens a drop-down of its pages; a leaf opens its own page.
func (state *State) declareNavigationBar(c ui.C) {
	m := state.messages
	left := state.toolbarDockSideReserveFor(true, false) + sectionCardMargin
	right := state.chrome.shellCardRight
	ui.Row(c).Height(navigationBarHeight).Shrink(0).MarginSides(0, right, 0, left).Gap(4).Items(ui.Center).Children(func() {
		state.chrome.lockup = ui.Slot(c).Size(lockupWidth, lockupHeight).MarginSides(0, 16, 0, 0)
		for index := range sidebarGroups {
			group := &sidebarGroups[index]
			if len(state.navGroupVisiblePages(group)) == 0 {
				continue
			}
			state.declareNavigationBarGroup(c, group)
		}
		ui.Spacer(c)
		state.declareNavigationBarItem(c, hitSidebarLayout, sidebarLayoutIcon(state.sidebarLayout), m.NavSwitchLayout, false)
		if state.appLockEnabled() {
			state.declareNavigationBarItem(c, hitAppLock, iconLock, m.AppLock.Lock, false)
		}
		state.declareNavigationBarItem(c, hitHostsLocalTerminal, iconTerminal, m.LocalTerminal, false)
		state.declareNavigationBarItem(c, hitSettings, iconSettings, m.NavSettings, state.activeSection == sectionSettings)
	})
}

// declareNavigationBarGroup declares one first-level menu's button on the bar.
// The button of the open drop-down stays lit while the menu is up, so the bar
// shows where the rows come from.
func (state *State) declareNavigationBarGroup(c ui.C, group *sidebarGroup) {
	active := state.navGroupActive(group)
	open := state.sidebarMenu.open && state.sidebarMenu.group == group.id
	button := state.declareNavigationBarButton(c, group.id, group.icon, state.navGroupLabel(group), active || open, group.container)
	if open {
		state.sidebarMenu.anchor = button
	}
}

// declareNavigationBarItem declares one plain button of the bar: a leaf page, a
// shell on this computer, the settings.
func (state *State) declareNavigationBarItem(c ui.C, id gfx.ID, icon uint8, label string, active bool) {
	state.declareNavigationBarButton(c, id, icon, label, active, false)
}

// declareNavigationBarButton is the bar's button shape: icon, name, and for a
// container the chevron that says a drop-down hangs under it. The fill stays lit
// while its page is on show, its drop-down is open, or the pointer is on it.
func (state *State) declareNavigationBarButton(c ui.C, id gfx.ID, icon uint8, label string, active, chevron bool) ui.Box {
	pal := state.pal
	var fill gfx.Color
	switch {
	case active:
		fill = pal.surfaceHot
	case c.Canvas().Hovered() == id:
		fill = pal.surfaceSoft
	}
	button := ui.Row(c).Height(navigationBarItemHeight).Shrink(0).PadSides(0, navigationBarItemPad, 0, navigationBarItemPad).
		Gap(8).Items(ui.Center).Radius(radius.control).Background(fill)
	button.HitWith(id, label, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: active})
	button.Children(func() {
		ui.Icon(c, lucideIcons[icon]).Color(pal.text)
		ui.Text(c, label).FontSize(metrics.FontSizeM).Weight(gfx.WeightMedium).Color(pal.text)
		if chevron {
			ui.Icon(c, lucideIcons[iconChevronDown]).Size(12, 12).Color(pal.muted)
		}
	})
	return button
}

// sidebarGroupByID finds the first-level menu a group button names.
func sidebarGroupByID(id gfx.ID) (*sidebarGroup, bool) {
	for index := range sidebarGroups {
		if sidebarGroups[index].id == id {
			return &sidebarGroups[index], true
		}
	}
	return nil, false
}

// sidebarGroupAt finds the first-level menu a chevron's position names.
func sidebarGroupAt(index int) (*sidebarGroup, bool) {
	if index < 0 || index >= len(sidebarGroups) {
		return nil, false
	}
	return &sidebarGroups[index], true
}

// declareSidebarMenu declares the horizontal bar's open drop-down: the container
// the open group holds, each page a radio row, so the row of the page on show is
// ticked. The rows are the bar's own identities, so pressing one goes through the
// same dispatcher as the page's other rows.
func (state *State) declareSidebarMenu(c ui.C) {
	menu := &state.sidebarMenu
	if !menu.open {
		return
	}
	group, ok := sidebarGroupByID(menu.group)
	if !ok || !group.container || state.modal != modalNone {
		menu.open = false
		return
	}
	if !menu.anchor.Valid() {
		menu.open = false
		return
	}
	var rows menuRows
	rows.add(components.ContextMenuItem{ID: menu.group, Label: state.navGroupLabel(group), Disabled: true})
	rows.separate()
	for _, page := range group.pages {
		if state.hiddenNav.has(page) {
			continue
		}
		row := navPageRow(page)
		rows.add(components.ContextMenuItem{
			ID:       row.id,
			Label:    state.navPageLabel(page),
			Icon:     lucideIcons[row.icon],
			Kind:     components.ContextMenuRadio,
			Selected: state.activeSection == row.section,
		})
	}
	ui.PopupLayer(c, dialogLayer)
	ui.Menu(c, menu.anchor, &menu.open, func(items *ui.MenuItems) {
		items.WidthRange(190, 240)
		rows.declare(c, items, func(id gfx.ID) {
			menu.open = false
			state.click(id, true)
		})
	})
}

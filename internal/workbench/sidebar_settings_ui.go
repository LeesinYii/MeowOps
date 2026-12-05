package workbench

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The Sidebar group of Settings is one row, like the toolbar groups: it names
// the pages the sidebar shows and opens a dialog to choose them. Hiding is the
// entry only, so the page keeps its section, shortcuts and command entry.
//
// The dialog follows the menu's own two levels. A first-level switch closes a
// whole menu and everything under it; a second-level switch closes one page.
// Closing a menu leaves its page switches where they are, so opening it again
// brings back the same rows rather than all of them.

var sidebarSettingsHits = tree.Feature("sidebar-settings")

var (
	hitSidebarSettingsOpen    = tree.ID(settingsHits, "sidebar-customize")
	hitSidebarSettingsClose   = tree.ID(sidebarSettingsHits, "close")
	hitSidebarSettingsDismiss = tree.ID(sidebarSettingsHits, "dismiss")
	hitSidebarSettingsShowAll = tree.ID(sidebarSettingsHits, "show-all")
)

// The dialog's two row heights: a menu heading is taller than the pages it holds.
const (
	sidebarSettingsGroupHeight = float32(46)
	sidebarSettingsPageHeight  = float32(38)
	sidebarSettingsRowGap      = float32(4)
	sidebarSettingsIndent      = float32(26)
)

type sidebarSettingsUI struct {
	// shown is what each page's switch shows and writes while the dialog is
	// open: the switches are bound to it, and a change is applied to hiddenNav.
	shown [navPageCount]bool
	// groupShown is the same for the first-level menus, applied to
	// hiddenGroupNav.
	groupShown [len(sidebarGroups)]bool
	// summary is the switch count under the settings row; the counts and the
	// format it was built from keep a paint from formatting it again.
	summary       string
	summaryShown  int
	summaryTotal  int
	summaryFormat string
}

// sidebarShown counts the sidebar pages on show and the pages the dialog offers.
func (state *State) sidebarShown() (shown, total int) {
	for _, item := range sidebarPages {
		if item.page == navPageHosts || !navPageAvailable(item.page) {
			continue
		}
		total++
		if state.navPageShown(item.page) {
			shown++
		}
	}
	return shown, total
}

// paintSidebarSettingsRow declares the General page's Sidebar row: the count the
// dialog's switches add up to, and the way in.
func (state *State) paintSidebarSettingsRow(page *settingsPage) {
	m, editor := state.messages, &state.sidebarEditor
	shown, total := state.sidebarShown()
	if editor.summary == "" || editor.summaryShown != shown || editor.summaryTotal != total || editor.summaryFormat != m.SettingsSidebarShownFmt {
		editor.summary = fmt.Sprintf(m.SettingsSidebarShownFmt, shown, total)
		editor.summaryShown, editor.summaryTotal, editor.summaryFormat = shown, total, m.SettingsSidebarShownFmt
	}
	page.actionRow(m.SettingsSidebar, editor.summary, false,
		components.ButtonAction{ID: hitSidebarSettingsOpen, Label: m.Toolbars.Customize, Variant: components.ButtonOutline})
}

func (state *State) openSidebarSettings() {
	state.sidebarEditor = sidebarSettingsUI{}
	state.modal = modalSidebarSettings
}

// sidebarSettingsKey closes the dialog on Escape: the page's scroll owns the
// wheel, so the dialog keeps only the key it answers itself.
func (state *State) sidebarSettingsKey(event gfx.KeyEvent) gfx.EventResult {
	if state.modal != modalSidebarSettings {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && !event.Release && !event.Repeat {
		state.closeModal()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// sidebarSettingsScroll gives the wheel to the dialog's scrolling body and keeps
// it from reaching what lies behind the dialog.
func (state *State) sidebarSettingsScroll(event gfx.ScrollEvent) gfx.EventResult {
	result := state.windowPage().RouteWheel(event)
	result.Handled = true
	return result
}

// clickSidebarSettings handles the dialog's buttons.
func (state *State) clickSidebarSettings(id gfx.ID) {
	switch id {
	case hitSidebarSettingsClose, hitSidebarSettingsDismiss:
		state.closeModal()
		return
	case hitSidebarSettingsShowAll:
		state.hiddenNav = 0
		state.hiddenGroupNav = 0
	default:
		return
	}
	state.save()
}

// sidebarSettingsRowCount counts the dialog's rows: one heading per menu and one
// row per page a menu holds.
func sidebarSettingsRowCount() (headings, pages int) {
	for index := range sidebarGroups {
		group := &sidebarGroups[index]
		if !navPageAvailable(group.page) && !group.container {
			continue
		}
		headings++
		if group.container {
			for _, page := range group.pages {
				if navPageAvailable(page) {
					pages++
				}
			}
		}
	}
	return headings, pages
}

// setNavGroupHidden closes or opens a whole first-level menu. When the menu that
// holds the page on show closes, the window falls back to the hosts page so the
// user is not left looking at a page whose entry just disappeared.
func (state *State) setNavGroupHidden(group *sidebarGroup, hidden bool) {
	state.hiddenGroupNav = state.hiddenGroupNav.set(group.key, hidden)
	if !hidden {
		return
	}
	for _, page := range state.navGroupPages(group) {
		if state.activeSection == navPageRow(page).section {
			state.setActiveSection(sectionHosts)
			return
		}
	}
}

// declareSidebarSettings declares the dialog: the first-level menus in the
// sidebar's order, each with its own switch and, under a menu that holds pages,
// one switch per page.
func (state *State) declareSidebarSettings(c ui.C) {
	m, theme := state.messages, c.Theme()
	headings, pages := sidebarSettingsRowCount()
	total := headings + pages
	contentHeight := float32(headings)*sidebarSettingsGroupHeight + float32(pages)*sidebarSettingsPageHeight
	if total > 1 {
		contentHeight += float32(total-1) * sidebarSettingsRowGap
	}
	viewport := dialogViewport(c)
	bodyHeight := min(contentHeight, max(viewport.Height-250, 96))
	height := dialogContentHeight(c.Canvas(), *theme, viewport, 520, m.SettingsSidebarHint, bodyHeight)
	dialog := ui.Dialog(c, ui.DialogSpec{
		Title: m.SettingsSidebar, Description: m.SettingsSidebarHint, Width: 520, Height: height, Layer: dialogLayer,
		Scope: dialogScope, DismissID: hitSidebarSettingsDismiss, CloseID: hitSidebarSettingsClose,
	})
	dialog.Body(func() {
		ui.Scroll(c).Fill().AlwaysScrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(sidebarSettingsRowGap).Children(func() {
				for index := range sidebarGroups {
					group := &sidebarGroups[index]
					if !group.container && !navPageAvailable(group.page) {
						continue
					}
					state.declareSidebarSettingsGroup(c, index, group)
					if !group.container {
						continue
					}
					for _, page := range group.pages {
						if !navPageAvailable(page) {
							continue
						}
						state.declareSidebarSettingsPage(c, page, group)
					}
				}
			})
		})
	})
	dialog.Footer(func() {
		state.dialogActionFooter(c,
			components.ButtonAction{ID: hitSidebarSettingsShowAll, Label: m.SettingsSidebarShowAll, Variant: components.ButtonOutline},
			components.ButtonAction{ID: hitSidebarSettingsClose, Label: m.Toolbars.Close, Variant: components.ButtonSecondary},
		)
	})
}

// declareSidebarSettingsGroup declares one first-level menu's row. A container's
// switch closes every page under it at once; a leaf's switch is the page switch,
// since the menu and its page are the same row.
func (state *State) declareSidebarSettingsGroup(c ui.C, index int, group *sidebarGroup) {
	editor, theme := &state.sidebarEditor, c.Theme()
	label := state.navGroupLabel(group)
	editor.groupShown[index] = !state.hiddenGroupNav.has(group.key)
	ui.Row(c.KeyInt(index)).FillWidth().Height(sidebarSettingsGroupHeight).Shrink(0).Items(ui.Center).Gap(10).
		PadSides(0, 12, 0, 12).Background(theme.Card).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).
		Children(func() {
			ui.Icon(c, lucideIcons[group.icon]).Size(18, 18).Color(theme.Foreground).Shrink(0)
			ui.Text(c, label).FontSize(theme.Metrics.FontSizeM).Weight(gfx.WeightSemibold).
				Color(theme.Foreground).Grow(1).Shrink(1).Ellipsis()
			if toggle := ui.Switch(c, &editor.groupShown[index], "").Label(label); toggle.Changed() {
				hidden := !editor.groupShown[index]
				c.After(func() {
					state.setNavGroupHidden(group, hidden)
					state.save()
				})
			}
		})
}

// declareSidebarSettingsPage declares one page's row under its menu. The hosts
// page keeps its switch on and disabled: the window opens there, so it cannot be
// the one row the menu has lost.
func (state *State) declareSidebarSettingsPage(c ui.C, page navPage, group *sidebarGroup) {
	editor, theme := &state.sidebarEditor, c.Theme()
	row := navPageRow(page)
	label := state.navPageLabel(page)
	menuOpen := !state.hiddenGroupNav.has(group.key)
	editor.shown[page] = !state.hiddenNav.has(page)
	fixed := page == navPageHosts
	ui.Row(c).FillWidth().Height(sidebarSettingsPageHeight).Shrink(0).Items(ui.Center).Gap(8).
		PadSides(0, 12, 0, 12).MarginSides(0, 0, 0, sidebarSettingsIndent).Radius(theme.Metrics.RadiusControl).
		Disabled(!menuOpen).Children(func() {
		ui.Icon(c, lucideIcons[row.icon]).Size(15, 15).Color(theme.MutedForeground).Shrink(0)
		ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Color(theme.Foreground).Grow(1).Shrink(1).Ellipsis()
		if fixed || !menuOpen {
			return
		}
		if toggle := ui.Switch(c, &editor.shown[page], "").Label(label); toggle.Changed() {
			hidden := !editor.shown[page]
			c.After(func() {
				state.hiddenNav = state.hiddenNav.set(page, hidden)
				state.save()
			})
		}
	})
}

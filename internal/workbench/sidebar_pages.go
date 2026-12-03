package workbench

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// navPage names one page's way in on the main menu. The names are what the saved
// hidden set refers to, so the file keeps its meaning if a section is ever
// renumbered or the rows are reordered.
type navPage uint8

const (
	navPageHosts navPage = iota
	navPageWorkspaces
	navPageMonitor
	navPageSessionLogs
	navPageKeychain
	navPageProxies
	navPageForwards
	navPageKnownHosts
	navPageSnippets
	navPageNotes
	// navPageNewFeatures is the 新功能 page: the first-level menu that holds the
	// window's new features. It comes last so the saved page keys stay stable.
	navPageNewFeatures
	// navPageSystemTools is the local Windows tools page. It is appended at the
	// end and left out of the menu on targets whose package has no data source.
	navPageSystemTools
	// navPageWechat is the local WeChat archive and search page.
	navPageWechat
	navPageCount
)

// navHidden is the set of pages the main menu leaves out. Hiding a page takes
// away only its row: the page keeps its section, its shortcuts, its
// command-palette entry and its state, so it is still reachable and nothing
// moves when it is shown again.
type navHidden uint16

func (hidden navHidden) has(page navPage) bool {
	return page < navPageCount && hidden&(navHidden(1)<<page) != 0
}

func (hidden navHidden) set(page navPage, hiddenNow bool) navHidden {
	if page >= navPageCount {
		return hidden
	}
	if hiddenNow {
		return hidden | (navHidden(1) << page)
	}
	return hidden &^ (navHidden(1) << page)
}

// key is the name a hidden page keeps in the state file.
func (page navPage) key() string {
	switch page {
	case navPageHosts:
		return "hosts"
	case navPageWorkspaces:
		return "workspaces"
	case navPageMonitor:
		return "dashboard"
	case navPageSessionLogs:
		return "session-logs"
	case navPageKeychain:
		return "keychain"
	case navPageProxies:
		return "proxies"
	case navPageForwards:
		return "forwards"
	case navPageKnownHosts:
		return "known-hosts"
	case navPageSnippets:
		return "snippets"
	case navPageNotes:
		return "notes"
	case navPageNewFeatures:
		return "new-features"
	case navPageSystemTools:
		return "system-tools"
	case navPageWechat:
		return "wechat"
	}
	return ""
}

func navPageFromKey(key string) (navPage, bool) {
	for page := navPageHosts; page < navPageCount; page++ {
		if page.key() == key {
			return page, true
		}
	}
	return 0, false
}

// savedKeys lists the hidden pages in sidebar order, as the keys the state file
// holds. Hosts is never among them: it is the page the application opens on.
func (hidden navHidden) savedKeys() []string {
	var keys []string
	for page := navPageHosts; page < navPageCount; page++ {
		if page != navPageHosts && hidden.has(page) {
			keys = append(keys, page.key())
		}
	}
	return keys
}

// hiddenNavPages reads a saved hidden set. A key this build does not know is
// dropped, so a state file from a newer build loses nothing the user can see
// here, and hosts is never hidden.
func hiddenNavPages(keys []string) navHidden {
	var hidden navHidden
	for _, key := range keys {
		page, ok := navPageFromKey(strings.TrimSpace(key))
		if !ok || page == navPageHosts {
			continue
		}
		hidden = hidden.set(page, true)
	}
	return hidden
}

// sidebarPage is one page's row on the main menu: the identity it answers a press
// to, its icon, and the section it shows.
type sidebarPage struct {
	page    navPage
	id      gfx.ID
	icon    uint8
	section uint8
}

// sidebarPages is the sidebar's table and its default order: the order a window
// shows until the user moves a row in Settings. Hosts heads it by default and
// cannot be hidden: it is the page the application opens on. Settings is not
// here because it is declared beside the local-terminal row at the bottom, and
// is always shown.
var sidebarPages = [...]sidebarPage{
	{navPageHosts, hitHosts, iconHosts, sectionHosts},
	{navPageWorkspaces, hitWorkspaces, iconColumns2, sectionWorkspaces},
	{navPageMonitor, hitDashboard, iconGauge, sectionDashboard},
	{navPageSessionLogs, hitSessionLogs, iconFileClock, sectionSessionLogs},
	{navPageKeychain, hitKeychain, iconKey, sectionKeys},
	{navPageProxies, hitProxies, iconGlobe, sectionProxies},
	{navPageForwards, hitPortForwarding, iconForward, sectionForwards},
	{navPageKnownHosts, hitKnownHosts, iconKnown, sectionKnownHosts},
	{navPageSnippets, hitSnippets, iconSnippets, sectionSnippets},
	{navPageNotes, hitNotes, iconNotebook, sectionNotes},
	{navPageNewFeatures, hitNewFeatures, iconSparkles, sectionNewFeatures},
	{navPageSystemTools, hitSystemTools, iconWrench, sectionSystemTools},
	{navPageWechat, hitWeChat, iconWeChat, sectionWechat},
}

// navPageRow is the row a page index names.
func navPageRow(page navPage) sidebarPage { return sidebarPages[page] }

// sidebarPageFor names a page's row in the table.
func sidebarPageFor(page navPage) (sidebarPage, bool) {
	for _, item := range sidebarPages {
		if item.page == page {
			return item, true
		}
	}
	return sidebarPage{}, false
}

// navPages is the sidebar's rows in the order the user arranged them, or the
// table's own order when no row has been moved.
func (state *State) navPages() []sidebarPage {
	if state.navRows == nil {
		return sidebarPages[:]
	}
	return state.navRows
}

// setNavOrder restores the saved order. A key this build does not know is
// dropped, a page named twice is kept once, and a page the file does not name
// is appended in the table's order, so a page added later still shows. An order
// that comes to the table's own is not kept: the default writes nothing.
func (state *State) setNavOrder(keys []string) {
	state.navRows = nil
	if len(keys) == 0 {
		return
	}
	pages := make([]sidebarPage, 0, len(sidebarPages))
	var seen [navPageCount]bool
	for _, key := range keys {
		page, ok := navPageFromKey(strings.TrimSpace(key))
		if !ok || page >= navPageCount || seen[page] {
			continue
		}
		item, ok := sidebarPageFor(page)
		if !ok {
			continue
		}
		seen[page] = true
		pages = append(pages, item)
	}
	for _, item := range sidebarPages {
		if !seen[item.page] {
			pages = append(pages, item)
		}
	}
	if !slices.Equal(pages, sidebarPages[:]) {
		state.navRows = pages
	}
}

// navOrderKeys lists the sidebar's rows in their order, as the keys the state
// file holds. The table's own order is the default, and is not written.
func (state *State) navOrderKeys() []string {
	if state.navRows == nil {
		return nil
	}
	keys := make([]string, 0, len(state.navRows))
	for _, item := range state.navRows {
		keys = append(keys, item.page.key())
	}
	return keys
}

// moveSidebarPage puts the row at from before row to (the number of rows for
// the end), as ListState.Reorder says.
func (state *State) moveSidebarPage(from, to int) {
	pages := slices.Clone(state.navPages())
	if from < 0 || from >= len(pages) || to < 0 || to > len(pages) {
		return
	}
	item := pages[from]
	if from < to {
		to--
		copy(pages[from:to], pages[from+1:to+1])
	} else {
		copy(pages[to+1:from+1], pages[to:from])
	}
	pages[to] = item
	if slices.Equal(pages, sidebarPages[:]) {
		state.navRows = nil
	} else {
		state.navRows = pages
	}
	// The dialog lists these rows; the list's keys and labels read the pages.
	state.sidebarEditor.pages = state.navPages()
	state.save()
}

// navPageLabel is a page's name as the sidebar and the settings row show it.
func (state *State) navPageLabel(page navPage) string {
	m := state.messages
	switch page {
	case navPageHosts:
		return m.NavHosts
	case navPageWorkspaces:
		return m.NavWorkspaces
	case navPageMonitor:
		return m.Dashboard.Title
	case navPageSessionLogs:
		return m.SessionLogs.Title
	case navPageKeychain:
		return m.NavKeychain
	case navPageProxies:
		return m.NavProxies
	case navPageForwards:
		return m.NavPortForwarding
	case navPageKnownHosts:
		return m.NavKnownHosts
	case navPageSnippets:
		return m.NavSnippets
	case navPageNotes:
		return state.noteText("Notes", "笔记")
	case navPageNewFeatures:
		return m.NavNewFeatures
	case navPageSystemTools:
		return m.NavSystemTools
	case navPageWechat:
		return state.wechatText("WeChat Assistant", "微信助手", "微信助手")
	}
	return ""
}

// sidebarMenuLayout says how the main menu is laid out: the vertical rail down
// the left side, or one horizontal bar under the window bar. Both layouts show
// the same first-level menus; only their arrangement differs.
type sidebarMenuLayout uint8

const (
	sidebarMenuLayoutVertical sidebarMenuLayout = iota
	sidebarMenuLayoutHorizontal
)

func (layout sidebarMenuLayout) String() string {
	if layout == sidebarMenuLayoutHorizontal {
		return "horizontal"
	}
	return "vertical"
}

func sidebarMenuLayoutFromString(value string) sidebarMenuLayout {
	if strings.TrimSpace(value) == "horizontal" {
		return sidebarMenuLayoutHorizontal
	}
	return sidebarMenuLayoutVertical
}

// sidebarGroup is one first-level menu. A container keeps its pages under one
// heading and opens a dropdown of them on the horizontal bar; a leaf is a page
// of its own and shows as a single row in the vertical rail and a single button
// on the bar.
type sidebarGroup struct {
	id        gfx.ID
	icon      uint8
	container bool
	page      navPage   // the leaf's page
	pages     []navPage // the container's second-level pages
}

// serverGroupPages are the second-level pages of 服务器管理（SSH）: every page
// except the two leaves, which stand as first-level menus of their own.
var serverGroupPages = [...]navPage{
	navPageHosts,
	navPageWorkspaces,
	navPageMonitor,
	navPageSessionLogs,
	navPageKeychain,
	navPageProxies,
	navPageForwards,
	navPageKnownHosts,
	navPageSnippets,
}

// sidebarGroups is the main menu's first-level order: 服务器管理（SSH） holds
// the server and tool pages, 笔记 stands on its own, and 新功能 is the menu the
// window's new features are added to.
var sidebarGroups = [...]sidebarGroup{
	{id: hitServerManagement, icon: iconFolderOpen, container: true, pages: serverGroupPages[:]},
	{id: hitSystemTools, icon: iconWrench, page: navPageSystemTools},
	{id: hitWeChat, icon: iconWeChat, page: navPageWechat},
	{id: hitNotes, icon: iconNotebook, page: navPageNotes},
	{id: hitNewFeatures, icon: iconSparkles, page: navPageNewFeatures},
}

// navGroupLabel is a first-level menu's name.
func (state *State) navGroupLabel(group *sidebarGroup) string {
	if group.container {
		return state.messages.NavServerGroup
	}
	return state.navPageLabel(group.page)
}

// navGroupActive reports whether the group holds the page on show: a container
// is active while any of its pages is, a leaf while its own page is.
func (state *State) navGroupActive(group *sidebarGroup) bool {
	if !group.container {
		return state.activeSection == navPageRow(group.page).section
	}
	for _, page := range group.pages {
		if state.activeSection == navPageRow(page).section {
			return true
		}
	}
	return false
}

// navGroupPages are the pages a group's button opens in the horizontal bar: the
// container's own, or the leaf's single page.
func (state *State) navGroupPages(group *sidebarGroup) []navPage {
	if group.container {
		return group.pages
	}
	return []navPage{group.page}
}

// navGroupVisiblePages are the pages of a group the settings left on show. A
// group whose pages are all hidden keeps no row and no button either.
func (state *State) navGroupVisiblePages(group *sidebarGroup) []navPage {
	pages := make([]navPage, 0, len(group.pages)+1)
	for _, page := range state.navGroupPages(group) {
		if navPageAvailable(page) && !state.hiddenNav.has(page) {
			pages = append(pages, page)
		}
	}
	return pages
}

// navPageAvailable says whether this build has the page at all. Hosts leaves
// every page available; the System tools page follows its package, which is
// Windows-only, so other targets keep no row, no button and no palette entry.
func navPageAvailable(page navPage) bool {
	if page == navPageSystemTools {
		return systemToolsSupported()
	}
	return true
}

// navGroupCollapsed reports whether a container shows only its heading. A
// collapsed group keeps its pages reachable through the horizontal bar's menu
// and the command palette; only their rows are folded away.
func (state *State) navGroupCollapsed(id gfx.ID) bool {
	if collapsed, ok := state.collapsedNav[id]; ok {
		return collapsed
	}
	// The vertical rail opens a container's pages with it, so every page the
	// settings left on show is one press away; a container can still be folded
	// by its chevron. The horizontal bar's menu opens a container by default
	// because its dropdown is already one click deep.
	return false
}

// setNavGroupCollapsed records whether a container's pages are folded away.
func (state *State) setNavGroupCollapsed(id gfx.ID, collapsed bool) {
	if state.collapsedNav == nil {
		state.collapsedNav = map[gfx.ID]bool{}
	}
	state.collapsedNav[id] = collapsed
}

// toggleNavGroup folds a container's pages away, or brings them back.
func (state *State) toggleNavGroup(id gfx.ID) {
	state.setNavGroupCollapsed(id, !state.navGroupCollapsed(id))
}

// navigationReserve is the width the main menu takes from the workbench content:
// the rail's width in the vertical layout and nothing in the horizontal one, whose
// menu bar lives in the content's own top band.
func (state *State) navigationReserve() float32 {
	if state.sidebarLayout == sidebarMenuLayoutHorizontal {
		return 0
	}
	return navigationWidth
}

// navigationTop is where the workbench content starts below the window bar: under
// the menu bar in the horizontal layout, directly under the window bar otherwise.
func (state *State) navigationTop() float32 {
	if state.sidebarLayout == sidebarMenuLayoutHorizontal && !state.chrome.shellFullPage {
		return windowBarHeight + navigationBarHeight
	}
	return windowBarHeight
}

// sidebarLayoutIcon picks the layout switch's glyph: the layout the press opens
// next, so the rail offers the bar's glyph and the bar offers the rail's.
func sidebarLayoutIcon(layout sidebarMenuLayout) uint8 {
	if layout == sidebarMenuLayoutHorizontal {
		return iconMenuVertical
	}
	return iconMenuHorizontal
}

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
	// navPageWiki is the knowledge base page. It is appended last for the same
	// reason as the pages above: the saved page keys stay stable.
	navPageWiki
	// navPageBookmarks is the saved-link library beside the knowledge base.
	navPageBookmarks
	// navPageAccounts is the local, master-password-sealed account manager.
	navPageAccounts
	navPageCount
)

// navHidden is the set of pages the main menu leaves out. Hiding a page takes
// away only its row: the page keeps its section, its shortcuts, its
// command-palette entry and its state, so it is still reachable and nothing
// moves when it is shown again.
type navHidden uint32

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
	case navPageWiki:
		return "wiki"
	case navPageBookmarks:
		return "bookmarks"
	case navPageAccounts:
		return "accounts"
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
	{navPageWiki, hitWiki, iconDirectoryTree, sectionWiki},
	{navPageBookmarks, hitBookmarks, iconLink, sectionBookmarks},
	{navPageAccounts, hitAccounts, iconKey, sectionAccounts},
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
		return state.weChatPageLabel()
	case navPageWiki:
		return state.wikiText("Knowledge base", "知识库")
	case navPageBookmarks:
		return state.bookmarksText("Bookmarks", "收藏")
	case navPageAccounts:
		return state.accountsText("Accounts", "账号管理")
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
	id   gfx.ID
	icon uint8
	// key names the group in the saved hidden set, so the file keeps its meaning
	// if the groups are ever reordered.
	key       string
	container bool
	page      navPage   // the leaf's page
	pages     []navPage // the container's second-level pages
}

// navGroupHidden is the set of first-level menus the main menu leaves out. A
// hidden group takes its whole subtree with it: no heading, no rows, no bar
// button. The pages keep their own hidden flags, so opening the group again
// brings back exactly the rows that were on show before it was closed.
type navGroupHidden uint32

func navGroupIndex(key string) int {
	for index := range sidebarGroups {
		if sidebarGroups[index].key == key {
			return index
		}
	}
	return -1
}

func (hidden navGroupHidden) has(key string) bool {
	index := navGroupIndex(key)
	return index >= 0 && index < 32 && hidden&(navGroupHidden(1)<<index) != 0
}

func (hidden navGroupHidden) set(key string, hiddenNow bool) navGroupHidden {
	index := navGroupIndex(key)
	if index < 0 || index >= 32 {
		return hidden
	}
	if hiddenNow {
		return hidden | (navGroupHidden(1) << index)
	}
	return hidden &^ (navGroupHidden(1) << index)
}

// savedKeys lists the hidden groups in menu order, as the state file holds them.
func (hidden navGroupHidden) savedKeys() []string {
	var keys []string
	for index := range sidebarGroups {
		if hidden.has(sidebarGroups[index].key) {
			keys = append(keys, sidebarGroups[index].key)
		}
	}
	return keys
}

// hiddenNavGroups reads a saved group set. A key this build does not know is
// dropped, so a state file from a newer build loses nothing the user can see.
func hiddenNavGroups(keys []string) navGroupHidden {
	var hidden navGroupHidden
	for _, key := range keys {
		hidden = hidden.set(strings.TrimSpace(key), true)
	}
	return hidden
}

// serverGroupPages are the second-level pages of 服务器管理（SSH）. The hosts page
// is not among them: it stands as a first-level row, because it is the page the
// SSH side of the window is worked from.
var serverGroupPages = [...]navPage{
	navPageWorkspaces,
	navPageMonitor,
	navPageSessionLogs,
	navPageKeychain,
	navPageProxies,
	navPageForwards,
	navPageKnownHosts,
	navPageSnippets,
}

// sidebarGroups is the main menu's first-level order: the knowledge base, the
// hosts page, then 服务器管理（SSH） holding the rest of the server and tool pages,
// 笔记 standing on its own, and 新功能 the menu the window's new features are
// added to.
var sidebarGroups = [...]sidebarGroup{
	// The knowledge base comes first: it is the page the window opens on, and a
	// menu whose first row is not the landing page makes the reader hunt for
	// where they already are. It holds the Wiki and the saved-link library,
	// because both are material the reader keeps rather than a server to reach.
	{id: hitKnowledge, icon: iconDirectoryTree, key: "wiki", container: true, pages: []navPage{navPageWiki, navPageBookmarks}},
	// The hosts page keeps its own row rather than a place inside 服务器管理: a
	// reader who opens this window to reach a server must not have to open a
	// group the settings may have closed.
	{id: hitHosts, icon: iconHosts, key: "hosts", page: navPageHosts},
	{id: hitServerManagement, icon: iconFolderOpen, key: "server-management", container: true, pages: serverGroupPages[:]},
	{id: hitSystemTools, icon: iconWrench, key: "system-tools", page: navPageSystemTools},
	{id: hitAccounts, icon: iconKey, key: "accounts", page: navPageAccounts},
	{id: hitWeChat, icon: iconWeChat, key: "wechat", page: navPageWechat},
	{id: hitNotes, icon: iconNotebook, key: "notes", page: navPageNotes},
	{id: hitNewFeatures, icon: iconSparkles, key: "new-features", page: navPageNewFeatures},
}

// navVisibleSlots is the size of State.navVisible. It is a compile-time check
// that a menu added later still fits the reused slice.
const navVisibleSlots = 8

var _ = [navVisibleSlots]struct{}{}[navVisibleSlots-len(sidebarGroups)]

// navGroupLabel is a first-level menu's name.
func (state *State) navGroupLabel(group *sidebarGroup) string {
	if group.container {
		if group.key == "wiki" {
			return state.navPageLabel(navPageWiki)
		}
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
// group whose pages are all hidden keeps no row and no button either, and a
// hidden group shows none of them whatever their own flags say.
func (state *State) navGroupVisiblePages(group *sidebarGroup) []navPage {
	// This runs for every group on every paint, so its slice is reused rather
	// than made: a page row that allocates twice a frame is a page row that
	// allocates forever. The result is only valid until the next call for the
	// same group, which is all a caller drawing that group needs.
	index := navGroupIndex(group.key)
	if index < 0 || index >= len(state.navVisible) {
		return nil
	}
	pages := state.navVisible[index][:0]
	if state.hiddenGroupNav.has(group.key) {
		state.navVisible[index] = pages
		return nil
	}
	if group.container {
		for _, page := range group.pages {
			if navPageAvailable(page) && !state.hiddenNav.has(page) {
				pages = append(pages, page)
			}
		}
	} else if navPageAvailable(group.page) && !state.hiddenNav.has(group.page) {
		pages = append(pages, group.page)
	}
	state.navVisible[index] = pages
	if len(pages) == 0 {
		return nil
	}
	return pages
}

// navGroupShown reports whether the first-level menu itself is on show. Every
// row and every bar button asks this, so closing a group closes its subtree in
// one step.
func (state *State) navGroupShown(group *sidebarGroup) bool {
	return len(state.navGroupVisiblePages(group)) > 0
}

// navPageAvailable says whether this build has the page at all. Hosts leaves
// every page available; the System tools page follows its package, which is
// Windows-only, so other targets keep no row, no button and no palette entry.
func navPageAvailable(page navPage) bool {
	switch page {
	case navPageSystemTools:
		return systemToolsSupported()
	case navPageWechat:
		// The assistant is a build option: a public build leaves the page, its
		// row and its palette entry out entirely.
		return wechatPageBuilt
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

// defaultHiddenNavGroups is the menu a state file without a saved group set
// starts from: the SSH tools group stays behind its switch.
//
// It may stay hidden now that the hosts page has a row of its own: closing the
// group costs the pages inside it, not the way to a server. While the hosts page
// lived inside that group, hiding it by default left a new window with no way to
// reach SSH at all.
func defaultHiddenNavGroups() navGroupHidden {
	return navGroupHidden(0).set("server-management", true)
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

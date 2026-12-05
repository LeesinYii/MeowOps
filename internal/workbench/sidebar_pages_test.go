package workbench

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
	"motty/internal/i18n"
)

// The Sidebar row of Settings opens the picker; a switch takes that page's row
// away and leaves the rest of the application alone, and Show all brings back
// every row at once.
func TestSidebarHidesOnlyThePageRow(t *testing.T) {
	state := newTestState(t, testOptions(t))
	// The server pages this test names sit behind the first-level switch.
	state.hiddenGroupNav = 0
	state.setLanguage(i18n.Chinese)
	size := gfx.Size{Width: 1400, Height: 900}
	paint := func() *gfx.Canvas {
		canvas := &gfx.Canvas{}
		state.Paint(canvas, size)
		return canvas
	}
	if _, ok := hitByID(paint(), hitWorkspaces); !ok {
		t.Fatal("the Workspaces row is not painted before it is hidden")
	}

	state.Click(hitSettings)
	state.Click(hitSidebarSettingsOpen)
	if state.modal != modalSidebarSettings {
		t.Fatal("the Sidebar row did not open the page picker")
	}
	toggle := state.navPageLabel(navPageWorkspaces)
	clickPageLabel(t, state, gfx.RoleSwitch, toggle)
	if !state.hiddenNav.has(navPageWorkspaces) {
		t.Fatal("the picker's switch did not hide Workspaces")
	}
	state.Click(hitSidebarSettingsClose)
	if state.modal != modalNone {
		t.Fatal("the picker did not close")
	}
	canvas := paint()
	if _, ok := hitByID(canvas, hitWorkspaces); ok {
		t.Fatal("a hidden page still has a sidebar row")
	}
	if state.activeSection != sectionSettings {
		t.Fatal("hiding a page moved the page on show")
	}
	if _, ok := hitByID(canvas, hitSettings); !ok {
		t.Fatal("hiding a page took away the Settings row")
	}
	if _, ok := hitByID(canvas, hitHosts); !ok {
		t.Fatal("hiding a page took away the Hosts row")
	}

	state.Click(hitSidebarSettingsOpen)
	clickPageLabel(t, state, gfx.RoleSwitch, toggle)
	state.Click(hitSidebarSettingsClose)
	if state.hiddenNav.has(navPageWorkspaces) {
		t.Fatal("the picker's switch did not show Workspaces again")
	}
	if _, ok := hitByID(paint(), hitWorkspaces); !ok {
		t.Fatal("the Workspaces row did not come back")
	}

	state.Click(hitSidebarSettingsOpen)
	clickPageLabel(t, state, gfx.RoleSwitch, state.navPageLabel(navPageNotes))
	state.Click(hitSidebarSettingsShowAll)
	if state.hiddenNav != 0 {
		t.Fatal("Show all left a page hidden")
	}
	state.Click(hitSidebarSettingsClose)
	if _, ok := hitByID(paint(), hitNotes); !ok {
		t.Fatal("Show all did not bring back every sidebar row")
	}
}

// The hidden groups are saved by name, so the file survives a reorder and a key
// this build does not know is dropped rather than hiding the wrong menu.
func TestHiddenNavGroupsRoundTrip(t *testing.T) {
	var hidden navGroupHidden
	hidden = hidden.set("server-management", true)
	hidden = hidden.set("wechat", true)
	if got, want := hidden.savedKeys(), []string{"server-management", "wechat"}; !slices.Equal(got, want) {
		t.Fatalf("saved keys = %v, want %v", got, want)
	}
	restored := hiddenNavGroups(append(hidden.savedKeys(), "from-a-newer-build"))
	if !restored.has("server-management") || !restored.has("wechat") {
		t.Fatal("a saved group did not come back closed")
	}
	if unknown := hiddenNavGroups([]string{"from-a-newer-build"}); unknown != 0 {
		t.Fatalf("a key this build does not know leaked into the set: %v", unknown.savedKeys())
	}
	if restored.set("wechat", false).has("wechat") {
		t.Fatal("a group opened again stayed closed")
	}
}

// Closing a first-level menu closes every page under it and leaves the page
// switches where they were: opening it again brings back exactly the rows that
// were on show before, not all of them.
func TestClosingFirstLevelMenuKeepsThePageSwitches(t *testing.T) {
	state := newTestState(t, testOptions(t))
	// The test closes a menu that the fresh state already closed.
	state.hiddenGroupNav = 0
	size := gfx.Size{Width: 1400, Height: 900}
	paint := func() *gfx.Canvas {
		canvas := &gfx.Canvas{}
		state.Paint(canvas, size)
		return canvas
	}
	// Close one page of the menu first, so the group switch has something to keep.
	state.hiddenNav = state.hiddenNav.set(navPageWorkspaces, true)
	if _, ok := hitByID(paint(), hitHosts); !ok {
		t.Fatal("the Hosts row is not painted while its menu is open")
	}

	serverGroup, ok := sidebarGroupByID(hitServerManagement)
	if !ok {
		t.Fatal("the server menu is not in the sidebar")
	}
	state.Click(hitSettings)
	state.Click(hitSidebarSettingsOpen)
	clickPageLabel(t, state, gfx.RoleSwitch, state.navGroupLabel(serverGroup))
	if !state.hiddenGroupNav.has(serverGroup.key) {
		t.Fatal("the group switch did not close the server menu")
	}
	state.Click(hitSidebarSettingsClose)

	canvas := paint()
	for _, id := range []gfx.ID{hitHosts, hitWorkspaces, hitKeychain} {
		if _, ok := hitByID(canvas, id); ok {
			t.Fatalf("%d still has a row after its menu closed", id)
		}
	}
	if _, ok := hitByID(canvas, hitNotes); !ok {
		t.Fatal("closing one menu took another menu's row away")
	}

	// The settings page is still on show, so the dialog opens straight from it.
	state.Click(hitSidebarSettingsOpen)
	clickPageLabel(t, state, gfx.RoleSwitch, state.navGroupLabel(serverGroup))
	state.Click(hitSidebarSettingsClose)
	if state.hiddenGroupNav.has(serverGroup.key) {
		t.Fatal("the group switch did not open the server menu again")
	}
	canvas = paint()
	if _, ok := hitByID(canvas, hitHosts); !ok {
		t.Fatal("opening the menu did not bring the Hosts row back")
	}
	if _, ok := hitByID(canvas, hitWorkspaces); ok {
		t.Fatal("opening the menu forgot that Workspaces was closed on its own")
	}
}

// Show all clears the menus as well as the pages: the dialog's one reset has to
// undo both levels, or a closed menu stays invisible with no page switch to
// explain why.
func TestShowAllReopensEveryMenu(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.hiddenGroupNav = defaultHiddenNavGroups()
	state.hiddenNav = state.hiddenNav.set(navPageNotes, true)
	state.Click(hitSettings)
	state.Click(hitSidebarSettingsOpen)
	state.Click(hitSidebarSettingsShowAll)
	if state.hiddenGroupNav != 0 || state.hiddenNav != 0 {
		t.Fatalf("Show all left hidden groups=%v pages=%v", state.hiddenGroupNav.savedKeys(), state.hiddenNav.savedKeys())
	}
}

// The hidden set is saved by stable page keys, not section numbers: a row this
// build does not know is dropped, and Hosts is never hidden.
func TestHiddenSidebarPagesRoundTrip(t *testing.T) {
	var hidden navHidden
	hidden = hidden.set(navPageNotes, true)
	hidden = hidden.set(navPageKeychain, true)
	hidden = hidden.set(navPageHosts, true)
	keys := hidden.savedKeys()
	if want := []string{"keychain", "notes"}; !slices.Equal(keys, want) {
		t.Fatalf("saved keys = %v, want %v", keys, want)
	}
	restored := hiddenNavPages(append(keys, "from-a-newer-build", "hosts"))
	if !restored.has(navPageNotes) || !restored.has(navPageKeychain) {
		t.Fatal("a saved page did not come back hidden")
	}
	if restored.has(navPageHosts) {
		t.Fatal("Hosts was hidden from a saved key")
	}
	if got := restored.savedKeys(); !slices.Equal(got, keys) {
		t.Fatalf("restored keys = %v, want %v", got, keys)
	}
	if restored.set(navPageNotes, false).has(navPageNotes) {
		t.Fatal("a page shown again stayed hidden")
	}
}

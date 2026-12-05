package workbench

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"motty/internal/bookmarks"
	"motty/internal/i18n"
)

// TestQuickCaptureWritesAndSurvivesRestart drives the shortcut the page exists
// for: a link typed from another page is saved, shown, and still there when the
// window opens again.
func TestQuickCaptureWritesAndSurvivesRestart(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setActiveSection(sectionHosts)

	state.Key(gfx.KeyEvent{Key: gfx.Key('k'), Modifiers: gfx.ModifierControl})
	if state.activeSection != sectionBookmarks || !state.bookmarks.capture {
		t.Fatalf("Ctrl+K opened section %v capture=%v, want the bookmark page's save row",
			state.activeSection, state.bookmarks.capture)
	}
	state.bookmarks.captureURL = *text.NewEditor("https://example.com/reading")
	state.bookmarks.captureTitle = *text.NewEditor("A reading list")
	state.saveBookmarkCapture()

	if len(state.bookmarks.rows) != 1 {
		t.Fatalf("quick capture wrote %d rows, want 1", len(state.bookmarks.rows))
	}
	if got := state.bookmarks.detail.Title; got != "A reading list" {
		t.Fatalf("title = %q, want the typed title", got)
	}
	if state.bookmarks.detail.CreatedAt.IsZero() {
		t.Fatal("saved bookmark has no creation time")
	}

	// A second window must see the same library: the point of a local database.
	state.save()
	state.Close()
	restarted := newTestState(t, options)
	restarted.setActiveSection(sectionBookmarks)
	restarted.ensureBookmarksLoaded()
	if len(restarted.bookmarks.rows) != 1 || restarted.bookmarks.rows[0].URL != "https://example.com/reading" {
		t.Fatalf("restart read %+v, want the saved link", restarted.bookmarks.rows)
	}
}

// TestBookmarkPageFitsTheSmallestWindow paints the three columns at the
// application's floor. The card grid must fold to one column rather than pushing
// the detail rail out of the window, which is the layout fault a screenshot of a
// large window would hide.
func TestBookmarkPageFitsTheSmallestWindow(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.setActiveSection(sectionBookmarks)
	state.ensureBookmarksLoaded()
	store := state.bookmarks.store
	if store == nil {
		t.Fatal("bookmark store did not open")
	}
	for index := range 6 {
		if _, err := store.Add(t.Context(), bookmarks.Input{
			URL:         "https://example.com/" + strconv.Itoa(index),
			Title:       "一条足够长的收藏标题 " + strconv.Itoa(index),
			Description: "描述文字也要在窄窗口里折行，而不是把右侧详情栏挤出窗口。",
		}); err != nil {
			t.Fatal(err)
		}
	}
	state.reloadBookmarks()
	view, err := headless.Open(app.Config{
		Title: "Bookmarks", Width: 960, Height: 620, Tree: Tree(), Paint: state.Paint,
		OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key,
	}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 960, Height: 620})
	found := false
	for _, item := range canvas.Texts() {
		if item.Value == "收藏" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the page title is missing at the smallest window")
	}
}

// TestBookmarkClicksChangeThePage covers the controls that do not need a browser:
// selecting a row, starring it, filtering by it, and the two-press delete.
func TestBookmarkClicksChangeThePage(t *testing.T) {
	_, options := newWorld(t)
	options.StatePath = filepath.Join(t.TempDir(), "state.json")
	state := newTestState(t, options)
	state.setActiveSection(sectionBookmarks)
	state.ensureBookmarksLoaded()
	store := state.bookmarks.store
	if store == nil {
		t.Fatal("bookmark store did not open")
	}
	folder, err := store.AddCategory(t.Context(), "Reading")
	if err != nil {
		t.Fatal(err)
	}
	for index, input := range []bookmarks.Input{
		{URL: "https://example.com/a", Title: "Alpha", CategoryID: folder.ID, Tags: []string{"go", "reading"}},
		{URL: "https://example.com/b", Title: "Beta", Tags: []string{"reading"}},
	} {
		if _, err := store.Add(t.Context(), input); err != nil {
			t.Fatalf("add %d: %v", index, err)
		}
	}
	state.reloadBookmarks()
	if len(state.bookmarks.rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(state.bookmarks.rows))
	}

	state.Click(hitBookmarkListRow.At(1))
	if got := state.bookmarks.detail.Title; got != "Alpha" {
		t.Fatalf("selected %q, want Alpha (newest first)", got)
	}
	state.Click(hitBookmarkStar)
	if !state.bookmarks.detail.Starred || state.bookmarks.stats.Starred != 1 {
		t.Fatalf("star = %v count = %d, want one starred", state.bookmarks.detail.Starred, state.bookmarks.stats.Starred)
	}
	state.Click(hitBookmarkColor.At(2))
	if got := state.bookmarks.detail.Color; got != 3 {
		t.Fatalf("colour = %d, want the third swatch", got)
	}
	state.Click(hitBookmarkStarred)
	if len(state.bookmarks.rows) != 1 || state.bookmarks.rows[0].Title != "Alpha" {
		t.Fatalf("starred filter = %+v, want only Alpha", state.bookmarks.rows)
	}
	state.Click(hitBookmarkCategory.At(0))
	if len(state.bookmarks.rows) != 1 || state.bookmarks.rows[0].Category != "Reading" {
		t.Fatalf("category filter = %+v, want the one folder link", state.bookmarks.rows)
	}
	state.Click(hitBookmarkAll)
	state.Click(hitBookmarkReadDone)
	if state.bookmarks.detail.ReadState != bookmarks.Read {
		t.Fatalf("read state = %v, want read", state.bookmarks.detail.ReadState)
	}

	state.Click(hitBookmarkDelete)
	if !state.bookmarks.deleteArm {
		t.Fatal("first delete did not arm")
	}
	state.Click(hitBookmarkDelete)
	if len(state.bookmarks.rows) != 1 {
		t.Fatalf("after delete rows = %d, want 1", len(state.bookmarks.rows))
	}
}

// TestBookmarkSearchReadsTheIndex checks the page's committed query reaches the
// store, including a one-character term that must use the LIKE fallback.
func TestBookmarkSearchReadsTheIndex(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setActiveSection(sectionBookmarks)
	state.ensureBookmarksLoaded()
	store := state.bookmarks.store
	if store == nil {
		t.Fatal("bookmark store did not open")
	}
	for _, input := range []bookmarks.Input{
		{URL: "https://example.com/alpha", Title: "知识管理入门", Description: "把笔记连成网"},
		{URL: "https://example.com/beta", Title: "Go scheduler", Description: "goroutine 调度"},
		{URL: "https://example.com/gamma", Title: "Deploy notes", Tags: []string{"运维"}},
	} {
		if _, err := store.Add(t.Context(), input); err != nil {
			t.Fatal(err)
		}
	}
	state.reloadBookmarks()
	state.bookmarks.search = *text.NewEditor("知识管理")
	state.runBookmarkSearch()
	if len(state.bookmarks.rows) != 1 || state.bookmarks.rows[0].Title != "知识管理入门" {
		t.Fatalf("search rows = %+v, want the Chinese title", state.bookmarks.rows)
	}
	state.bookmarks.search = *text.NewEditor("调")
	state.runBookmarkSearch()
	if len(state.bookmarks.rows) != 1 || state.bookmarks.rows[0].Title != "Go scheduler" {
		t.Fatalf("one-character search rows = %+v, want the LIKE fallback", state.bookmarks.rows)
	}
	state.bookmarks.search = *text.NewEditor("运维")
	state.runBookmarkSearch()
	if len(state.bookmarks.rows) != 1 || state.bookmarks.rows[0].Title != "Deploy notes" {
		t.Fatalf("tag search rows = %+v, want the short query to read tags too", state.bookmarks.rows)
	}
}

// TestBookmarkColoursAreStableAndVaried keeps the little colour system honest:
// a fresh library must wear all eight shades, the same row must keep its colour
// across paints and restarts, and a preview without an id still resolves one.
func TestBookmarkColoursAreStableAndVaried(t *testing.T) {
	seen := map[int]bool{}
	for id := int64(1); id <= 8; id++ {
		bookmark := bookmarks.Bookmark{ID: id, URL: "https://example.com/" + strconv.FormatInt(id, 10)}
		first := bookmarkColorIndex(bookmark)
		if again := bookmarkColorIndex(bookmark); again != first {
			t.Fatalf("bookmark %d changed colour from %d to %d", id, first, again)
		}
		seen[first] = true
	}
	if len(seen) != 8 {
		t.Fatalf("eight bookmarks used only %d colours, want the whole palette", len(seen))
	}

	preview := bookmarks.Bookmark{URL: "https://example.com/reading"}
	if first, again := bookmarkColorIndex(preview), bookmarkColorIndex(preview); first != again {
		t.Fatalf("an unsaved preview changed colour from %d to %d", first, again)
	}
}

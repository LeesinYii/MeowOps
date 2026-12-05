package workbench

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"motty/internal/bookmarks"
	"motty/internal/i18n"
)

// bookmarksView is how the middle column shows the library: cards for browsing,
// rows for scanning a long list.
type bookmarksView uint8

const (
	bookmarksCards bookmarksView = iota
	bookmarksList
)

// bookmarksFilter is the top filter's choice. It is separate from a category:
// "重点" and "未读" cut across every folder.
type bookmarksFilter uint8

const (
	bookmarksAll bookmarksFilter = iota
	bookmarksStarred
	bookmarksUnread
)

// bookmarksPageState is the saved-link library's own state. The database is
// opened once and read on the window thread; a repaint never queries it.
type bookmarksPageState struct {
	store *bookmarks.Store

	loadErr string
	rows    []bookmarks.Bookmark
	cats    []bookmarks.Category
	tags    []string
	stats   bookmarks.Overview

	view   bookmarksView
	filter bookmarksFilter
	// category and tag are the left column's active cuts. Zero and empty mean
	// the whole library.
	category int64
	tag      string
	// query is what was submitted, not what is being typed. A list that
	// changes under every keystroke is a list that cannot be read.
	query     string
	search    text.Editor
	searchBox ui.Field
	bound     bool
	// limit is how many rows the list has asked for. It grows by one page at a
	// time, so an imported browser library opens quickly instead of blocking
	// the window on ten thousand rows.
	limit int

	// capture is the inline save row. Ctrl+K opens it from any page that is not
	// a terminal, which is where a reader is when a link arrives.
	capture      bool
	captureURL   text.Editor
	captureTitle text.Editor
	urlBox       ui.Field
	titleBox     ui.Field
	captureBound bool

	open      int64
	detail    bookmarks.Bookmark
	status    string
	tone      wikiTone
	deleteArm bool
	focusURL  bool
}

// bookmarkPageSize is one read's page. The list asks for another only when the
// reader presses the "more" row, so opening the page never waits on the whole
// library.
const bookmarkPageSize = bookmarks.DefaultLimit

func (state *State) bookmarksText(english, chinese string) string {
	switch state.language {
	case i18n.Chinese, i18n.TraditionalChinese:
		return chinese
	}
	return english
}

func (state *State) bookmarksRoot() string {
	return filepath.Join(filepath.Dir(state.options.StatePath), "bookmarks")
}

func (state *State) bookmarksDatabasePath() string {
	return filepath.Join(state.bookmarksRoot(), "bookmarks.db")
}

func (state *State) setBookmarkStatus(message string, tone wikiTone) {
	state.bookmarks.status, state.bookmarks.tone = message, tone
}

// ensureBookmarksLoaded opens the database once. A failure stays on the page as
// a sentence; pressing Refresh retries it.
func (state *State) ensureBookmarksLoaded() {
	view := &state.bookmarks
	if view.store != nil {
		return
	}
	store, err := bookmarks.Open(state.bookmarksDatabasePath())
	if err != nil {
		view.loadErr = err.Error()
		view.tone = wikiToneDanger
		return
	}
	view.store = store
	view.loadErr = ""
	state.reloadBookmarks()
}

// reloadBookmarks reads the current filter and keeps the open bookmark where it
// still belongs to the new list.
func (state *State) reloadBookmarks() {
	view := &state.bookmarks
	if view.store == nil {
		return
	}
	filter := bookmarks.Filter{Query: view.query, CategoryID: view.category, Tag: view.tag, Limit: view.limit}
	if filter.Limit <= 0 {
		filter.Limit = bookmarkPageSize
	}
	switch view.filter {
	case bookmarksStarred:
		value := true
		filter.Starred = &value
	case bookmarksUnread:
		value := bookmarks.Unread
		filter.ReadState = &value
	}
	rows, err := view.store.List(context.Background(), filter)
	if err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	categories, err := view.store.Categories(context.Background())
	if err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
	}
	tags, err := view.store.Tags(context.Background())
	if err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
	}
	stats, err := view.store.Overview(context.Background())
	if err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
	}
	view.rows, view.cats, view.tags, view.stats = rows, categories, tags, stats
	if state.bookmarkRowByID(view.open) < 0 {
		view.open = 0
		if len(rows) > 0 {
			view.open = rows[0].ID
		}
	}
	state.loadOpenBookmark()
}

func (state *State) bookmarkRowByID(id int64) int {
	for index, row := range state.bookmarks.rows {
		if row.ID == id {
			return index
		}
	}
	return -1
}

func (state *State) loadOpenBookmark() {
	view := &state.bookmarks
	index := state.bookmarkRowByID(view.open)
	if index < 0 {
		view.detail = bookmarks.Bookmark{}
		return
	}
	view.detail = view.rows[index]
}

// openBookmark selects a row without rereading the database: the list already
// carries every field the detail shows.
func (state *State) openBookmark(index int) {
	view := &state.bookmarks
	if index < 0 || index >= len(view.rows) {
		return
	}
	view.open = view.rows[index].ID
	view.detail = view.rows[index]
	view.deleteArm = false
}

func (state *State) bookmarkSearchField() *ui.Field {
	view := &state.bookmarks
	if !view.bound {
		view.searchBox.Bind(&view.search)
		view.bound = true
	}
	return &view.searchBox
}

func (state *State) bookmarkURLField() *ui.Field {
	view := &state.bookmarks
	if !view.captureBound {
		view.urlBox.Bind(&view.captureURL)
		view.titleBox.Bind(&view.captureTitle)
		view.captureBound = true
	}
	return &view.urlBox
}

func (state *State) bookmarkTitleField() *ui.Field {
	state.bookmarkURLField()
	return &state.bookmarks.titleBox
}

// runBookmarkSearch commits the box and rereads the list.
func (state *State) runBookmarkSearch() {
	state.bookmarks.query = strings.TrimSpace(state.bookmarks.search.String())
	state.bookmarks.limit = 0
	state.reloadBookmarks()
}

// openBookmarkCapture opens the inline save row and asks for the URL. It is also
// the Ctrl+K destination, so a link copied anywhere has one place to go.
func (state *State) openBookmarkCapture() {
	view := &state.bookmarks
	state.setActiveSection(sectionBookmarks)
	view.capture = true
	view.focusURL = true
	view.deleteArm = false
}

// saveBookmarkCapture reads the two fields and writes the link.
func (state *State) saveBookmarkCapture() {
	view := &state.bookmarks
	if view.store == nil {
		state.ensureBookmarksLoaded()
	}
	if view.store == nil {
		return
	}
	input := bookmarks.Input{
		URL:   strings.TrimSpace(view.captureURL.String()),
		Title: strings.TrimSpace(view.captureTitle.String()),
	}
	bookmark, err := view.store.Add(context.Background(), input)
	if err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	view.captureURL = *text.NewEditor("")
	view.captureTitle = *text.NewEditor("")
	view.capture = false
	view.query = ""
	view.search = *text.NewEditor("")
	view.filter, view.category, view.tag = bookmarksAll, 0, ""
	view.limit = 0
	state.reloadBookmarks()
	view.open = bookmark.ID
	state.loadOpenBookmark()
	state.setBookmarkStatus(state.bookmarksText("Saved.", "已收藏。"), wikiToneInfo)
	state.save()
}

// importBookmarks asks for a browser's exported HTML and writes its links.
func (state *State) importBookmarks() {
	view := &state.bookmarks
	if view.store == nil {
		state.ensureBookmarksLoaded()
	}
	if view.store == nil {
		return
	}
	paths, err := state.options.OpenFiles(app.OpenFileOptions{
		Title: state.bookmarksText("Choose a browser bookmark file", "选择浏览器书签文件"),
		Filters: []app.FileFilter{
			{Name: "Bookmarks HTML", Pattern: "*.html;*.htm"},
		},
	})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			state.setBookmarkStatus(err.Error(), wikiToneDanger)
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	result, err := view.store.ImportHTML(context.Background(), paths[0])
	if err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	view.limit = 0
	state.reloadBookmarks()
	state.setBookmarkStatus(state.bookmarksText(
		"Imported "+strconv.Itoa(result.Imported)+" links; "+strconv.Itoa(result.Skipped)+" already here.",
		"导入 "+strconv.Itoa(result.Imported)+" 条，已存在 "+strconv.Itoa(result.Skipped)+" 条。"), wikiToneInfo)
}

// openBookmarkLink sends the open link to the system browser. The store only
// accepts http and https, but the check is repeated here because the row's URL
// came from a file a user can edit.
func (state *State) openBookmarkLink() {
	view := &state.bookmarks
	if view.open == 0 {
		return
	}
	parsed, err := url.Parse(strings.TrimSpace(view.detail.URL))
	if err != nil || parsed.Host == "" ||
		(strings.ToLower(parsed.Scheme) != "http" && strings.ToLower(parsed.Scheme) != "https") {
		state.setBookmarkStatus(state.bookmarksText("This link is not a web address.", "这个链接不是网页地址。"), wikiToneDanger)
		return
	}
	if state.options.OpenURL == nil {
		state.setBookmarkStatus(state.bookmarksText("No browser is available.", "没有可用的浏览器。"), wikiToneDanger)
		return
	}
	if err := view.store.RecordVisit(context.Background(), view.open); err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
	}
	if err := state.options.OpenURL(parsed.String()); err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	state.reloadBookmarks()
}

func (state *State) setBookmarkRead(read bookmarks.ReadState) {
	view := &state.bookmarks
	if view.store == nil || view.open == 0 {
		return
	}
	if err := view.store.SetReadState(context.Background(), view.open, read); err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	state.reloadBookmarks()
}

func (state *State) setBookmarkColor(color int) {
	view := &state.bookmarks
	if view.store == nil || view.open == 0 {
		return
	}
	if err := view.store.SetColor(context.Background(), view.open, color); err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	state.reloadBookmarks()
}

func (state *State) toggleBookmarkStar() {
	view := &state.bookmarks
	if view.store == nil || view.open == 0 {
		return
	}
	starred := !view.detail.Starred
	if err := view.store.SetStarred(context.Background(), view.open, starred); err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	state.reloadBookmarks()
	if starred {
		state.setBookmarkStatus(state.bookmarksText("Marked as important.", "已标为重点。"), wikiToneInfo)
	} else {
		state.setBookmarkStatus(state.bookmarksText("Important mark removed.", "已取消重点。"), wikiToneInfo)
	}
}

// deleteBookmark is two presses, not a dialog: the first arms, the second
// deletes. A library row is easy to misclick and hard to restore.
func (state *State) deleteBookmark() {
	view := &state.bookmarks
	if view.store == nil || view.open == 0 {
		return
	}
	if !view.deleteArm {
		view.deleteArm = true
		state.setBookmarkStatus(state.bookmarksText("Press Delete again to remove this link.", "再按一次删除，确认移除这条收藏。"), wikiToneWarning)
		return
	}
	if err := view.store.Delete(context.Background(), view.open); err != nil {
		state.setBookmarkStatus(err.Error(), wikiToneDanger)
		return
	}
	view.open, view.detail, view.deleteArm = 0, bookmarks.Bookmark{}, false
	state.reloadBookmarks()
	state.setBookmarkStatus(state.bookmarksText("Removed.", "已删除。"), wikiToneInfo)
}

// isBookmarksHit reports whether an identity belongs to the library page.
func (state *State) isBookmarksHit(id gfx.ID) bool {
	switch id {
	case hitBookmarkSearch, hitBookmarkImport, hitBookmarkCapture, hitBookmarkURL,
		hitBookmarkTitle, hitBookmarkSave, hitBookmarkOpen, hitBookmarkStar,
		hitBookmarkDelete, hitBookmarkReadUnread, hitBookmarkReadDoing,
		hitBookmarkReadDone, hitBookmarkViewCards, hitBookmarkViewList,
		hitBookmarkAll, hitBookmarkStarred, hitBookmarkUnread, hitBookmarkRefresh,
		hitBookmarkMore:
		return true
	}
	scope := id.Scope()
	return scope == hitBookmarkCategory || scope == hitBookmarkTag ||
		scope == hitBookmarkCard || scope == hitBookmarkListRow || scope == hitBookmarkColor
}

// clickBookmarks opens a link or runs one of the page's controls.
func (state *State) clickBookmarks(id gfx.ID) {
	state.clearBroadcast()
	view := &state.bookmarks
	switch {
	case id == hitBookmarks:
		state.setActiveSection(sectionBookmarks)
		state.ensureBookmarksLoaded()
	case id == hitBookmarkSearch:
		// The field's own press only focuses it.
	case id == hitBookmarkImport:
		state.importBookmarks()
	case id == hitBookmarkCapture:
		view.capture = !view.capture
		view.focusURL = view.capture
	case id == hitBookmarkSave:
		state.saveBookmarkCapture()
	case id == hitBookmarkRefresh:
		view.loadErr = ""
		if view.store == nil {
			state.ensureBookmarksLoaded()
		} else {
			state.reloadBookmarks()
		}
	case id == hitBookmarkOpen:
		state.openBookmarkLink()
	case id == hitBookmarkStar:
		state.toggleBookmarkStar()
	case id == hitBookmarkDelete:
		state.deleteBookmark()
	case id == hitBookmarkReadUnread:
		state.setBookmarkRead(bookmarks.Unread)
	case id == hitBookmarkReadDoing:
		state.setBookmarkRead(bookmarks.Reading)
	case id == hitBookmarkReadDone:
		state.setBookmarkRead(bookmarks.Read)
	case id == hitBookmarkViewCards:
		view.view = bookmarksCards
	case id == hitBookmarkViewList:
		view.view = bookmarksList
	case id == hitBookmarkMore:
		view.limit += bookmarkPageSize
		state.reloadBookmarks()
	case id == hitBookmarkAll:
		view.filter, view.category, view.tag, view.limit = bookmarksAll, 0, "", 0
		state.reloadBookmarks()
	case id == hitBookmarkStarred:
		view.filter, view.category, view.tag, view.limit = bookmarksStarred, 0, "", 0
		state.reloadBookmarks()
	case id == hitBookmarkUnread:
		view.filter, view.category, view.tag, view.limit = bookmarksUnread, 0, "", 0
		state.reloadBookmarks()
	case id.Scope() == hitBookmarkCategory:
		index := item(id)
		if index >= 0 && index < len(view.cats) {
			view.category, view.filter, view.tag, view.limit = view.cats[index].ID, bookmarksAll, "", 0
			state.reloadBookmarks()
		}
	case id.Scope() == hitBookmarkTag:
		index := item(id)
		if index >= 0 && index < len(view.tags) {
			view.tag, view.filter, view.category, view.limit = view.tags[index], bookmarksAll, 0, 0
			state.reloadBookmarks()
		}
	case id.Scope() == hitBookmarkColor:
		index := item(id)
		if index >= 0 && index < bookmarks.ColorSlots {
			state.setBookmarkColor(index + 1)
		}
	case id.Scope() == hitBookmarkCard || id.Scope() == hitBookmarkListRow:
		state.openBookmark(item(id))
	}
}

// bookmarksKey owns the page's keyboard, including the global Ctrl+K that
// opens quick capture from another page. A terminal keeps its own Ctrl+K, so
// the shortcut does not steal the shell's line editing.
func (state *State) bookmarksKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if state.modal != modalNone || state.terminalPage() {
		return gfx.EventResult{}, false
	}
	chord := event.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta) != 0 &&
		event.Modifiers&(gfx.ModifierAlt|gfx.ModifierShift) == 0
	if chord && event.Key == gfx.Key('k') && !event.Release {
		state.ensureBookmarksLoaded()
		state.openBookmarkCapture()
		return gfx.EventResult{Handled: true, Repaint: true, Focus: hitBookmarkURL}, true
	}
	if state.activeSection != sectionBookmarks {
		return gfx.EventResult{}, false
	}
	view := &state.bookmarks
	switch event.Key {
	case gfx.KeyEnter:
		if event.Repeat {
			return gfx.EventResult{}, false
		}
		switch event.Target {
		case hitBookmarkSearch:
			state.runBookmarkSearch()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		case hitBookmarkURL, hitBookmarkTitle:
			state.saveBookmarkCapture()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	case gfx.KeyEscape:
		if event.Repeat {
			return gfx.EventResult{}, false
		}
		if view.capture {
			view.capture = false
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		if view.deleteArm {
			view.deleteArm = false
			state.setBookmarkStatus("", wikiToneQuiet)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	case gfx.KeyUp, gfx.KeyDown:
		if event.Repeat || len(view.rows) == 0 {
			return gfx.EventResult{}, false
		}
		if event.Target != hitBookmarkSearch && event.Target.Scope() != hitBookmarkCard &&
			event.Target.Scope() != hitBookmarkListRow {
			return gfx.EventResult{}, false
		}
		step := 1
		if event.Key == gfx.KeyUp {
			step = -1
		}
		current := state.bookmarkRowByID(view.open)
		next := current + step
		if next < 0 {
			next = 0
		}
		if next >= len(view.rows) {
			next = len(view.rows) - 1
		}
		state.openBookmark(next)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

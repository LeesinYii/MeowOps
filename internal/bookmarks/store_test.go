package bookmarks

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "bookmarks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestAddSearchTagsAndStar(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	first, err := store.Add(ctx, Input{
		URL:         "https://example.com/a",
		Title:       "一个中文标题",
		Description: "讲的是本地收藏与搜索",
		Tags:        []string{"工具", "本地"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Tags) != 2 {
		t.Fatalf("tags = %v, want two", first.Tags)
	}
	if _, err := store.Add(ctx, Input{
		URL:   "https://example.com/b",
		Title: "Second",
		Tags:  []string{"工具"},
	}); err != nil {
		t.Fatal(err)
	}

	// The trigram index must match a Chinese word without segmentation.
	hits, err := store.List(ctx, Filter{Query: "收藏"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != first.ID {
		t.Fatalf("search = %+v, want the first bookmark", hits)
	}
	if err := store.SetStarred(ctx, first.ID, true); err != nil {
		t.Fatal(err)
	}
	starred, err := store.List(ctx, Filter{Tag: "工具", Starred: boolPointer(true)})
	if err != nil {
		t.Fatal(err)
	}
	if len(starred) != 1 || starred[0].ID != first.ID {
		t.Fatalf("starred filter = %+v", starred)
	}
	if err := store.SetReadState(ctx, first.ID, Read); err != nil {
		t.Fatal(err)
	}
	overview, err := store.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if overview.Total != 2 || overview.Starred != 1 || overview.Reading != 0 {
		t.Fatalf("overview = %+v", overview)
	}
}

func TestImportHTMLKeepsFoldersAndSkipsDuplicates(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	body := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
<DT><H3>开发工具</H3>
<DL><p>
<DT><A HREF="https://go.dev/doc/" ADD_DATE="1700000000">Go Documentation</DT>
<DT><A HREF="https://github.com/" ADD_DATE="1700000001">GitHub &amp; code</DT>
</DL><p>
</DL><p>`
	result, err := store.ImportHTMLData(ctx, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if result.Imported != 2 || result.Categories != 1 {
		t.Fatalf("import = %+v", result)
	}
	again, err := store.ImportHTMLData(ctx, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if again.Imported != 0 || again.Skipped != 2 {
		t.Fatalf("second import = %+v", again)
	}
	categories, err := store.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 1 || categories[0].Name != "开发工具" || categories[0].Count != 2 {
		t.Fatalf("categories = %+v", categories)
	}
	hits, err := store.List(ctx, Filter{Query: "Documentation"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Title != "Go Documentation" {
		t.Fatalf("imported search = %+v", hits)
	}
}

func boolPointer(value bool) *bool { return &value }

func TestSetColorSurvivesReopen(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	bookmark, err := store.Add(ctx, Input{URL: "https://example.com/color", Title: "Colour"})
	if err != nil {
		t.Fatal(err)
	}
	if bookmark.Color != 0 {
		t.Fatalf("new bookmark colour = %d, want automatic zero", bookmark.Color)
	}
	if err := store.SetColor(ctx, bookmark.ID, 5); err != nil {
		t.Fatal(err)
	}
	read, err := store.Get(ctx, bookmark.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Color != 5 {
		t.Fatalf("colour = %d, want 5", read.Color)
	}
	if err := store.SetColor(ctx, bookmark.ID, ColorSlots+1); err == nil {
		t.Fatal("out-of-range colour was accepted")
	}
}

func TestOpenAddsColorColumnToOldLibrary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE bookmarks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		url TEXT NOT NULL UNIQUE,
		title TEXT NOT NULL DEFAULT '',
		site TEXT NOT NULL DEFAULT '',
		description TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		category_id INTEGER NOT NULL DEFAULT 0,
		read_state TEXT NOT NULL DEFAULT 'unread',
		starred INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		visited_at INTEGER NOT NULL DEFAULT 0,
		visit_count INTEGER NOT NULL DEFAULT 0,
		http_status INTEGER NOT NULL DEFAULT 0,
		checked_at INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO bookmarks (url, title, created_at) VALUES (?, ?, ?)`,
		"https://example.com/old", "Old link", 1700000000); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bookmark, err := store.Get(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if bookmark.Color != 0 {
		t.Fatalf("old bookmark colour = %d, want automatic zero", bookmark.Color)
	}
	if err := store.SetColor(context.Background(), bookmark.ID, 4); err != nil {
		t.Fatalf("old library cannot store a colour: %v", err)
	}
}

// Package bookmarks is the local bookmark library: links a reader wants to
// come back to, with the categories, tags and reading state that make a list of
// links searchable rather than a pile.
//
// The store is deliberately separate from the assistant and the Wiki. A
// bookmark is the reader's own material and must survive either of those
// features being rebuilt or switched off.
package bookmarks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// ReadState is how far the reader has got with a bookmark.
type ReadState uint8

const (
	Unread ReadState = iota
	Reading
	Read
)

func (state ReadState) String() string {
	switch state {
	case Reading:
		return "reading"
	case Read:
		return "read"
	default:
		return "unread"
	}
}

// ReadStateFromString reads a value saved in the database. An unknown value is
// unread rather than an error: a file from a newer build must still open.
func ReadStateFromString(value string) ReadState {
	switch strings.TrimSpace(value) {
	case "reading":
		return Reading
	case "read":
		return Read
	default:
		return Unread
	}
}

// ColorSlots is how many tints a bookmark may wear. Zero means the store
// assigns one from the bookmark's id; 1..ColorSlots are the reader's own pick.
const ColorSlots = 8

// Bookmark is one saved link.
type Bookmark struct {
	ID          int64
	URL         string
	Title       string
	Site        string
	Description string
	Note        string
	CategoryID  int64
	Category    string
	ReadState   ReadState
	Starred     bool
	Color       int
	CreatedAt   time.Time
	VisitedAt   time.Time
	VisitCount  int
	HTTPStatus  int
	CheckedAt   time.Time
	Tags        []string
}

// Category is one folder in the library. Categories are flat in the first
// release; nesting is a tree the reader can add later without changing the
// stored shape.
type Category struct {
	ID    int64
	Name  string
	Count int
}

// Overview is the few numbers that say whether the library is worth opening.
type Overview struct {
	Total    int
	Unread   int
	Starred  int
	Reading  int
	Tags     int
	Broken   int
	LastSave time.Time
}

// Input is what a caller must give to save a link. The rest is derived.
type Input struct {
	URL         string
	Title       string
	Description string
	Note        string
	CategoryID  int64
	Tags        []string
	Color       int
}

// Filter narrows a list. Zero values mean "no restriction"; Limit 0 means the
// store's default page size.
type Filter struct {
	Query      string
	CategoryID int64
	Tag        string
	Starred    *bool
	ReadState  *ReadState
	Limit      int
	Offset     int
}

// DefaultLimit is how many rows one list read returns. The page can ask for
// more, but a reader does not scroll through ten thousand links.
const DefaultLimit = 200

// Store is the bookmark database. It is safe for the window thread's
// synchronous reads; no goroutine shares it.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens or creates the bookmark database at path.
func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("bookmarks: database path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("bookmarks: make database folder: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("bookmarks: open database: %w", err)
	}
	// One connection keeps a write and the list that follows it on the same
	// SQLite snapshot. The page does not run concurrent writers.
	db.SetMaxOpenConns(1)
	store := &Store{db: db, path: path}
	if err := store.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := store.ensureSearchIndex(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

// Close closes the database.
func (store *Store) Close() error {
	if store == nil || store.db == nil {
		return nil
	}
	return store.db.Close()
}

// Path is where the database lives, for diagnostics and backups.
func (store *Store) Path() string { return store.path }

func (store *Store) migrate(ctx context.Context) error {
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
	}
	for _, statement := range pragmas {
		if _, err := store.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("bookmarks: %s: %w", statement, err)
		}
	}
	schema := []string{
		`CREATE TABLE IF NOT EXISTS categories (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE,
			position INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS bookmarks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			url TEXT NOT NULL UNIQUE,
			title TEXT NOT NULL DEFAULT '',
			site TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL DEFAULT '',
			category_id INTEGER NOT NULL DEFAULT 0,
			read_state TEXT NOT NULL DEFAULT 'unread',
			starred INTEGER NOT NULL DEFAULT 0,
			color INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			visited_at INTEGER NOT NULL DEFAULT 0,
			visit_count INTEGER NOT NULL DEFAULT 0,
			http_status INTEGER NOT NULL DEFAULT 0,
			checked_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS bookmarks_created ON bookmarks(created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS bookmarks_category ON bookmarks(category_id)`,
		`CREATE INDEX IF NOT EXISTS bookmarks_starred ON bookmarks(starred, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS tags (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE
		)`,
		`CREATE TABLE IF NOT EXISTS bookmark_tags (
			bookmark_id INTEGER NOT NULL REFERENCES bookmarks(id) ON DELETE CASCADE,
			tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
			PRIMARY KEY (bookmark_id, tag_id)
		)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS bookmark_fts USING fts5(
			bookmark_id UNINDEXED,
			title,
			description,
			url,
			note,
			tags,
			tokenize='trigram'
		)`,
	}
	for _, statement := range schema {
		if _, err := store.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("bookmarks: migrate: %w", err)
		}
	}
	if err := store.ensureColorColumn(ctx); err != nil {
		return err
	}
	return nil
}

// ensureColorColumn upgrades a library created before the reader could pick a
// tint. CREATE TABLE IF NOT EXISTS does not add columns to an existing table,
// so the column is checked and added separately.
func (store *Store) ensureColorColumn(ctx context.Context) error {
	rows, err := store.db.QueryContext(ctx, `PRAGMA table_info(bookmarks)`)
	if err != nil {
		return fmt.Errorf("bookmarks: inspect color column: %w", err)
	}
	defer rows.Close()
	hasColor := false
	for rows.Next() {
		var (
			columnID, notNull, primaryKey int
			name, columnType              string
			defaultValue                  sql.NullString
		)
		if err := rows.Scan(&columnID, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return fmt.Errorf("bookmarks: inspect color column: %w", err)
		}
		if name == "color" {
			hasColor = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("bookmarks: inspect color column: %w", err)
	}
	if hasColor {
		return nil
	}
	if _, err := store.db.ExecContext(ctx, `ALTER TABLE bookmarks ADD COLUMN color INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("bookmarks: add color column: %w", err)
	}
	return nil
}

// Add saves one link. The URL is the identity: adding a link already in the
// library returns the stored row rather than a duplicate.
func (store *Store) Add(ctx context.Context, input Input) (Bookmark, error) {
	bookmark, err := normalizeInput(input)
	if err != nil {
		return Bookmark{}, err
	}
	now := time.Now().Unix()
	result, err := store.db.ExecContext(ctx, `
		INSERT INTO bookmarks (url, title, site, description, note, category_id, color, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(url) DO NOTHING`,
		bookmark.URL, bookmark.Title, bookmark.Site, bookmark.Description, bookmark.Note,
		bookmark.CategoryID, bookmark.Color, now)
	if err != nil {
		return Bookmark{}, fmt.Errorf("bookmarks: add: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		existing, err := store.GetByURL(ctx, bookmark.URL)
		if err != nil {
			return Bookmark{}, err
		}
		return existing, nil
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Bookmark{}, fmt.Errorf("bookmarks: add: %w", err)
	}
	if err := store.SetTags(ctx, id, bookmark.Tags); err != nil {
		return Bookmark{}, err
	}
	return store.Get(ctx, id)
}

// Get reads one bookmark by id.
func (store *Store) Get(ctx context.Context, id int64) (Bookmark, error) {
	row := store.db.QueryRowContext(ctx, bookmarkSelect+` WHERE b.id = ?`, id)
	bookmark, err := scanBookmark(row)
	if err != nil {
		return Bookmark{}, err
	}
	tags, err := store.bookmarkTags(ctx, bookmark.ID)
	if err != nil {
		return Bookmark{}, err
	}
	bookmark.Tags = tags
	return bookmark, nil
}

// GetByURL reads one bookmark by its URL.
func (store *Store) GetByURL(ctx context.Context, address string) (Bookmark, error) {
	row := store.db.QueryRowContext(ctx, bookmarkSelect+` WHERE b.url = ?`, strings.TrimSpace(address))
	bookmark, err := scanBookmark(row)
	if err != nil {
		return Bookmark{}, err
	}
	tags, err := store.bookmarkTags(ctx, bookmark.ID)
	if err != nil {
		return Bookmark{}, err
	}
	bookmark.Tags = tags
	return bookmark, nil
}

const bookmarkSelect = `SELECT b.id, b.url, b.title, b.site, b.description, b.note, b.category_id,
	COALESCE(c.name, ''), b.read_state, b.starred, b.color, b.created_at, b.visited_at,
	b.visit_count, b.http_status, b.checked_at
	FROM bookmarks b LEFT JOIN categories c ON c.id = b.category_id`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanBookmark(row rowScanner) (Bookmark, error) {
	var (
		bookmark                          Bookmark
		readState                         string
		starred                           int
		created, visited, checked         int64
		categoryID                        sql.NullInt64
		category, site, description, note sql.NullString
	)
	err := row.Scan(
		&bookmark.ID, &bookmark.URL, &bookmark.Title, &site, &description, &note,
		&categoryID, &category, &readState, &starred, &bookmark.Color, &created, &visited,
		&bookmark.VisitCount, &bookmark.HTTPStatus, &checked,
	)
	if err != nil {
		return Bookmark{}, err
	}
	bookmark.Site = site.String
	bookmark.Description = description.String
	bookmark.Note = note.String
	bookmark.CategoryID = categoryID.Int64
	bookmark.Category = category.String
	bookmark.ReadState = ReadStateFromString(readState)
	bookmark.Starred = starred != 0
	bookmark.CreatedAt = unixTime(created)
	bookmark.VisitedAt = unixTime(visited)
	bookmark.CheckedAt = unixTime(checked)
	return bookmark, nil
}

func unixTime(value int64) time.Time {
	if value <= 0 {
		return time.Time{}
	}
	return time.Unix(value, 0)
}

// List reads a filtered page. It is the one read the page makes; the result
// carries tags so a row does not need a second query.
func (store *Store) List(ctx context.Context, filter Filter) ([]Bookmark, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > 500 {
		limit = 500
	}
	where, args := filterSQL(filter)
	order := ` ORDER BY b.created_at DESC, b.id DESC`
	rows, err := store.db.QueryContext(ctx, bookmarkSelect+where+order+` LIMIT ? OFFSET ?`,
		append(args, limit, max(filter.Offset, 0))...)
	if err != nil {
		return nil, fmt.Errorf("bookmarks: list: %w", err)
	}
	defer rows.Close()
	result := make([]Bookmark, 0, limit)
	for rows.Next() {
		bookmark, err := scanBookmark(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, bookmark)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("bookmarks: list: %w", err)
	}
	if err := store.attachTags(ctx, result); err != nil {
		return nil, err
	}
	return result, nil
}

// filterSQL builds the WHERE clause and its arguments. A query of three runes
// or more goes through FTS5; shorter queries fall back to LIKE, because the
// trigram tokenizer cannot match a one- or two-character word.
func filterSQL(filter Filter) (string, []any) {
	var clauses []string
	var args []any
	query := strings.TrimSpace(filter.Query)
	if query != "" {
		if len([]rune(query)) >= 3 {
			quoted := `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
			clauses = append(clauses, `b.id IN (SELECT CAST(bookmark_id AS INTEGER) FROM bookmark_fts WHERE bookmark_fts MATCH ?)`)
			args = append(args, quoted)
		} else {
			like := "%" + query + "%"
			clauses = append(clauses, `(b.title LIKE ? OR b.url LIKE ? OR b.description LIKE ? OR b.note LIKE ?
				OR EXISTS (SELECT 1 FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
					WHERE bt.bookmark_id = b.id AND t.name LIKE ?))`)
			args = append(args, like, like, like, like, like)
		}
	}
	if filter.CategoryID > 0 {
		clauses = append(clauses, `b.category_id = ?`)
		args = append(args, filter.CategoryID)
	}
	if strings.TrimSpace(filter.Tag) != "" {
		clauses = append(clauses, `EXISTS (
			SELECT 1 FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
			WHERE bt.bookmark_id = b.id AND t.name = ? COLLATE NOCASE)`)
		args = append(args, strings.TrimSpace(filter.Tag))
	}
	if filter.Starred != nil {
		if *filter.Starred {
			clauses = append(clauses, `b.starred = 1`)
		} else {
			clauses = append(clauses, `b.starred = 0`)
		}
	}
	if filter.ReadState != nil {
		clauses = append(clauses, `b.read_state = ?`)
		args = append(args, filter.ReadState.String())
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func (store *Store) bookmarkTags(ctx context.Context, id int64) ([]string, error) {
	rows, err := store.db.QueryContext(ctx, `
		SELECT t.name FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
		WHERE bt.bookmark_id = ? ORDER BY t.name COLLATE NOCASE`, id)
	if err != nil {
		return nil, fmt.Errorf("bookmarks: read tags: %w", err)
	}
	defer rows.Close()
	var tags []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tags = append(tags, name)
	}
	return tags, rows.Err()
}

func (store *Store) attachTags(ctx context.Context, items []Bookmark) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]any, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := store.db.QueryContext(ctx, `
		SELECT bt.bookmark_id, t.name FROM bookmark_tags bt JOIN tags t ON t.id = bt.tag_id
		WHERE bt.bookmark_id IN (`+placeholders+`) ORDER BY t.name COLLATE NOCASE`, ids...)
	if err != nil {
		return fmt.Errorf("bookmarks: read tags: %w", err)
	}
	defer rows.Close()
	byID := make(map[int64][]string, len(items))
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		byID[id] = append(byID[id], name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for index := range items {
		items[index].Tags = byID[items[index].ID]
	}
	return nil
}

// SetTags replaces a bookmark's tags. Empty names are dropped and case
// duplicates collapse, so a tag typed twice does not appear twice.
func (store *Store) SetTags(ctx context.Context, id int64, names []string) error {
	names = normalizeTags(names)
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("bookmarks: set tags: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM bookmark_tags WHERE bookmark_id = ?`, id); err != nil {
		return fmt.Errorf("bookmarks: set tags: %w", err)
	}
	for _, name := range names {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tags(name) VALUES (?) ON CONFLICT(name) DO NOTHING`, name); err != nil {
			return fmt.Errorf("bookmarks: set tags: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO bookmark_tags(bookmark_id, tag_id)
			SELECT ?, id FROM tags WHERE name = ? COLLATE NOCASE`, id, name); err != nil {
			return fmt.Errorf("bookmarks: set tags: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("bookmarks: set tags: %w", err)
	}
	return store.refreshFTS(ctx, id)
}

// SetStarred writes the reader's own mark.
func (store *Store) SetStarred(ctx context.Context, id int64, starred bool) error {
	_, err := store.db.ExecContext(ctx, `UPDATE bookmarks SET starred = ? WHERE id = ?`, boolInt(starred), id)
	if err != nil {
		return fmt.Errorf("bookmarks: set star: %w", err)
	}
	return nil
}

// SetReadState writes how far the reader has got.
func (store *Store) SetReadState(ctx context.Context, id int64, state ReadState) error {
	_, err := store.db.ExecContext(ctx, `UPDATE bookmarks SET read_state = ? WHERE id = ?`, state.String(), id)
	if err != nil {
		return fmt.Errorf("bookmarks: set read state: %w", err)
	}
	return nil
}

// SetColor writes the reader's own tint pick. Zero returns the bookmark to the
// automatic colour that follows its id.
func (store *Store) SetColor(ctx context.Context, id int64, color int) error {
	if color < 0 || color > ColorSlots {
		return fmt.Errorf("bookmarks: colour %d is outside 0..%d", color, ColorSlots)
	}
	_, err := store.db.ExecContext(ctx, `UPDATE bookmarks SET color = ? WHERE id = ?`, color, id)
	if err != nil {
		return fmt.Errorf("bookmarks: set color: %w", err)
	}
	return nil
}

// Update rewrites the editable fields of a bookmark. The URL is not editable
// here: it is the identity, and changing it would orphan the row's history.
func (store *Store) Update(ctx context.Context, id int64, input Input) (Bookmark, error) {
	bookmark, err := normalizeInput(input)
	if err != nil {
		return Bookmark{}, err
	}
	_, err = store.db.ExecContext(ctx, `
		UPDATE bookmarks SET title = ?, description = ?, note = ?, category_id = ?
		WHERE id = ?`,
		bookmark.Title, bookmark.Description, bookmark.Note, bookmark.CategoryID, id)
	if err != nil {
		return Bookmark{}, fmt.Errorf("bookmarks: update: %w", err)
	}
	if err := store.SetTags(ctx, id, bookmark.Tags); err != nil {
		return Bookmark{}, err
	}
	return store.Get(ctx, id)
}

// Delete removes one bookmark and its tags.
func (store *Store) Delete(ctx context.Context, id int64) error {
	if _, err := store.db.ExecContext(ctx, `DELETE FROM bookmark_fts WHERE CAST(bookmark_id AS INTEGER) = ?`, id); err != nil {
		return fmt.Errorf("bookmarks: delete: %w", err)
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM bookmarks WHERE id = ?`, id); err != nil {
		return fmt.Errorf("bookmarks: delete: %w", err)
	}
	return nil
}

// RecordVisit notes that a link was opened, without pretending a failed page
// said anything about its health.
func (store *Store) RecordVisit(ctx context.Context, id int64) error {
	_, err := store.db.ExecContext(ctx, `
		UPDATE bookmarks SET visit_count = visit_count + 1, visited_at = ? WHERE id = ?`,
		time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("bookmarks: record visit: %w", err)
	}
	return nil
}

// SetHealth records the result of a link check. zero means the check did not
// reach a server.
func (store *Store) SetHealth(ctx context.Context, id int64, status int) error {
	_, err := store.db.ExecContext(ctx, `UPDATE bookmarks SET http_status = ?, checked_at = ? WHERE id = ?`,
		status, time.Now().Unix(), id)
	if err != nil {
		return fmt.Errorf("bookmarks: set health: %w", err)
	}
	return nil
}

// Categories lists the folders with their bookmark counts.
func (store *Store) Categories(ctx context.Context) ([]Category, error) {
	rows, err := store.db.QueryContext(ctx, `
		SELECT c.id, c.name, COUNT(b.id)
		FROM categories c LEFT JOIN bookmarks b ON b.category_id = c.id
		GROUP BY c.id, c.name, c.position
		ORDER BY c.position, c.name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("bookmarks: categories: %w", err)
	}
	defer rows.Close()
	var result []Category
	for rows.Next() {
		var category Category
		if err := rows.Scan(&category.ID, &category.Name, &category.Count); err != nil {
			return nil, err
		}
		result = append(result, category)
	}
	return result, rows.Err()
}

// AddCategory creates a folder or returns the existing one by name.
func (store *Store) AddCategory(ctx context.Context, name string) (Category, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Category{}, errors.New("bookmarks: category name is empty")
	}
	now := time.Now().Unix()
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO categories(name, position, created_at)
		VALUES (?, (SELECT COALESCE(MAX(position) + 1, 0) FROM categories), ?)
		ON CONFLICT(name) DO NOTHING`, name, now); err != nil {
		return Category{}, fmt.Errorf("bookmarks: add category: %w", err)
	}
	var id int64
	if err := store.db.QueryRowContext(ctx, `SELECT id FROM categories WHERE name = ? COLLATE NOCASE`, name).Scan(&id); err != nil {
		return Category{}, fmt.Errorf("bookmarks: read category: %w", err)
	}
	return Category{ID: id, Name: name}, nil
}

// DeleteCategory removes an empty folder. A folder still holding links is left
// alone: deleting it would silently move the links somewhere they were not.
func (store *Store) DeleteCategory(ctx context.Context, id int64) error {
	var count int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks WHERE category_id = ?`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("bookmarks: category still holds %d links", count)
	}
	_, err := store.db.ExecContext(ctx, `DELETE FROM categories WHERE id = ?`, id)
	return err
}

// Tags lists all tags with their bookmark counts.
func (store *Store) Tags(ctx context.Context) ([]string, error) {
	rows, err := store.db.QueryContext(ctx, `
		SELECT t.name FROM tags t
		JOIN bookmark_tags bt ON bt.tag_id = t.id
		GROUP BY t.id, t.name
		ORDER BY COUNT(bt.bookmark_id) DESC, t.name COLLATE NOCASE`)
	if err != nil {
		return nil, fmt.Errorf("bookmarks: tags: %w", err)
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		result = append(result, name)
	}
	return result, rows.Err()
}

// Overview counts the states the header shows.
func (store *Store) Overview(ctx context.Context) (Overview, error) {
	var overview Overview
	err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*),
			COALESCE(SUM(CASE WHEN read_state = 'unread' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN starred = 1 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN read_state = 'reading' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN http_status >= 400 THEN 1 ELSE 0 END), 0)
		FROM bookmarks`).Scan(&overview.Total, &overview.Unread, &overview.Starred, &overview.Reading, &overview.Broken)
	if err != nil {
		return Overview{}, fmt.Errorf("bookmarks: overview: %w", err)
	}
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT tag_id) FROM bookmark_tags`).Scan(&overview.Tags); err != nil {
		return Overview{}, err
	}
	return overview, nil
}

// ensureSearchIndex fills the FTS table for a database written before the
// index existed, or for rows restored from another machine. It is cheap on every
// other open: one count and one count.
func (store *Store) ensureSearchIndex(ctx context.Context) error {
	var bookmarks, indexed int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks`).Scan(&bookmarks); err != nil {
		return fmt.Errorf("bookmarks: count: %w", err)
	}
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmark_fts`).Scan(&indexed); err != nil {
		return fmt.Errorf("bookmarks: count search: %w", err)
	}
	if bookmarks == 0 || indexed >= bookmarks {
		return nil
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM bookmark_fts`); err != nil {
		return fmt.Errorf("bookmarks: rebuild search: %w", err)
	}
	rows, err := store.db.QueryContext(ctx, `SELECT id FROM bookmarks ORDER BY id`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := store.refreshFTS(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (store *Store) refreshFTS(ctx context.Context, id int64) error {
	bookmark, err := store.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := store.db.ExecContext(ctx, `DELETE FROM bookmark_fts WHERE CAST(bookmark_id AS INTEGER) = ?`, id); err != nil {
		return fmt.Errorf("bookmarks: refresh search: %w", err)
	}
	_, err = store.db.ExecContext(ctx, `
		INSERT INTO bookmark_fts(bookmark_id, title, description, url, note, tags)
		VALUES (?, ?, ?, ?, ?, ?)`,
		bookmark.ID, bookmark.Title, bookmark.Description, bookmark.URL, bookmark.Note,
		strings.Join(bookmark.Tags, " "))
	if err != nil {
		return fmt.Errorf("bookmarks: refresh search: %w", err)
	}
	return nil
}

func normalizeInput(input Input) (Bookmark, error) {
	address := strings.TrimSpace(input.URL)
	parsed, err := url.Parse(address)
	if err != nil {
		return Bookmark{}, fmt.Errorf("bookmarks: invalid URL: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return Bookmark{}, errors.New("bookmarks: only http and https links can be saved")
	}
	if parsed.Host == "" {
		return Bookmark{}, errors.New("bookmarks: the link has no host")
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = parsed.Host
	}
	site := parsed.Host
	color := input.Color
	if color < 0 || color > ColorSlots {
		color = 0
	}
	return Bookmark{
		URL:         parsed.String(),
		Title:       title,
		Site:        site,
		Description: strings.TrimSpace(input.Description),
		Note:        strings.TrimSpace(input.Note),
		CategoryID:  input.CategoryID,
		Tags:        normalizeTags(input.Tags),
		Color:       color,
	}, nil
}

func normalizeTags(names []string) []string {
	seen := make(map[string]bool, len(names))
	result := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, name)
	}
	return result
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

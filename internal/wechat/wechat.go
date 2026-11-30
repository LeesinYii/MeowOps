// Package wechat keeps a local, read-only archive of a WeChat export.
//
// The package deliberately owns no WeChat process, key or decryption logic.
// It imports the verified output of the external exporter into one SQLite
// database that the workbench can query without touching the original data.
package wechat

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNoSource reports an export directory that holds none of the three known
// products: articles, chat HTML or voice manifest.
var ErrNoSource = errors.New("wechat: the directory has no supported export")

// Stats is what one import wrote.
type Stats struct {
	Articles int
	Sessions int
	Messages int
	Voices   int
	Media    int
	Skipped  []string
}

// SourceCounts describes where the archived articles came from.
type SourceCounts struct {
	Push     int
	Favorite int
	Browse   int
	Moments  int
	Chat     int
	Unknown  int
}

// Overview is the overview page's aggregate.
type Overview struct {
	ImportedAt   string
	ExportDir    string
	Sessions     int
	Messages     int
	Articles     int
	Accounts     int
	Voices       int
	Transcribed  int
	Images       int
	ImagesLocal  int
	Videos       int
	VideosLocal  int
	ChatFirst    int64
	ChatLast     int64
	ArticleFirst int64
	ArticleLast  int64
	VoiceFirst   int64
	VoiceLast    int64
	UnknownNames int
	Sources      SourceCounts
}

// Session is one conversation.
type Session struct {
	ID           string
	Name         string
	Kind         string // direct, group, official
	MemberCount  int
	MeName       string
	FirstTS      int64
	LastTS       int64
	MessageCount int
}

// Message is one archived chat message.
type Message struct {
	ID          int64
	SessionID   string
	LocalID     int64
	TS          int64
	Kind        string
	Text        string
	Sender      string
	SenderID    string
	IsSelf      bool
	Extra       string
	MediaPath   string
	MediaKind   string
	MediaBytes  int64
	MediaWidth  int
	MediaHeight int
	DurationMS  int
	MediaLocal  bool
	Transcript  string
}

// Article is one archived official-account article.
type Article struct {
	ID          int64
	Title       string
	URL         string
	Account     string
	AccountID   string
	TS          int64
	Source      string
	CollectedTS int64
	DisplayTime string
	YearMonth   string
	PublishDate string
}

// Voice is one archived voice clip and its transcript.
type Voice struct {
	ID          int64
	RowID       int64
	SvrID       int64
	SessionID   string
	SessionName string
	Sender      string
	IsSelf      bool
	TS          int64
	Time        string
	DurationMS  int
	SilkPath    string
	WAVPath     string
	Transcript  string
	Lang        string
	Emotion     string
	MediaLocal  bool
}

// SearchResults is the cross-domain search result.
type SearchResults struct {
	Query      string
	Messages   []Message
	Articles   []Article
	Voices     []Voice
	MessageHit int
	ArticleHit int
	VoiceHit   int
}

// Archive is the local SQLite archive.
type Archive struct {
	db   *sql.DB
	path string
}

// Open opens or creates the archive at path and makes sure its schema exists.
func Open(path string) (*Archive, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("wechat: empty archive path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	a := &Archive{db: db, path: path}
	if err := a.ensureSchema(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

// Close releases the database.
func (a *Archive) Close() error {
	if a == nil || a.db == nil {
		return nil
	}
	return a.db.Close()
}

// Path is the database file.
func (a *Archive) Path() string {
	if a == nil {
		return ""
	}
	return a.path
}

func (a *Archive) ensureSchema(ctx context.Context) error {
	const schema = `
CREATE TABLE IF NOT EXISTS meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	member_count INTEGER NOT NULL DEFAULT 0,
	me_name TEXT NOT NULL DEFAULT '',
	first_ts INTEGER NOT NULL DEFAULT 0,
	last_ts INTEGER NOT NULL DEFAULT 0,
	message_count INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	local_id INTEGER NOT NULL,
	ts INTEGER NOT NULL,
	kind TEXT NOT NULL,
	text TEXT NOT NULL DEFAULT '',
	sender TEXT NOT NULL DEFAULT '',
	sender_id TEXT NOT NULL DEFAULT '',
	is_self INTEGER NOT NULL DEFAULT 0,
	extra TEXT NOT NULL DEFAULT '',
	media_path TEXT NOT NULL DEFAULT '',
	media_kind TEXT NOT NULL DEFAULT '',
	media_bytes INTEGER NOT NULL DEFAULT 0,
	media_width INTEGER NOT NULL DEFAULT 0,
	media_height INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	media_local INTEGER NOT NULL DEFAULT 0,
	transcript TEXT NOT NULL DEFAULT '',
	UNIQUE(session_id, local_id)
);
CREATE INDEX IF NOT EXISTS messages_session_ts ON messages(session_id, ts, id);
CREATE INDEX IF NOT EXISTS messages_text ON messages(text);
CREATE TABLE IF NOT EXISTS articles (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	url TEXT NOT NULL UNIQUE,
	account TEXT NOT NULL DEFAULT '',
	account_id TEXT NOT NULL DEFAULT '',
	ts INTEGER NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT '',
	collected_ts INTEGER NOT NULL DEFAULT 0,
	display_time TEXT NOT NULL DEFAULT '',
	year_month TEXT NOT NULL DEFAULT '',
	publish_date TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS articles_ts ON articles(ts DESC);
CREATE INDEX IF NOT EXISTS articles_account ON articles(account);
CREATE TABLE IF NOT EXISTS voices (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_rowid INTEGER NOT NULL UNIQUE,
	svr_id INTEGER NOT NULL DEFAULT 0,
	session_id TEXT NOT NULL DEFAULT '',
	session_name TEXT NOT NULL DEFAULT '',
	sender TEXT NOT NULL DEFAULT '',
	is_self INTEGER NOT NULL DEFAULT 0,
	ts INTEGER NOT NULL DEFAULT 0,
	display_time TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	silk_path TEXT NOT NULL DEFAULT '',
	wav_path TEXT NOT NULL DEFAULT '',
	transcript TEXT NOT NULL DEFAULT '',
	lang TEXT NOT NULL DEFAULT '',
	emotion TEXT NOT NULL DEFAULT '',
	media_local INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS voices_ts ON voices(ts DESC);
CREATE INDEX IF NOT EXISTS voices_session ON voices(session_id);
`
	_, err := a.db.ExecContext(ctx, schema)
	return err
}

func (a *Archive) meta(ctx context.Context, key string) string {
	var value string
	_ = a.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	return value
}

func (a *Archive) putMeta(ctx context.Context, key, value string) error {
	_, err := a.db.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Overview returns the overview page's aggregate.
func (a *Archive) Overview(ctx context.Context) (Overview, error) {
	var out Overview
	out.ImportedAt = a.meta(ctx, "imported_at")
	out.ExportDir = a.meta(ctx, "export_dir")
	counts := []struct {
		query string
		into  *int
	}{
		{`SELECT COUNT(*) FROM sessions`, &out.Sessions},
		{`SELECT COUNT(*) FROM messages`, &out.Messages},
		{`SELECT COUNT(*) FROM articles`, &out.Articles},
		{`SELECT COUNT(DISTINCT account) FROM articles WHERE account <> ''`, &out.Accounts},
		{`SELECT COUNT(*) FROM voices`, &out.Voices},
		{`SELECT COUNT(*) FROM voices WHERE transcript <> ''`, &out.Transcribed},
		{`SELECT COUNT(*) FROM messages WHERE kind = 'image'`, &out.Images},
		{`SELECT COUNT(*) FROM messages WHERE kind = 'image' AND media_local = 1`, &out.ImagesLocal},
		{`SELECT COUNT(*) FROM messages WHERE kind = 'video'`, &out.Videos},
		{`SELECT COUNT(*) FROM messages WHERE kind = 'video' AND media_local = 1`, &out.VideosLocal},
		{`SELECT COUNT(*) FROM articles WHERE account = ''`, &out.UnknownNames},
	}
	for _, count := range counts {
		if err := a.db.QueryRowContext(ctx, count.query).Scan(count.into); err != nil {
			return out, err
		}
	}
	_ = a.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(ts),0), COALESCE(MAX(ts),0) FROM messages`).Scan(&out.ChatFirst, &out.ChatLast)
	_ = a.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(ts),0), COALESCE(MAX(ts),0) FROM articles`).Scan(&out.ArticleFirst, &out.ArticleLast)
	_ = a.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(ts),0), COALESCE(MAX(ts),0) FROM voices`).Scan(&out.VoiceFirst, &out.VoiceLast)
	rows, err := a.db.QueryContext(ctx, `SELECT source, COUNT(*) FROM articles GROUP BY source`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var source string
		var n int
		if err := rows.Scan(&source, &n); err != nil {
			return out, err
		}
		switch {
		case strings.Contains(source, "推送"):
			out.Sources.Push += n
		}
		switch {
		case strings.Contains(source, "收藏"):
			out.Sources.Favorite += n
		}
		switch {
		case strings.Contains(source, "浏览"):
			out.Sources.Browse += n
		}
		switch {
		case strings.Contains(source, "朋友圈"):
			out.Sources.Moments += n
		}
		switch {
		case strings.Contains(source, "聊天"):
			out.Sources.Chat += n
		}
		if source == "" {
			out.Sources.Unknown += n
		}
	}
	return out, rows.Err()
}

// Sessions lists conversations, newest first.
func (a *Archive) Sessions(ctx context.Context) ([]Session, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT id, name, kind, member_count, me_name, first_ts, last_ts, message_count
		FROM sessions ORDER BY last_ts DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.Name, &s.Kind, &s.MemberCount, &s.MeName, &s.FirstTS, &s.LastTS, &s.MessageCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Messages lists one session's messages in reading order.
func (a *Archive) Messages(ctx context.Context, sessionID string) ([]Message, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT id, session_id, local_id, ts, kind, text, sender, sender_id,
		is_self, extra, media_path, media_kind, media_bytes, media_width, media_height, duration_ms, media_local, transcript
		FROM messages WHERE session_id = ? ORDER BY ts, id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var self, local int
		if err := rows.Scan(&m.ID, &m.SessionID, &m.LocalID, &m.TS, &m.Kind, &m.Text, &m.Sender, &m.SenderID,
			&self, &m.Extra, &m.MediaPath, &m.MediaKind, &m.MediaBytes, &m.MediaWidth, &m.MediaHeight,
			&m.DurationMS, &local, &m.Transcript); err != nil {
			return nil, err
		}
		m.IsSelf = self != 0
		m.MediaLocal = local != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

// Message is one message by its local row id.
func (a *Archive) Message(ctx context.Context, id int64) (Message, error) {
	var m Message
	var self, local int
	err := a.db.QueryRowContext(ctx, `SELECT id, session_id, local_id, ts, kind, text, sender, sender_id,
		is_self, extra, media_path, media_kind, media_bytes, media_width, media_height, duration_ms, media_local, transcript
		FROM messages WHERE id = ?`, id).Scan(&m.ID, &m.SessionID, &m.LocalID, &m.TS, &m.Kind, &m.Text, &m.Sender,
		&m.SenderID, &self, &m.Extra, &m.MediaPath, &m.MediaKind, &m.MediaBytes, &m.MediaWidth,
		&m.MediaHeight, &m.DurationMS, &local, &m.Transcript)
	if err != nil {
		return m, err
	}
	m.IsSelf = self != 0
	m.MediaLocal = local != 0
	return m, nil
}

// Articles lists articles matching a title/account query and source filter.
// It returns the total matching count and the first limit rows.
func (a *Archive) Articles(ctx context.Context, query, source string, limit int) ([]Article, int, error) {
	if limit <= 0 {
		limit = 500
	}
	where := []string{}
	args := []any{}
	if q := strings.TrimSpace(query); q != "" {
		where = append(where, `(title LIKE ? OR account LIKE ?)`)
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	if source != "" && source != "all" {
		where = append(where, `source LIKE ?`)
		args = append(args, "%"+source+"%")
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM articles`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit)
	rows, err := a.db.QueryContext(ctx, `SELECT id, title, url, account, account_id, ts, source, collected_ts,
		display_time, year_month, publish_date FROM articles`+clause+` ORDER BY ts DESC, id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Article
	for rows.Next() {
		var a Article
		if err := rows.Scan(&a.ID, &a.Title, &a.URL, &a.Account, &a.AccountID, &a.TS, &a.Source,
			&a.CollectedTS, &a.DisplayTime, &a.YearMonth, &a.PublishDate); err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// Article is one article by id.
func (a *Archive) Article(ctx context.Context, id int64) (Article, error) {
	var art Article
	err := a.db.QueryRowContext(ctx, `SELECT id, title, url, account, account_id, ts, source, collected_ts,
		display_time, year_month, publish_date FROM articles WHERE id = ?`, id).Scan(&art.ID, &art.Title, &art.URL,
		&art.Account, &art.AccountID, &art.TS, &art.Source, &art.CollectedTS, &art.DisplayTime,
		&art.YearMonth, &art.PublishDate)
	return art, err
}

// Voices lists voice clips matching a transcript/session query.
func (a *Archive) Voices(ctx context.Context, query string) ([]Voice, error) {
	where := ""
	args := []any{}
	if q := strings.TrimSpace(query); q != "" {
		where = ` WHERE transcript LIKE ? OR session_name LIKE ? OR sender LIKE ?`
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	rows, err := a.db.QueryContext(ctx, `SELECT id, source_rowid, svr_id, session_id, session_name, sender, is_self, ts,
		display_time, duration_ms, silk_path, wav_path, transcript, lang, emotion, media_local FROM voices`+
		where+` ORDER BY ts DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Voice
	for rows.Next() {
		var v Voice
		var self, local int
		if err := rows.Scan(&v.ID, &v.RowID, &v.SvrID, &v.SessionID, &v.SessionName, &v.Sender, &self, &v.TS,
			&v.Time, &v.DurationMS, &v.SilkPath, &v.WAVPath, &v.Transcript, &v.Lang, &v.Emotion,
			&local); err != nil {
			return nil, err
		}
		v.IsSelf = self != 0
		v.MediaLocal = local != 0
		out = append(out, v)
	}
	return out, rows.Err()
}

// Search runs a quick cross-domain search. It is intentionally simple LIKE
// matching; the archive's scale (tens of thousands of rows) does not need FTS
// yet.
func (a *Archive) Search(ctx context.Context, query string) (SearchResults, error) {
	out := SearchResults{Query: query}
	q := strings.TrimSpace(query)
	if q == "" {
		return out, nil
	}
	like := "%" + q + "%"
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE text LIKE ? OR transcript LIKE ? OR sender LIKE ?`, like, like, like).Scan(&out.MessageHit)
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM articles WHERE title LIKE ? OR account LIKE ?`, like, like).Scan(&out.ArticleHit)
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM voices WHERE transcript LIKE ? OR session_name LIKE ?`, like, like).Scan(&out.VoiceHit)

	rows, err := a.db.QueryContext(ctx, `SELECT id, session_id, local_id, ts, kind, text, sender, sender_id,
		is_self, extra, media_path, media_kind, media_bytes, media_width, media_height, duration_ms, media_local, transcript
		FROM messages WHERE text LIKE ? OR transcript LIKE ? OR sender LIKE ? ORDER BY ts DESC LIMIT 30`, like, like, like)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var m Message
		var self, local int
		if err := rows.Scan(&m.ID, &m.SessionID, &m.LocalID, &m.TS, &m.Kind, &m.Text, &m.Sender, &m.SenderID,
			&self, &m.Extra, &m.MediaPath, &m.MediaKind, &m.MediaBytes, &m.MediaWidth, &m.MediaHeight,
			&m.DurationMS, &local, &m.Transcript); err != nil {
			rows.Close()
			return out, err
		}
		m.IsSelf = self != 0
		m.MediaLocal = local != 0
		out.Messages = append(out.Messages, m)
	}
	rows.Close()

	arts, _, err := a.Articles(ctx, q, "all", 30)
	if err != nil {
		return out, err
	}
	out.Articles = arts

	vrows, err := a.db.QueryContext(ctx, `SELECT id, source_rowid, svr_id, session_id, session_name, sender, is_self, ts,
		display_time, duration_ms, silk_path, wav_path, transcript, lang, emotion, media_local
		FROM voices WHERE transcript LIKE ? OR session_name LIKE ? ORDER BY ts DESC LIMIT 30`, like, like)
	if err != nil {
		return out, err
	}
	defer vrows.Close()
	for vrows.Next() {
		var v Voice
		var self, local int
		if err := vrows.Scan(&v.ID, &v.RowID, &v.SvrID, &v.SessionID, &v.SessionName, &v.Sender, &self, &v.TS,
			&v.Time, &v.DurationMS, &v.SilkPath, &v.WAVPath, &v.Transcript, &v.Lang, &v.Emotion,
			&local); err != nil {
			return out, err
		}
		v.IsSelf = self != 0
		v.MediaLocal = local != 0
		out.Voices = append(out.Voices, v)
	}
	return out, vrows.Err()
}

// SessionName returns the display name for a session id, or the id itself.
func (a *Archive) SessionName(ctx context.Context, id string) string {
	var name string
	if err := a.db.QueryRowContext(ctx, `SELECT name FROM sessions WHERE id = ?`, id).Scan(&name); err != nil {
		return id
	}
	return name
}

// FormatTime renders a unix timestamp in the user's local zone. It is shared by
// the archive and its tests so an imported row reads the same in both.
func FormatTime(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).Local().Format("2006-01-02 15:04")
}

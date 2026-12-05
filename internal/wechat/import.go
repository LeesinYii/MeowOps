//go:build wxhelper

package wechat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type articleRow struct {
	Title       string `json:"t"`
	URL         string `json:"u"`
	Account     string `json:"a"`
	AccountID   string `json:"id"`
	TS          int64  `json:"ts"`
	Source      string `json:"s"`
	CollectedTS int64  `json:"ct"`
	DisplayTime string `json:"d"`
	YearMonth   string `json:"y"`
	PublishDate string `json:"pd"`
}

type voiceManifest struct {
	Count int          `json:"count"`
	Items []voiceEntry `json:"items"`
}

type voiceEntry struct {
	RowID     int64  `json:"rowid"`
	SvrID     int64  `json:"svr_id"`
	Chat      string `json:"chat"`
	ChatName  string `json:"chat_name"`
	Sender    string `json:"sender"`
	Self      bool   `json:"self"`
	TS        int64  `json:"ts"`
	Time      string `json:"time"`
	Bytes     int64  `json:"bytes"`
	MS        int    `json:"ms"`
	Silk      string `json:"silk"`
	WAV       string `json:"wav"`
	DataIndex string `json:"data_index"`
}

type voiceASR struct {
	SvrID   int64  `json:"svr_id"`
	Chat    string `json:"chat"`
	Sender  string `json:"sender"`
	Time    string `json:"time"`
	MS      int    `json:"ms"`
	Text    string `json:"text"`
	Lang    string `json:"lang"`
	Emotion string `json:"emotion"`
	Event   string `json:"event"`
}

type chatMessage struct {
	ID       int64          `json:"i"`
	TS       int64          `json:"t"`
	Kind     string         `json:"k"`
	Text     string         `json:"x"`
	Sender   string         `json:"a"`
	SenderID string         `json:"u"`
	Me       int            `json:"me"`
	Seq      int            `json:"s"`
	Extra    map[string]any `json:"e"`
}

type chatMeta struct {
	Name    string `json:"name"`
	User    string `json:"u"`
	Count   int    `json:"n"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Group   bool   `json:"group"`
	Self    string `json:"self"`
	MeName  string `json:"me_name"`
	Members int    `json:"members"`
}

// ImportProgress is one step of an incremental import. The UI reads it while
// ImportDirWithProgress runs in a worker, so a phase can finish without the
// next phase having started yet.
type ImportProgress struct {
	Phase  string
	Detail string
	Done   int
	Total  int
	Reused bool
}

// ImportDir refreshes the archive from an exporter directory. Sources whose
// fingerprints are unchanged are skipped; the final counts always come from the
// archive, so a skipped source still reports its real size.
func (a *Archive) ImportDir(ctx context.Context, dir string) (Stats, error) {
	return a.ImportDirWithProgress(ctx, dir, nil)
}

// ImportDirWithProgress incrementally refreshes the archive. A source whose
// fingerprint has not changed is skipped; a different export directory clears
// the old archive first, because the two exports describe different accounts.
func (a *Archive) ImportDirWithProgress(ctx context.Context, dir string, progress func(ImportProgress)) (Stats, error) {
	var stats Stats
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return stats, fmt.Errorf("%w: empty path", ErrNoSource)
	}
	info, err := os.Stat(dir)
	if err != nil || info.IsDir() == false {
		if err == nil {
			err = fmt.Errorf("%s is not a directory", dir)
		}
		return stats, err
	}
	articlesPath := filepath.Join(dir, "wechat-articles.json")
	chatDir := filepath.Join(dir, "chat-export")
	voiceManifestPath := filepath.Join(dir, "voice", "manifest.json")
	hasArticles := fileExists(articlesPath)
	hasChat := dirExists(chatDir)
	hasVoice := fileExists(voiceManifestPath)
	if !hasArticles && !hasChat && !hasVoice {
		return stats, fmt.Errorf("%w: %s", ErrNoSource, dir)
	}

	previous := strings.TrimSpace(a.meta(ctx, "export_dir"))
	if previous != "" && !strings.EqualFold(filepath.Clean(previous), filepath.Clean(dir)) {
		if err := a.clearArchive(ctx); err != nil {
			return stats, err
		}
		previous = ""
	}

	if hasArticles {
		stamp := fileStamp(articlesPath)
		if previous != "" && a.meta(ctx, "articles_stamp") == stamp {
			stats.Skipped = append(stats.Skipped, "articles unchanged")
			reportProgress(progress, ImportProgress{Phase: "articles", Detail: "unchanged", Total: 1, Done: 1, Reused: true})
		} else {
			n, err := a.importArticles(ctx, articlesPath, progress)
			if err != nil {
				return stats, fmt.Errorf("articles: %w", err)
			}
			stats.Articles = n
			if err := a.putMeta(ctx, "articles_stamp", stamp); err != nil {
				return stats, err
			}
		}
	} else {
		stats.Skipped = append(stats.Skipped, "wechat-articles.json")
	}

	if hasChat {
		stamp := dirStamp(chatDir, "*.html")
		if previous != "" && a.meta(ctx, "chat_stamp") == stamp {
			stats.Skipped = append(stats.Skipped, "chat-export unchanged")
			reportProgress(progress, ImportProgress{Phase: "chat", Detail: "unchanged", Total: 1, Done: 1, Reused: true})
		} else {
			n, sessions, media, err := a.importChats(ctx, chatDir, progress)
			if err != nil {
				return stats, fmt.Errorf("chat: %w", err)
			}
			stats.Messages, stats.Sessions, stats.Media = n, sessions, media
			if err := a.putMeta(ctx, "chat_stamp", stamp); err != nil {
				return stats, err
			}
		}
	} else {
		stats.Skipped = append(stats.Skipped, "chat-export")
	}

	if hasVoice {
		stamp := fileStamp(voiceManifestPath) + "|" + fileStamp(filepath.Join(dir, "voice", "asr.json")) +
			"|" + treeStamp(filepath.Join(dir, "voice", "wav"), ".wav")
		if previous != "" && a.meta(ctx, "voice_stamp") == stamp {
			stats.Skipped = append(stats.Skipped, "voice/manifest.json unchanged")
			reportProgress(progress, ImportProgress{Phase: "voice", Detail: "unchanged", Total: 1, Done: 1, Reused: true})
		} else {
			n, err := a.importVoices(ctx, filepath.Join(dir, "voice"), progress)
			if err != nil {
				return stats, fmt.Errorf("voice: %w", err)
			}
			stats.Voices = n
			if err := a.putMeta(ctx, "voice_stamp", stamp); err != nil {
				return stats, err
			}
		}
	} else {
		stats.Skipped = append(stats.Skipped, "voice/manifest.json")
	}

	now := time.Now().Format(time.RFC3339)
	if err := a.putMeta(ctx, "export_dir", dir); err != nil {
		return stats, err
	}
	if err := a.putMeta(ctx, "imported_at", now); err != nil {
		return stats, err
	}
	if err := a.putMeta(ctx, "chat_source_dir", chatDir); err != nil {
		return stats, err
	}
	if err := a.putMeta(ctx, "voice_source_dir", filepath.Join(dir, "voice")); err != nil {
		return stats, err
	}
	if err := a.restoreAnnotations(ctx); err != nil {
		return stats, err
	}
	counts, err := a.archiveCounts(ctx)
	if err != nil {
		return stats, err
	}
	counts.Skipped = stats.Skipped
	reportProgress(progress, ImportProgress{Phase: "done", Done: 1, Total: 1})
	return counts, nil
}

func (a *Archive) clearArchive(ctx context.Context) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// User annotations are keyed by URL and moved aside before the imported
	// rows are replaced. They are restored after the new import finishes.
	if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS annotation_backup`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE annotation_backup (
		url TEXT PRIMARY KEY,
		starred INTEGER NOT NULL DEFAULT 0,
		tags TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO annotation_backup(url, starred, tags)
		SELECT a.url, a.starred, COALESCE(GROUP_CONCAT(t.name, CHAR(31)), '')
		FROM articles a
		LEFT JOIN article_tags at ON at.article_id = a.id
		LEFT JOIN tags t ON t.id = at.tag_id
		WHERE a.url <> ''
		GROUP BY a.id`); err != nil {
		return err
	}
	for _, table := range []string{"article_tags", "messages", "voices", "articles", "sessions", "meta"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (a *Archive) restoreAnnotations(ctx context.Context) error {
	var count int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'annotation_backup'`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	rows, err := a.db.QueryContext(ctx, `SELECT url, starred, tags FROM annotation_backup`)
	if err != nil {
		return err
	}
	type backup struct {
		url     string
		starred int
		tags    string
	}
	var saved []backup
	for rows.Next() {
		var item backup
		if err := rows.Scan(&item.url, &item.starred, &item.tags); err != nil {
			rows.Close()
			return err
		}
		saved = append(saved, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, item := range saved {
		var articleID int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM articles WHERE url = ?`, item.url).Scan(&articleID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return err
		}
		if item.starred != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE articles SET starred = 1 WHERE id = ?`, articleID); err != nil {
				return err
			}
		}
		if item.tags == "" {
			continue
		}
		for _, name := range strings.Split(item.tags, string(rune(31))) {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tags(name) VALUES(?)`, name); err != nil {
				return err
			}
			var tagID int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name = ?`, name).Scan(&tagID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO article_tags(article_id, tag_id) VALUES(?, ?)`, articleID, tagID); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE annotation_backup`); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *Archive) archiveCounts(ctx context.Context) (Stats, error) {
	var stats Stats
	queries := []struct {
		query string
		dest  *int
	}{
		{`SELECT COUNT(*) FROM articles`, &stats.Articles},
		{`SELECT COUNT(*) FROM sessions`, &stats.Sessions},
		{`SELECT COUNT(*) FROM messages`, &stats.Messages},
		{`SELECT COUNT(*) FROM voices`, &stats.Voices},
		{`SELECT COUNT(*) FROM messages WHERE media_path <> ''`, &stats.Media},
	}
	for _, entry := range queries {
		if err := a.db.QueryRowContext(ctx, entry.query).Scan(entry.dest); err != nil {
			return stats, err
		}
	}
	return stats, nil
}

func reportProgress(progress func(ImportProgress), value ImportProgress) {
	if progress != nil {
		progress(value)
	}
}

func fileStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d|%d", info.Size(), info.ModTime().UnixNano())
}

func dirStamp(dir, pattern string) string {
	files, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return ""
	}
	return stampFiles(files, "")
}

func treeStamp(root, extension string) string {
	var files []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), extension) {
			files = append(files, path)
		}
		return nil
	})
	if len(files) == 0 {
		return ""
	}
	return stampFiles(files, root)
}

func stampFiles(files []string, root string) string {
	sort.Strings(files)
	var builder strings.Builder
	for _, path := range files {
		name := path
		if root != "" {
			if relative, err := filepath.Rel(root, path); err == nil {
				name = relative
			}
		}
		builder.WriteString(filepath.ToSlash(name))
		builder.WriteByte('|')
		builder.WriteString(fileStamp(path))
		builder.WriteByte('\n')
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(builder.String()))
	return fmt.Sprintf("%d|%x", len(files), hash.Sum64())
}

func (a *Archive) importArticles(ctx context.Context, path string, progress func(ImportProgress)) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	dec := json.NewDecoder(file)
	var rows []articleRow
	if err := dec.Decode(&rows); err != nil {
		return 0, err
	}
	reportProgress(progress, ImportProgress{Phase: "articles", Detail: filepath.Base(path), Total: len(rows)})
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	const statement = `INSERT INTO articles(title, url, account, account_id, ts, source, collected_ts,
		display_time, year_month, publish_date) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(url) DO UPDATE SET
			title = CASE WHEN excluded.title <> '' THEN excluded.title ELSE articles.title END,
			account = CASE WHEN excluded.account <> '' THEN excluded.account ELSE articles.account END,
			account_id = CASE WHEN excluded.account_id <> '' THEN excluded.account_id ELSE articles.account_id END,
			ts = CASE WHEN excluded.ts > 0 THEN excluded.ts ELSE articles.ts END,
			source = CASE WHEN instr(articles.source, excluded.source) = 0 AND excluded.source <> ''
				THEN articles.source || '、' || excluded.source ELSE articles.source END,
			collected_ts = CASE WHEN excluded.collected_ts > 0 THEN excluded.collected_ts ELSE articles.collected_ts END,
			display_time = CASE WHEN excluded.display_time <> '' THEN excluded.display_time ELSE articles.display_time END,
			year_month = CASE WHEN excluded.year_month <> '' THEN excluded.year_month ELSE articles.year_month END,
			publish_date = CASE WHEN excluded.publish_date <> '' THEN excluded.publish_date ELSE articles.publish_date END`
	written := 0
	seen := 0
	for _, row := range rows {
		row.URL = strings.TrimSpace(row.URL)
		if row.URL == "" {
			continue
		}
		if row.Title == "" {
			row.Title = "(无标题)"
		}
		if _, err := tx.ExecContext(ctx, statement, row.Title, row.URL, row.Account, row.AccountID,
			row.TS, row.Source, row.CollectedTS, row.DisplayTime, row.YearMonth, row.PublishDate); err != nil {
			return 0, err
		}
		written++
		seen++
		if written&255 == 0 {
			reportProgress(progress, ImportProgress{Phase: "articles", Detail: filepath.Base(path), Total: len(rows), Done: written})
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	_ = seen
	reportProgress(progress, ImportProgress{Phase: "articles", Detail: filepath.Base(path), Total: len(rows), Done: len(rows)})
	return written, nil
}

func (a *Archive) importChats(ctx context.Context, dir string, progress func(ImportProgress)) (msgs, sessions, media int, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.html"))
	if err != nil {
		return 0, 0, 0, err
	}
	sort.Strings(files)
	reportProgress(progress, ImportProgress{Phase: "chat", Total: len(files)})
	for fileIndex, path := range files {
		meta, messages, parseErr := parseChatHTML(path)
		if parseErr != nil {
			continue
		}
		sessionID := strings.TrimSpace(meta.User)
		if sessionID == "" {
			sessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}
		name := strings.TrimSpace(meta.Name)
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}
		kind := "direct"
		if meta.Group || strings.HasSuffix(sessionID, "@chatroom") {
			kind = "group"
		}
		var first, last int64
		for _, message := range messages {
			if first == 0 || message.TS < first {
				first = message.TS
			}
			if message.TS > last {
				last = message.TS
			}
		}
		if err := a.upsertSession(ctx, Session{
			ID: sessionID, Name: name, Kind: kind, MemberCount: meta.Members,
			MeName: meta.MeName, FirstTS: first, LastTS: last, MessageCount: len(messages),
		}); err != nil {
			return 0, 0, 0, err
		}
		sessions++
		for _, message := range messages {
			mediaPath, kind, bytes, width, height, duration, present, transcript := chatMedia(message, dir)
			if mediaPath != "" {
				media++
			}
			if err := a.insertMessage(ctx, sessionID, message, mediaPath, kind, bytes, width, height, duration, present, transcript); err != nil {
				return 0, 0, 0, err
			}
			msgs++
		}
		reportProgress(progress, ImportProgress{Phase: "chat", Detail: filepath.Base(path), Total: len(files), Done: fileIndex + 1})
	}
	return msgs, sessions, media, nil
}

func parseChatHTML(path string) (chatMeta, []chatMessage, error) {
	var meta chatMeta
	data, err := os.ReadFile(path)
	if err != nil {
		return meta, nil, err
	}
	text := string(data)
	start := strings.Index(text, "const D")
	if start < 0 {
		return meta, nil, fmt.Errorf("no message data")
	}
	start += len("const D")
	if eq := strings.Index(text[start:], "="); eq >= 0 {
		start += eq + 1
	}
	for start < len(text) && (text[start] == ' ' || text[start] == '\t' || text[start] == '\r' || text[start] == '\n') {
		start++
	}
	if start >= len(text) || text[start] != '[' {
		return meta, nil, fmt.Errorf("no message array")
	}
	// The separator is the last "], M=" before the script's metadata object.
	sep := strings.LastIndex(text[start:], "], M=")
	if sep < 0 {
		return meta, nil, fmt.Errorf("no metadata separator")
	}
	sep += start
	array := text[start : sep+1]
	var messages []chatMessage
	dec := json.NewDecoder(strings.NewReader(array))
	if err := dec.Decode(&messages); err != nil {
		return meta, nil, err
	}
	metaStart := sep + len("], M=")
	metaText := text[metaStart:]
	// Decode one object; the rest is script and page markup.
	if err := json.NewDecoder(strings.NewReader(metaText)).Decode(&meta); err != nil {
		return meta, nil, err
	}
	return meta, messages, nil
}

// resolveExportPath turns a path from an export manifest into a file path that
// is guaranteed to stay under root. The exporter writes relative paths today,
// but an archive is external input: a hand-edited `src` or `wav` could name any
// file on the machine, and the reader would open it as a chat image.
func resolveExportPath(root, base, raw string) (string, bool) {
	raw = filepath.FromSlash(strings.TrimSpace(raw))
	if raw == "" {
		return "", false
	}
	candidate := raw
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(base, candidate)
	}
	candidate = filepath.Clean(candidate)
	rel, err := filepath.Rel(root, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return candidate, true
}

func chatMedia(message chatMessage, chatDir string) (path, kind string, bytes int64, width, height, duration int, present bool, transcript string) {
	if message.Extra == nil {
		return "", "", 0, 0, 0, 0, false, ""
	}
	rawPath, _ := message.Extra["src"].(string)
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		rawPath, _ = message.Extra["path"].(string)
	}
	if rawPath != "" {
		rawPath = strings.TrimPrefix(rawPath, "chat-export/")
		resolved, ok := resolveExportPath(chatDir, chatDir, rawPath)
		if !ok {
			path = ""
		} else {
			path = resolved
		}
		if path != "" {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				bytes = info.Size()
				present = true
			}
		}
	}
	width = anyInt(message.Extra["w"])
	height = anyInt(message.Extra["h"])
	duration = anyInt(message.Extra["ms"])
	if duration == 0 {
		duration = anyInt(message.Extra["duration"])
	}
	if text, ok := message.Extra["asr"].(string); ok {
		transcript = text
	}
	if text, ok := message.Extra["text"].(string); ok && transcript == "" {
		transcript = text
	}
	switch message.Kind {
	case "image", "video", "voice", "file", "sticker":
		kind = message.Kind
	}
	if kind == "" {
		kind = message.Kind
	}
	return path, kind, bytes, width, height, duration, present, transcript
}

func anyInt(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case json.Number:
		n, _ := strconv.Atoi(v.String())
		return n
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

func (a *Archive) upsertSession(ctx context.Context, session Session) error {
	_, err := a.db.ExecContext(ctx, `INSERT INTO sessions(id, name, kind, member_count, me_name, first_ts, last_ts, message_count)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE sessions.name END,
			kind = CASE WHEN excluded.kind <> '' THEN excluded.kind ELSE sessions.kind END,
			member_count = MAX(sessions.member_count, excluded.member_count),
			me_name = CASE WHEN excluded.me_name <> '' THEN excluded.me_name ELSE sessions.me_name END,
			first_ts = CASE WHEN sessions.first_ts = 0 OR (excluded.first_ts > 0 AND excluded.first_ts < sessions.first_ts)
				THEN excluded.first_ts ELSE sessions.first_ts END,
			last_ts = MAX(sessions.last_ts, excluded.last_ts),
			message_count = MAX(sessions.message_count, excluded.message_count)`,
		session.ID, session.Name, session.Kind, session.MemberCount, session.MeName, session.FirstTS, session.LastTS, session.MessageCount)
	return err
}

func (a *Archive) insertMessage(ctx context.Context, sessionID string, message chatMessage, mediaPath, mediaKind string,
	bytes int64, width, height, duration int, present bool, transcript string) error {
	extra, _ := json.Marshal(message.Extra)
	self := 0
	if message.Me != 0 {
		self = 1
	}
	_, err := a.db.ExecContext(ctx, `INSERT INTO messages(session_id, local_id, ts, kind, text, sender, sender_id,
		is_self, extra, media_path, media_kind, media_bytes, media_width, media_height, duration_ms, media_local, transcript)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(session_id, local_id) DO UPDATE SET
			ts = excluded.ts, kind = excluded.kind, text = excluded.text, sender = excluded.sender,
			sender_id = excluded.sender_id, is_self = excluded.is_self, extra = excluded.extra,
			media_path = excluded.media_path, media_kind = excluded.media_kind, media_bytes = excluded.media_bytes,
			media_width = excluded.media_width, media_height = excluded.media_height,
			duration_ms = excluded.duration_ms, media_local = excluded.media_local, transcript = excluded.transcript`,
		sessionID, message.ID, message.TS, message.Kind, message.Text, message.Sender, message.SenderID,
		self, string(extra), mediaPath, mediaKind, bytes, width, height, duration, boolInt(present), transcript)
	return err
}

func (a *Archive) importVoices(ctx context.Context, dir string, progress func(ImportProgress)) (int, error) {
	manifestFile, err := os.Open(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return 0, err
	}
	defer manifestFile.Close()
	var manifest voiceManifest
	if err := json.NewDecoder(manifestFile).Decode(&manifest); err != nil {
		return 0, err
	}
	reportProgress(progress, ImportProgress{Phase: "voice", Total: len(manifest.Items)})
	asr := map[int64]voiceASR{}
	asrByLine := map[string]voiceASR{}
	if asrFile, err := os.Open(filepath.Join(dir, "asr.json")); err == nil {
		defer asrFile.Close()
		var rows []voiceASR
		if err := json.NewDecoder(asrFile).Decode(&rows); err == nil {
			for _, row := range rows {
				if row.SvrID != 0 {
					asr[row.SvrID] = row
				}
				asrByLine[asrLineKey(row.Chat, row.Time, row.Sender, row.MS)] = row
			}
		}
	}
	// Session rows are written before the voice transaction: the archive uses a
	// single connection, so a nested write inside the transaction would deadlock.
	seenSessions := map[string]bool{}
	for _, entry := range manifest.Items {
		sessionID := entry.Chat
		if sessionID == "" {
			sessionID = entry.ChatName
		}
		if sessionID == "" || seenSessions[sessionID] {
			continue
		}
		seenSessions[sessionID] = true
		kind := "direct"
		if strings.HasSuffix(sessionID, "@chatroom") {
			kind = "group"
		}
		if err := a.upsertSession(ctx, Session{ID: sessionID, Name: entry.ChatName, Kind: kind}); err != nil {
			return 0, err
		}
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	written := 0
	for _, entry := range manifest.Items {
		if entry.RowID == 0 {
			continue
		}
		wavRoot := filepath.Join(dir, "wav")
		wav, ok := resolveExportPath(wavRoot, wavRoot, entry.WAV)
		wavPath := entry.WAV
		if !ok {
			wavPath = ""
		} else if filepath.IsAbs(filepath.FromSlash(wavPath)) {
			// The archive stores paths relative to voice/wav; an absolute one is
			// accepted only when it resolves inside that directory, and is then
			// stored in the relative form the reader already understands.
			rel, relErr := filepath.Rel(wavRoot, wav)
			if relErr != nil {
				wavPath = ""
			} else {
				wavPath = filepath.ToSlash(rel)
			}
		}
		present := false
		if ok {
			if info, err := os.Stat(wav); err == nil && !info.IsDir() {
				present = true
			}
		}
		text := ""
		lang := ""
		emotion := ""
		if row, ok := asr[entry.SvrID]; ok && entry.SvrID != 0 {
			text, lang, emotion = row.Text, row.Lang, row.Emotion
		} else if row, ok := asrByLine[asrLineKey(entry.Chat, entry.Time, entry.Sender, entry.MS)]; ok {
			text, lang, emotion = row.Text, row.Lang, row.Emotion
		}
		sessionID := entry.Chat
		if sessionID == "" {
			sessionID = entry.ChatName
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO voices(source_rowid, svr_id, session_id, session_name, sender, is_self, ts,
			display_time, duration_ms, silk_path, wav_path, transcript, lang, emotion, media_local)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(source_rowid) DO UPDATE SET
				svr_id = excluded.svr_id, session_id = excluded.session_id, session_name = excluded.session_name,
				sender = excluded.sender, is_self = excluded.is_self, ts = excluded.ts,
				display_time = excluded.display_time, duration_ms = excluded.duration_ms,
				silk_path = excluded.silk_path, wav_path = excluded.wav_path,
				transcript = excluded.transcript, lang = excluded.lang, emotion = excluded.emotion,
				media_local = excluded.media_local`,
			entry.RowID, entry.SvrID, sessionID, entry.ChatName, entry.Sender, boolInt(entry.Self), entry.TS,
			entry.Time, entry.MS, entry.Silk, wavPath, text, lang, emotion, boolInt(present))
		if err != nil {
			return 0, err
		}
		written++
		if written%50 == 0 {
			reportProgress(progress, ImportProgress{Phase: "voice", Total: len(manifest.Items), Done: written})
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	reportProgress(progress, ImportProgress{Phase: "voice", Total: len(manifest.Items), Done: len(manifest.Items)})
	return written, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func asrLineKey(chat, time, sender string, ms int) string {
	return chat + "\x00" + time + "\x00" + sender + "\x00" + strconv.Itoa(ms)
}

// Quote clips one line for a list row without cutting a UTF-8 rune in half.
func Quote(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if limit <= 0 || len([]rune(text)) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit]) + "…"
}

// HumanBytes renders a byte count for a media row.
func HumanBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB"}
	value := float64(n)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return strconv.FormatInt(n, 10) + " B"
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

// CopyFile is used by import tests and future export helpers.
func CopyFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

//go:build wxhelper

package export

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"io"
	iofs "io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed third_party/silk-wasm/lib/index.cjs third_party/silk-wasm/lib/silk.wasm third_party/silk-wasm/package.json
var silkWasmFS embed.FS

type voiceItem struct {
	RowID      int64  `json:"rowid"`
	SvrID      int64  `json:"svr_id"`
	Chat       string `json:"chat"`
	ChatName   string `json:"chat_name"`
	Sender     string `json:"sender"`
	Self       bool   `json:"self"`
	TS         int64  `json:"ts"`
	Time       string `json:"time"`
	Bytes      int    `json:"bytes"`
	Frames     int    `json:"frames"`
	MS         int    `json:"ms"`
	Tail       int    `json:"tail"`
	Silk       string `json:"silk"`
	WAV        string `json:"wav"`
	DataIndex  string `json:"data_index"`
	Transcript string `json:"-"`
	Lang       string `json:"-"`
	Emotion    string `json:"-"`
	Event      string `json:"-"`
}

type voiceManifest struct {
	Generated string      `json:"generated"`
	Count     int         `json:"count"`
	Skipped   []skipEntry `json:"skipped"`
	Items     []voiceItem `json:"items"`
}

type skipEntry struct {
	RowID int64  `json:"rowid"`
	SvrID int64  `json:"svr_id"`
	Why   string `json:"why"`
}

type voiceASRRecord struct {
	SvrID    int64   `json:"svr_id"`
	Chat     string  `json:"chat"`
	ChatName string  `json:"chat_name"`
	Sender   string  `json:"sender"`
	Self     bool    `json:"self"`
	TS       int64   `json:"ts"`
	Time     string  `json:"time"`
	MS       int     `json:"ms"`
	Text     string  `json:"text"`
	Lang     string  `json:"lang"`
	Emotion  string  `json:"emotion"`
	Event    string  `json:"event"`
	Cost     float64 `json:"cost"`
	Error    string  `json:"error,omitempty"`
}

type voiceMessageInfo struct {
	Sender   string
	Time     int64
	HasPref  bool
	PrefUser string
}

var (
	silkHeader    = []byte("#!SILK_V3")
	messagePrefix = regexp.MustCompile(`^([A-Za-z0-9_\-]{3,}):\n`)
	asrTagPattern = regexp.MustCompile(`<\|([^|]+)\|>`)
)

// ExportVoices rebuilds voice/silk and voice/manifest.json from VoiceInfo.
func ExportVoices(ctx context.Context, config Config, decrypted string, progress func(Progress)) ([]voiceItem, error) {
	mediaDB := filepath.Join(decrypted, "message", "media_0.db")
	if !isFile(mediaDB) {
		matches, _ := filepath.Glob(filepath.Join(decrypted, "message", "media*.db"))
		if len(matches) > 0 {
			mediaDB = matches[0]
		}
	}
	msgDB := filepath.Join(decrypted, "message", "message_0.db")
	contactDB := filepath.Join(decrypted, "contact", "contact.db")
	media, err := openReadOnly(mediaDB)
	if err != nil {
		return nil, err
	}
	defer media.Close()
	msg, err := openReadOnly(msgDB)
	if err != nil {
		return nil, err
	}
	defer msg.Close()
	contact, err := openReadOnly(contactDB)
	if err != nil {
		return nil, err
	}
	defer contact.Close()

	chatNames := map[int64]string{}
	rows, err := media.Query(`select rowid, user_name from Name2Id`)
	if err == nil {
		for rows.Next() {
			var id int64
			var user string
			if rows.Scan(&id, &user) == nil {
				chatNames[id] = user
			}
		}
		_ = rows.Close()
	}
	cid2u, u2name := map[int64]string{}, map[string]string{}
	rows, err = contact.Query(`select id, username, nick_name, remark from contact`)
	if err == nil {
		for rows.Next() {
			var id int64
			var user, nick, remark sql.NullString
			if rows.Scan(&id, &user, &nick, &remark) == nil && user.String != "" {
				cid2u[id] = user.String
				u2name[user.String] = firstText(remark.String, nick.String, user.String)
			}
		}
		_ = rows.Close()
	}
	roomMembers := map[string]map[string]string{}
	rows, err = contact.Query(`select id, username from chat_room`)
	if err == nil {
		for rows.Next() {
			var id int64
			var room string
			if rows.Scan(&id, &room) != nil {
				continue
			}
			members := map[string]string{}
			memberRows, err := contact.Query(`select member_id from chatroom_member where room_id=?`, id)
			if err != nil {
				continue
			}
			for memberRows.Next() {
				var memberID int64
				if memberRows.Scan(&memberID) == nil {
					if user := cid2u[memberID]; user != "" {
						members[user] = u2name[user]
					}
				}
			}
			_ = memberRows.Close()
			roomMembers[room] = members
		}
	}
	// Same rule as the chat exporter: the account identifying the reader is a
	// setting, not a name guessed from the contacts. See chat.go.
	self := config.SelfWXID
	messageInfo := map[int64]voiceMessageInfo{}
	tables, err := messageTables(msg)
	if err == nil {
		for _, table := range tables {
			rows, err := msg.Query(fmt.Sprintf(`select server_id, real_sender_id, create_time,
				message_content, WCDB_CT_message_content from %s where (local_type & 65535)=34`, quoteIdent(table)))
			if err != nil {
				continue
			}
			for rows.Next() {
				var svrID, senderID, ts int64
				var content, compressed any
				if rows.Scan(&svrID, &senderID, &ts, &content, &compressed) != nil || svrID == 0 {
					continue
				}
				text := decodeContent(content, compressed)
				head := []byte(truncate(text, 80))
				match := messagePrefix.FindSubmatch(head)
				info := voiceMessageInfo{Sender: cid2u[senderID], Time: ts}
				if len(match) > 1 {
					info.HasPref = true
					info.PrefUser = string(match[1])
				}
				messageInfo[svrID] = info
			}
			_ = rows.Close()
		}
	}

	silkRoot := filepath.Join(config.Output, "voice", "silk")
	if err := os.MkdirAll(silkRoot, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(config.Output, "voice", "wav"), 0o700); err != nil {
		return nil, err
	}
	rows, err = media.Query(`select rowid, chat_name_id, create_time, local_id, svr_id, voice_data, data_index from VoiceInfo order by create_time`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	report(progress, Progress{Stage: StageVoice, Detail: "VoiceInfo"})
	items := []voiceItem{}
	skipped := []skipEntry{}
	for rows.Next() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		var rowID, chatID, createTS, localID, svrID int64
		var data any
		var dataIndex any
		if rows.Scan(&rowID, &chatID, &createTS, &localID, &svrID, &data, &dataIndex) != nil {
			continue
		}
		blob := blobBytes(data)
		if len(blob) == 0 {
			skipped = append(skipped, skipEntry{RowID: rowID, SvrID: svrID, Why: "empty"})
			continue
		}
		if !isSilkData(blob) {
			skipped = append(skipped, skipEntry{RowID: rowID, SvrID: svrID, Why: "not-silk:" + hexBytes(blob[:minInt(8, len(blob))])})
			continue
		}
		frames, payload, tail := silkFrames(blob)
		_ = payload
		user := chatNames[chatID]
		chatName := firstText(u2name[user], user, "会话"+formatInt64(chatID))
		info := messageInfo[svrID]
		if info.Time == 0 {
			info.Time = createTS
		}
		who := firstText(info.PrefUser, info.Sender)
		if who != "" && who != "notifymessage" {
			if who == self {
				who = "(我)"
			} else if room := roomMembers[user][who]; room != "" {
				who = room
			} else {
				who = u2name[who]
				if who == "" {
					who = info.PrefUser
				}
			}
		} else if info.HasPref {
			if strings.HasSuffix(user, "@chatroom") {
				who = "(未知成员)"
			} else {
				who = chatName
			}
		} else {
			who = "(我)"
		}
		ts := info.Time
		dir := safeName(chatName, 40)
		stamp := time.Unix(ts, 0).Local().Format("20060102_150405")
		filename := fmt.Sprintf("%s_%d_%s", stamp, rowID, suffix6(svrID))
		rel := filepath.ToSlash(filepath.Join(dir, filename+".silk"))
		silkPath := filepath.Join(silkRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(silkPath), 0o700); err != nil {
			continue
		}
		if err := os.WriteFile(silkPath, blob, 0o600); err != nil {
			continue
		}
		items = append(items, voiceItem{
			RowID: rowID, SvrID: svrID, Chat: user, ChatName: chatName, Sender: who,
			Self: who == "(我)", TS: ts, Time: formatTime(ts), Bytes: len(blob),
			Frames: frames, MS: frames * 20, Tail: tail,
			Silk: rel, WAV: strings.TrimSuffix(rel, ".silk") + ".wav",
			DataIndex: asString(dataIndex),
		})
	}
	manifest := voiceManifest{
		Generated: time.Now().Format("2006-01-02 15:04:05"),
		Count:     len(items),
		Skipped:   skipped,
		Items:     items,
	}
	if err := writeJSON(filepath.Join(config.Output, "voice", "manifest.json"), manifest, " "); err != nil {
		return nil, err
	}
	report(progress, Progress{Stage: StageVoice, Detail: "manifest", Done: len(items), Total: len(items)})
	return items, nil
}

func isSilkData(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0x02}) && bytes.HasPrefix(data[1:], silkHeader) ||
		bytes.HasPrefix(data, silkHeader)
}

func silkFrames(data []byte) (int, int, int) {
	offset := 0
	if len(data) > 0 && data[0] == 0x02 {
		offset = 10
	} else if bytes.HasPrefix(data, silkHeader) {
		offset = len(silkHeader)
	}
	frames, payload := 0, 0
	for offset+2 <= len(data) {
		size := int(int16(binary.LittleEndian.Uint16(data[offset : offset+2])))
		if size <= 0 || offset+2+size > len(data) {
			break
		}
		offset += 2 + size
		frames++
		payload += size
	}
	return frames, payload, len(data) - offset
}

func suffix6(value int64) string {
	text := formatInt64(value)
	if len(text) <= 6 {
		return text
	}
	return text[len(text)-6:]
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func hexBytes(data []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(data)*2)
	for index, value := range data {
		out[index*2] = digits[value>>4]
		out[index*2+1] = digits[value&0x0f]
	}
	return string(out)
}

// DecodeVoices runs the embedded silk-wasm decoder once for the whole
// manifest. It avoids cgo so the Motty build stays portable.
func DecodeVoices(ctx context.Context, config Config, items []voiceItem, progress func(Progress)) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	root, err := os.MkdirTemp("", "motty-silk-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(root)
	packageDir := filepath.Join(root, "silk-wasm")
	if err := extractSilkWasm(packageDir); err != nil {
		return 0, err
	}
	if os.Getenv("MOTTY_DEBUG_SILK") != "" {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err == nil && info != nil {
				fmt.Fprintln(os.Stderr, "silk file:", path)
			}
			return nil
		})
	}
	script := filepath.Join(root, "decode_silk.js")
	if err := os.WriteFile(script, []byte(silkDecodeJS), 0o600); err != nil {
		return 0, err
	}
	node := firstText(config.Node, "node")
	command := exec.CommandContext(ctx, node, filepath.ToSlash(script),
		filepath.ToSlash(filepath.Join(config.Output, "voice", "manifest.json")),
		filepath.ToSlash(filepath.Join(config.Output, "voice", "silk")),
		filepath.ToSlash(filepath.Join(config.Output, "voice", "wav")),
		formatInt(config.SampleRate), filepath.ToSlash(packageDir))
	command.Env = append(os.Environ(), "NODE_PATH="+filepath.ToSlash(root))
	var stderr bytes.Buffer
	command.Stderr = &stderr
	report(progress, Progress{Stage: StageDecode, Detail: "silk-wasm", Total: len(items)})
	if err := command.Run(); err != nil {
		return 0, fmt.Errorf("silk decode: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	count := 0
	for _, item := range items {
		wav := filepath.Join(config.Output, "voice", "wav", filepath.FromSlash(item.WAV))
		if isFile(wav) {
			count++
		}
	}
	report(progress, Progress{Stage: StageDecode, Detail: "wav", Done: count, Total: len(items)})
	return count, nil
}

func extractSilkWasm(target string) error {
	const root = "third_party/silk-wasm"
	return iofs.WalkDir(silkWasmFS, root, func(name string, entry iofs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(filepath.FromSlash(root), filepath.FromSlash(name))
		if err != nil {
			return err
		}
		data, err := silkWasmFS.ReadFile(name)
		if err != nil {
			return err
		}
		path := filepath.Join(target, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o600)
	})
}

const silkDecodeJS = `const fs = require('fs');
const path = require('path');
const [manifest, silkRoot, wavRoot, srArg, pkgDir] = process.argv.slice(2);
const decoder = pkgDir ? require(path.join(pkgDir, 'lib', 'index.cjs')) : require('silk-wasm');
const { decode, isSilk } = decoder;
const SR = parseInt(srArg || '24000', 10);
function wavHeader(dataLen, sampleRate) {
  const b = Buffer.alloc(44);
  b.write('RIFF', 0); b.writeUInt32LE(36 + dataLen, 4); b.write('WAVE', 8);
  b.write('fmt ', 12); b.writeUInt32LE(16, 16); b.writeUInt16LE(1, 20);
  b.writeUInt16LE(1, 22); b.writeUInt32LE(sampleRate, 24);
  b.writeUInt32LE(sampleRate * 2, 28); b.writeUInt16LE(2, 32); b.writeUInt16LE(16, 34);
  b.write('data', 36); b.writeUInt32LE(dataLen, 40);
  return b;
}
(async () => {
  const man = JSON.parse(fs.readFileSync(manifest, 'utf8'));
  let ok = 0, fail = 0;
  for (const item of man.items) {
    const src = path.join(silkRoot, item.silk);
    const dst = path.join(wavRoot, item.wav);
    fs.mkdirSync(path.dirname(dst), { recursive: true });
    try {
      const buf = fs.readFileSync(src);
      if (!isSilk(buf)) throw new Error('not silk');
      const result = await decode(buf, SR);
      fs.writeFileSync(dst, Buffer.concat([wavHeader(result.data.length, SR), Buffer.from(result.data)]));
      ok++;
    } catch (e) {
      fail++;
      process.stderr.write(item.silk + ': ' + e.message + '\n');
    }
    if ((ok + fail) % 50 === 0) process.stdout.write((ok + fail) + '/' + man.items.length + '\n');
  }
  process.stdout.write('decoded=' + ok + ' failed=' + fail + '\n');
  if (fail > 0) process.exitCode = 1;
})();`

// RunASR invokes the FunASR script that ships with the Go source. If the
// caller supplies ASRScript, that script is used instead.
func RunASR(ctx context.Context, config Config, items []voiceItem, progress func(Progress)) ([]voiceASRRecord, error) {
	if len(items) == 0 {
		return nil, nil
	}
	root, err := os.MkdirTemp("", "motty-asr-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	script := config.ASRScript
	if script == "" {
		script = filepath.Join(root, "asr_voice.py")
		if err := os.WriteFile(script, []byte(asrPython), 0o600); err != nil {
			return nil, err
		}
	}
	out := filepath.Join(config.Output, "voice", "asr.json")
	python := firstText(config.Python, "python")
	args := []string{script,
		"--manifest", filepath.ToSlash(filepath.Join(config.Output, "voice", "manifest.json")),
		"--wav", filepath.ToSlash(filepath.Join(config.Output, "voice", "wav")),
		"--out", filepath.ToSlash(out),
		"--threads", formatInt(config.ASRThreads),
		"--resume",
	}
	command := exec.CommandContext(ctx, python, args...)
	command.Stdout = io.Discard
	var stderr bytes.Buffer
	command.Stderr = &stderr
	report(progress, Progress{Stage: StageASR, Detail: "FunASR", Total: len(items)})
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("asr: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	var records []voiceASRRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, err
	}
	report(progress, Progress{Stage: StageASR, Detail: "transcripts", Done: len(records), Total: len(items)})
	return records, nil
}

func WriteASR(path string, records []voiceASRRecord) error {
	return writeJSON(path, records, " ")
}

func ApplyASR(items []voiceItem, records []voiceASRRecord) {
	bySvr := map[int64]voiceASRRecord{}
	byLine := map[string]voiceASRRecord{}
	for _, record := range records {
		if record.SvrID != 0 {
			bySvr[record.SvrID] = record
		}
		byLine[record.Chat+"\x00"+record.Time+"\x00"+record.Sender+"\x00"+formatInt(record.MS)] = record
	}
	for index := range items {
		item := &items[index]
		record, ok := bySvr[item.SvrID]
		if !ok || record.Text == "" {
			record = byLine[item.Chat+"\x00"+item.Time+"\x00"+item.Sender+"\x00"+formatInt(item.MS)]
		}
		item.Transcript, item.Lang, item.Emotion, item.Event = record.Text, record.Lang, record.Emotion, record.Event
	}
}

// WriteVoiceIndex renders the offline audio player.
func WriteVoiceIndex(dir string, items []voiceItem) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	type group struct {
		Name  string
		Items []voiceItem
	}
	byName := map[string]*group{}
	for _, item := range items {
		entry := byName[item.ChatName]
		if entry == nil {
			entry = &group{Name: item.ChatName}
			byName[item.ChatName] = entry
		}
		entry.Items = append(entry.Items, item)
	}
	groups := make([]*group, 0, len(byName))
	for _, entry := range byName {
		sort.Slice(entry.Items, func(i, j int) bool { return entry.Items[i].TS < entry.Items[j].TS })
		groups = append(groups, entry)
	}
	sort.Slice(groups, func(i, j int) bool { return len(groups[i].Items) > len(groups[j].Items) })
	totalMS, totalBytes := 0, int64(0)
	var builder strings.Builder
	for _, entry := range groups {
		minutes := float64(sumVoiceMS(entry.Items)) / 60000.0
		builder.WriteString(`<section class="g" data-k="` + html.EscapeString(strings.ToLower(entry.Name)) + `">`)
		builder.WriteString(`<h2>` + html.EscapeString(entry.Name) + ` <span class="m">` + formatInt(len(entry.Items)) + ` 条 · ` + fmt.Sprintf("%.1f", minutes) + ` 分钟</span></h2>`)
		for _, item := range entry.Items {
			src := urlPath("wav/" + item.WAV)
			builder.WriteString(`<div class="row"><div class="meta"><span class="t">` + html.EscapeString(strTimeShort(item.Time)) + `</span><span class="who`)
			if item.Self {
				builder.WriteString(` me`)
			}
			builder.WriteString(`">` + html.EscapeString(item.Sender) + `</span><span class="d">` + fmt.Sprintf("%.1fs", float64(item.MS)/1000.0) + `</span></div>`)
			builder.WriteString(`<audio preload="none" controls src="` + html.EscapeString(src) + `"></audio></div>`)
		}
		builder.WriteString(`</section>`)
		totalMS += sumVoiceMS(entry.Items)
	}
	for _, item := range items {
		if info, err := os.Stat(filepath.Join(dir, "wav", filepath.FromSlash(item.WAV))); err == nil {
			totalBytes += info.Size()
		}
	}
	doc := strings.ReplaceAll(voiceIndexHTML, "__N__", formatInt(len(items)))
	doc = strings.ReplaceAll(doc, "__MIN__", fmt.Sprintf("%.1f", float64(totalMS)/60000.0))
	doc = strings.ReplaceAll(doc, "__HOUR__", fmt.Sprintf("%.2f", float64(totalMS)/3600000.0))
	doc = strings.ReplaceAll(doc, "__MB__", fmt.Sprintf("%.0f", float64(totalBytes)/1048576.0))
	doc = strings.ReplaceAll(doc, "__BODY__", builder.String())
	return os.WriteFile(filepath.Join(dir, "index.html"), []byte(doc), 0o600)
}

func sumVoiceMS(items []voiceItem) int {
	total := 0
	for _, item := range items {
		total += item.MS
	}
	return total
}

func strTimeShort(value string) string {
	runes := []rune(value)
	if len(runes) <= 5 {
		return value
	}
	if len(runes) >= 16 {
		return string(runes[5:16])
	}
	return value
}

func urlPath(path string) string {
	segments := strings.Split(filepath.ToSlash(path), "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}

// WriteTranscripts writes one Markdown file per chat plus a combined index.
func WriteTranscripts(dir string, items []voiceItem) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	byName := map[string][]voiceItem{}
	for _, item := range items {
		if item.Transcript == "" {
			continue
		}
		byName[item.ChatName] = append(byName[item.ChatName], item)
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	totalChars, totalMS := 0, 0
	index := []string{"# 微信语音文字稿", "",
		"> 本文件由本地转写生成，识别错误集中在人名、公司名、专业术语与方言口音处，请以音频为准。", "",
		"| 会话 | 条数 | 时长 | 字数 | 时间范围 |", "|---|---|---|---|---|"}
	type summary struct {
		name  string
		items []voiceItem
	}
	summaries := make([]summary, 0, len(names))
	for _, name := range names {
		entries := byName[name]
		sort.Slice(entries, func(i, j int) bool { return entries[i].TS < entries[j].TS })
		summaries = append(summaries, summary{name: name, items: entries})
	}
	sort.Slice(summaries, func(i, j int) bool { return sumVoiceMS(summaries[i].items) > sumVoiceMS(summaries[j].items) })
	for _, entry := range summaries {
		minutes := float64(sumVoiceMS(entry.items)) / 60000.0
		chars := 0
		for _, item := range entry.items {
			chars += len([]rune(item.Transcript))
		}
		totalChars += chars
		totalMS += sumVoiceMS(entry.items)
		index = append(index, "| "+entry.name+" | "+formatInt(len(entry.items))+" | "+
			fmt.Sprintf("%.1f", minutes)+" 分钟 | "+formatInt(chars)+" | "+
			dayOf(entry.items[0].Time)+" ~ "+dayOf(entry.items[len(entry.items)-1].Time)+" |")
		lines := []string{"# " + entry.name + " · 语音文字稿", "",
			"共 " + formatInt(len(entry.items)) + " 条 / " + fmt.Sprintf("%.1f", minutes) + " 分钟 / " + formatInt(chars) + " 字。", ""}
		currentDay := ""
		for _, item := range entry.items {
			day := dayOf(item.Time)
			if day != currentDay {
				lines = append(lines, "", "## "+day, "")
				currentDay = day
			}
			who := item.Sender
			if item.Self {
				who = "我"
			}
			lines = append(lines, "- **"+strTimeShort(item.Time)+" · "+who+"** ("+
				fmt.Sprintf("%03.1f", float64(item.MS)/1000.0)+") "+item.Transcript)
		}
		path := filepath.Join(dir, safeName(entry.name, 80)+".md")
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			return err
		}
	}
	header := []string{"# 微信语音文字稿", "",
		"> 本地转写 " + formatInt(countTranscripts(items)) + " 条 / " + fmt.Sprintf("%.1f", float64(totalMS)/60000.0) + " 分钟 / " + formatInt(totalChars) + " 字。", "",
		"| 会话 | 条数 | 时长 | 字数 | 时间范围 |", "|---|---|---|---|---|"}
	index = append(header, index[6:]...)
	return os.WriteFile(filepath.Join(dir, "全部语音文字稿.md"), []byte(strings.Join(index, "\n")+"\n"), 0o600)
}

func countTranscripts(items []voiceItem) int {
	count := 0
	for _, item := range items {
		if item.Transcript != "" {
			count++
		}
	}
	return count
}

func dayOf(value string) string {
	if len(value) >= 10 {
		return value[:10]
	}
	return value
}

const voiceIndexHTML = `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>微信语音试听</title>
<style>
body{margin:0;background:#f5f6f8;font-family:"Segoe UI","PingFang SC","Microsoft YaHei",system-ui,sans-serif;color:#14181f}
.w{max-width:880px;margin:0 auto;padding:34px 22px 70px}
h1{font-size:22px;margin:0 0 6px}
.sub{color:#77828f;font-size:13px;margin:0 0 16px;line-height:1.8}
input{width:100%;font:inherit;padding:9px 13px;border:1px solid #d6dce6;border-radius:8px;margin-bottom:18px;box-sizing:border-box}
.g{background:#fff;border-radius:10px;padding:4px 16px 12px;margin-bottom:14px;box-shadow:0 1px 2px rgba(20,40,74,.06)}
h2{font-size:14.5px;margin:14px 0 10px;color:#2a3444}
h2 .m{font-weight:400;color:#8b95a3;font-size:12px;margin-left:6px}
.row{display:flex;align-items:center;gap:12px;padding:5px 0;border-top:1px solid #f1f4f8}
.meta{width:210px;flex:none;font-size:12.5px;color:#5b6673;display:flex;gap:8px;align-items:center}
.t{font-variant-numeric:tabular-nums;color:#8b95a3}
.who{background:#eef2f7;border-radius:20px;padding:1px 8px;color:#42506a;max-width:110px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.who.me{background:#e6f0ff;color:#1f5fd0}
.d{color:#a2abb8;font-variant-numeric:tabular-nums}
audio{height:32px;flex:1;min-width:220px}
.hide{display:none}
</style></head><body><div class="w">
<h1>微信语音试听 · __N__ 条</h1>
<p class="sub">合计 __MIN__ 分钟（__HOUR__ 小时）· WAV 24kHz/16bit/单声道 · 体积 __MB__ MB</p>
<input id="q" placeholder="搜索会话名 / 说话人">
__BODY__
</div><script>
const q=document.getElementById('q');
q.addEventListener('input',()=>{const k=q.value.trim().toLowerCase();
 document.querySelectorAll('section.g').forEach(s=>{
   let any=false;
   s.querySelectorAll('.row').forEach(r=>{
     const hit=!k||r.textContent.toLowerCase().includes(k);
     r.classList.toggle('hide',!hit); any=any||hit;});
   s.classList.toggle('hide',!any);});});
</script></body></html>`

const asrPython = `# -*- coding: utf-8 -*-
import argparse, json, os, re, time
TAG=re.compile(r'<\|([^|]+)\|>')
CHUNK=24.0
ap=argparse.ArgumentParser()
ap.add_argument('--manifest',required=True)
ap.add_argument('--wav',required=True)
ap.add_argument('--out',required=True)
ap.add_argument('--threads',type=int,default=4)
ap.add_argument('--resume',action='store_true')
ap.add_argument('--model',default='iic/SenseVoiceSmall')
a=ap.parse_args()
import torch
torch.set_num_threads(a.threads)
from funasr import AutoModel
print('loading',a.model,flush=True)
model=AutoModel(model=a.model,device='cpu',disable_update=True,disable_pbar=True)
man=json.load(open(a.manifest,encoding='utf-8'))
items=man['items']
done={}
if a.resume and os.path.exists(a.out):
    for r in json.load(open(a.out,encoding='utf-8')):
        if r.get('text'): done[r['svr_id']]=r
items=[i for i in items if i['svr_id'] not in done]
results=list(done.values())
import tempfile, soundfile as sf
tmp=tempfile.mkdtemp(prefix='motty_asr_')
for k,it in enumerate(items,1):
    p=os.path.join(a.wav,it['wav'])
    dur=it['ms']/1000.0
    try:
        parts=[p]
        if dur>CHUNK:
            data,sr=sf.read(p,dtype='float32',always_2d=False)
            if getattr(data,'ndim',1)>1: data=data.mean(axis=1)
            n=int(CHUNK*sr); parts=[]
            for off in range(0,len(data),n):
                seg=data[off:off+n]
                if len(seg)<sr*0.2: continue
                q=os.path.join(tmp,'%s_%03d.wav'%(os.path.basename(p)[:-4],off//n))
                sf.write(q,seg,sr,subtype='PCM_16'); parts.append(q)
        texts=[]; tags=[]
        t0=time.time()
        for q in parts:
            r=model.generate(input=q,language='zh',use_itn=True,batch_size_s=60)[0]
            found=TAG.findall(r.get('text',''))
            body=TAG.sub('',r.get('text','')).strip()
            if found: tags=found
            if body: texts.append(body)
        txt=''.join(texts) if len(parts)==1 else ' '.join(texts)
        rec=dict(svr_id=it['svr_id'],chat=it['chat'],chat_name=it['chat_name'],sender=it['sender'],
                 self=it['self'],ts=it['ts'],time=it['time'],ms=it['ms'],text=txt,
                 lang=tags[0] if tags else '',emotion=tags[1] if len(tags)>1 else '',
                 event=tags[2] if len(tags)>2 else '',cost=round(time.time()-t0,2))
    except Exception as e:
        rec=dict(svr_id=it['svr_id'],chat=it['chat'],chat_name=it['chat_name'],sender=it['sender'],
                 self=it['self'],ts=it['ts'],time=it['time'],ms=it['ms'],text='',lang='',emotion='',event='',
                 cost=0,error=type(e).__name__+': '+str(e))
    results.append(rec)
    if k%25==0 or k==len(items):
        os.makedirs(os.path.dirname(a.out),exist_ok=True)
        json.dump(results,open(a.out,'w',encoding='utf-8'),ensure_ascii=False,indent=1)
        print('[%d/%d]'%(k,len(items)),flush=True)
os.makedirs(os.path.dirname(a.out),exist_ok=True)
json.dump(results,open(a.out,'w',encoding='utf-8'),ensure_ascii=False,indent=1)
print('asr done',len(results),flush=True)
`

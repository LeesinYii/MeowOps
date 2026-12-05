//go:build wxhelper

package export

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

type chatMessage struct {
	ID       int64          `json:"i"`
	TS       int64          `json:"t"`
	Kind     string         `json:"k"`
	Text     string         `json:"x"`
	Sender   string         `json:"a"`
	SenderID string         `json:"u"`
	Me       int            `json:"me"`
	Seq      int64          `json:"s"`
	Extra    map[string]any `json:"e,omitempty"`
}

type chatMeta struct {
	Name    string         `json:"name"`
	User    string         `json:"u"`
	Count   int            `json:"n"`
	Start   string         `json:"start"`
	End     string         `json:"end"`
	Group   bool           `json:"group"`
	Stats   map[string]int `json:"stats"`
	Self    string         `json:"self"`
	Members int            `json:"members"`
	MeName  string         `json:"me_name"`
}

type chatSession struct {
	Table    string        `json:"table"`
	Meta     chatMeta      `json:"meta"`
	Messages []chatMessage `json:"messages"`
	Refs     []mediaRef    `json:"-"`
}

type mediaRef struct {
	Kind string
	Src  string
	Dest string
}

type mediaIndex struct {
	images   map[string]string
	byMsg    map[string]string
	videoMD5 map[string]string
	videoSrc map[string]string
	fileMD5  map[string]string
	fileSrc  map[string]string
}

type chatContext struct {
	decrypted string
	msg       *sql.DB
	contact   *sql.DB
	session   *sql.DB
	cid2u     map[int64]string
	u2name    map[string]string
	rooms     map[string][]string
	n2u       map[int64]string
	selfU     string
	sessTime  map[string]int64
	asr       map[string]string
	asrTS     map[string]string
	media     mediaIndex
	chatDir   string
	outputDir string
}

var (
	forwardBlock      = regexp.MustCompile(`(?s)<dataitem\b.*?</dataitem>`)
	dataTypePattern   = regexp.MustCompile(`datatype="(\d+)"`)
	sysTypePattern    = regexp.MustCompile(`<sysmsg type="([^"]+)"`)
	templateText      = regexp.MustCompile(`(?s)<template><!\[CDATA\[(.*?)\]\]></template>`)
	htmlTagPattern    = regexp.MustCompile(`<[^>]+>`)
	timeWithAPPattern = regexp.MustCompile(`(\d{4})-(\d{1,2})-(\d{1,2})\s*(上午|下午)?\s*(\d{1,2}):(\d{2})`)
)

// ExportChats parses all local message tables into sessions whose JSON shape
// matches the importer. Media links are resolved from hardlink.db and source
// files; ExportMedia copies the referenced originals afterwards.
func ExportChats(ctx context.Context, config Config, decrypted string, progress func(Progress)) ([]chatSession, error) {
	c, err := openChatContext(config, decrypted)
	if err != nil {
		return nil, err
	}
	defer c.close()
	sessions, err := c.sessions()
	if err != nil {
		return nil, err
	}
	report(progress, Progress{Stage: StageChats, Detail: "sessions", Total: len(sessions)})
	out := make([]chatSession, 0, len(sessions))
	for index, session := range sessions {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		item, err := c.loadSession(session)
		if err == nil && len(item.Messages) > 0 {
			out = append(out, item)
		}
		report(progress, Progress{Stage: StageChats, Detail: session.Meta.Name, Done: index + 1, Total: len(sessions)})
	}
	return out, nil
}

func openChatContext(config Config, decrypted string) (*chatContext, error) {
	messageDB := filepath.Join(decrypted, "message", "message_0.db")
	contactDB := filepath.Join(decrypted, "contact", "contact.db")
	sessionDB := filepath.Join(decrypted, "session", "session.db")
	msg, err := openReadOnly(messageDB)
	if err != nil {
		return nil, err
	}
	contact, err := openReadOnly(contactDB)
	if err != nil {
		_ = msg.Close()
		return nil, err
	}
	session, err := openReadOnly(sessionDB)
	if err == nil {
		// session.db is optional; the message tables remain authoritative.
		_ = session.Close()
		session = nil
	}
	c := &chatContext{
		decrypted: decrypted,
		msg:       msg,
		contact:   contact,
		session:   session,
		cid2u:     map[int64]string{},
		u2name:    map[string]string{},
		rooms:     map[string][]string{},
		n2u:       map[int64]string{},
		sessTime:  map[string]int64{},
		asr:       map[string]string{},
		asrTS:     map[string]string{},
		chatDir:   filepath.Join(config.Output, "chat-export"),
		outputDir: config.Output,
	}
	rows, err := contact.Query(`select id, username, nick_name, remark from contact`)
	if err == nil {
		for rows.Next() {
			var id int64
			var user, nick, remark sql.NullString
			if rows.Scan(&id, &user, &nick, &remark) == nil && user.String != "" {
				c.cid2u[id] = user.String
				c.u2name[user.String] = firstText(cleanText(remark.String), cleanText(nick.String), user.String)
			}
		}
		_ = rows.Close()
	}
	rows, err = contact.Query(`select id, username, owner from chat_room`)
	if err == nil {
		for rows.Next() {
			var id int64
			var room string
			var owner sql.NullString
			if rows.Scan(&id, &room, &owner) != nil {
				continue
			}
			members, err := contact.Query(`select member_id from chatroom_member where room_id=?`, id)
			if err != nil {
				continue
			}
			var users []string
			for members.Next() {
				var memberID int64
				if members.Scan(&memberID) == nil {
					if user := c.cid2u[memberID]; user != "" {
						users = append(users, user)
					}
				}
			}
			_ = members.Close()
			c.rooms[room] = users
		}
	}
	rows, err = msg.Query(`select rowid, user_name from Name2Id`)
	if err == nil {
		for rows.Next() {
			var id int64
			var user string
			if rows.Scan(&id, &user) == nil {
				c.n2u[id] = user
			}
		}
		_ = rows.Close()
	}
	if session != nil {
		rows, err = session.Query(`select username, sort_timestamp from SessionTable`)
		if err == nil {
			for rows.Next() {
				var user string
				var ts int64
				if rows.Scan(&user, &ts) == nil {
					c.sessTime[user] = ts
				}
			}
			_ = rows.Close()
		}
	}
	// The account that counts as "me" is a setting, never a name baked into the
	// source: a personal identifier would end up in a public repository and a
	// nickname is not stable enough to identify a person anyway. An empty value
	// leaves messages unattributed and is reported by Run; it never guesses.
	c.selfU = config.SelfWXID
	c.loadASR(filepath.Join(config.Output, "voice", "asr.json"))
	c.media = c.buildMediaIndex(config)
	return c, nil
}

func (c *chatContext) close() {
	if c.msg != nil {
		_ = c.msg.Close()
	}
	if c.contact != nil {
		_ = c.contact.Close()
	}
	if c.session != nil {
		_ = c.session.Close()
	}
}

func (c *chatContext) loadASR(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var rows []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&rows); err != nil {
		return
	}
	for _, row := range rows {
		text := asString(row["text"])
		if text == "" {
			continue
		}
		if svr := asString(row["svr_id"]); svr != "" && svr != "0" {
			c.asr[svr] = text
		}
		chat := asString(row["chat"])
		ts := asInt64(row["ts"])
		if chat != "" && ts != 0 {
			c.asrTS[asString(row["chat"])+"\x00"+formatInt64(ts)] = text
		}
	}
}

func (c *chatContext) buildMediaIndex(config Config) mediaIndex {
	index := mediaIndex{
		images:   map[string]string{},
		byMsg:    map[string]string{},
		videoMD5: map[string]string{},
		videoSrc: map[string]string{},
		fileMD5:  map[string]string{},
		fileSrc:  map[string]string{},
	}
	mediaDir := filepath.Join(c.chatDir, "media")
	_ = filepath.Walk(mediaDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		base := strings.TrimSuffix(info.Name(), filepath.Ext(info.Name()))
		stem := regexp.MustCompile(`_(h|t)$`).ReplaceAllString(base, "")
		if _, ok := index.images[stem]; !ok {
			index.images[stem] = "media/" + info.Name()
		}
		return nil
	})
	hardlink := filepath.Join(c.decrypted, "hardlink", "hardlink.db")
	db, err := openReadOnly(hardlink)
	if err == nil {
		defer db.Close()
		query := func(statement string, apply func(string, string)) {
			rows, err := db.Query(statement)
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var md5, name string
				if rows.Scan(&md5, &name) == nil {
					apply(md5, name)
				}
			}
		}
		query(`select md5, file_name from image_hardlink_info_v4`, func(md5, name string) {
			index.byMsg[md5] = strings.TrimSuffix(name, filepath.Ext(name))
		})
		query(`select md5, file_name from video_hardlink_info_v4`, func(md5, name string) {
			index.videoMD5[md5] = strings.TrimSuffix(name, filepath.Ext(name))
		})
		query(`select md5, file_name from file_hardlink_info_v4`, func(md5, name string) {
			index.fileMD5[md5] = name
		})
	}
	account := config.WXID
	if account == "" {
		account = detectMediaAccount(config.DataRoot)
	}
	if account != "" {
		vroot := filepath.Join(config.DataRoot, account, "msg", "video")
		_ = filepath.Walk(vroot, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			stem := strings.TrimSuffix(info.Name(), filepath.Ext(info.Name()))
			if _, ok := index.videoSrc[stem]; !ok {
				index.videoSrc[stem] = path
			}
			return nil
		})
		froot := filepath.Join(config.DataRoot, account, "msg", "file")
		_ = filepath.Walk(froot, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			if _, ok := index.fileSrc[info.Name()]; !ok {
				index.fileSrc[info.Name()] = path
			}
			return nil
		})
	}
	return index
}

func detectMediaAccount(root string) string {
	if root == "" || !isDir(root) {
		return ""
	}
	best, bestCount := "", -1
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "wxid_") {
			continue
		}
		count := 0
		_ = filepath.Walk(filepath.Join(root, entry.Name(), "msg"), func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(info.Name()))
			if ext == ".dat" || ext == ".mp4" {
				count++
			}
			return nil
		})
		if count > bestCount {
			best, bestCount = entry.Name(), count
		}
	}
	return best
}

func (c *chatContext) name(user string) string {
	if user == "" {
		return "?"
	}
	if name := c.u2name[user]; name != "" {
		return name
	}
	runes := []rune(user)
	if len(runes) > 20 {
		return string(runes[:18]) + "…"
	}
	return user
}

func (c *chatContext) sessions() ([]chatSession, error) {
	tables, err := messageTables(c.msg)
	if err != nil {
		return nil, err
	}
	h2u := map[string]string{}
	for _, user := range c.n2u {
		h2u[md5Hex(user)] = user
	}
	out := make([]chatSession, 0, len(tables))
	for _, table := range tables {
		hash := strings.TrimPrefix(table, "Msg_")
		user := h2u[hash]
		var count int
		var minTS, maxTS sql.NullInt64
		if err := c.msg.QueryRow(fmt.Sprintf(`select count(*), min(create_time), max(create_time) from %s`, quoteIdent(table))).Scan(&count, &minTS, &maxTS); err != nil {
			continue
		}
		if strings.HasPrefix(user, "gh_") {
			continue
		}
		kind := "private"
		if strings.HasSuffix(user, "@chatroom") {
			kind = "group"
		} else if strings.HasPrefix(user, "gh_") {
			kind = "official"
		}
		_ = kind
		meta := chatMeta{
			Name:  c.name(user),
			User:  user,
			Count: count,
			Group: strings.HasSuffix(user, "@chatroom"),
			Stats: map[string]int{},
			Self:  c.selfU,
		}
		if meta.Name == "" || meta.Name == "?" {
			meta.Name = "(未知会话)"
		}
		if minTS.Valid {
			meta.Start = formatTime(minTS.Int64)
		}
		if maxTS.Valid {
			meta.End = formatTime(maxTS.Int64)
		}
		out = append(out, chatSession{Table: table, Meta: meta})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Meta.Count > out[j].Meta.Count })
	return out, nil
}

func (c *chatContext) loadSession(session chatSession) (chatSession, error) {
	rows, err := c.msg.Query(fmt.Sprintf(`select local_id, local_type, create_time, real_sender_id,
		message_content, WCDB_CT_message_content, status, server_id from %s order by create_time, local_id`, quoteIdent(session.Table)))
	if err != nil {
		return session, err
	}
	defer rows.Close()
	var messages []chatMessage
	for rows.Next() {
		var id, lt, ts, senderID, status, svrID int64
		var content, compressed any
		if rows.Scan(&id, &lt, &ts, &senderID, &content, &compressed, &status, &svrID) != nil {
			continue
		}
		sender := c.n2u[senderID]
		kind, text, extra := parseChatMessage(lt, content, compressed, sender, &c.media, &session.Refs)
		if kind == "text" {
			text = strings.TrimRight(text, "\n")
		}
		if kind == "voice" {
			key := session.Meta.User + "\x00" + formatInt64(ts)
			if transcript := c.asr[formatInt64(svrID)]; transcript != "" {
				extra["asr"] = transcript
			} else if transcript := c.asrTS[key]; transcript != "" {
				extra["asr"] = transcript
			}
		}
		message := chatMessage{
			ID: id, TS: ts, Kind: kind, Text: text, Sender: c.name(sender), SenderID: sender,
			Me: boolInt(sender != "" && sender == c.selfU), Seq: status, Extra: extra,
		}
		if kind == "sys" {
			message.Sender = ""
		}
		messages = append(messages, message)
		session.Meta.Stats[kind]++
	}
	session.Messages = messages
	session.Meta.Count = len(messages)
	if len(messages) > 0 {
		session.Meta.Start = formatTime(messages[0].TS)
		session.Meta.End = formatTime(messages[len(messages)-1].TS)
	}
	session.Meta.Members = len(c.rooms[session.Meta.User])
	session.Meta.MeName = c.name(c.selfU)
	return session, nil
}

func parseChatMessage(localType int64, content, compressed any, sender string, index *mediaIndex, refs *[]mediaRef) (string, string, map[string]any) {
	raw := decodeContent(content, compressed)
	if sender != "" && strings.HasPrefix(raw, sender+":") {
		raw = strings.TrimLeft(raw[len(sender)+1:], "\r\n ")
	}
	body := strings.TrimSpace(raw)
	t := localType & 0xFFFF
	extra := map[string]any{}
	switch t {
	case 1:
		return "text", raw, extra
	case 3:
		extra["w"] = xmlAttr(body, "cdnthumbwidth")
		extra["h"] = xmlAttr(body, "cdnthumbheight")
		extra["size"] = humanBytes(xmlAttr(body, "length"))
		if src := index.image(xmlAttr(body, "md5")); src != "" && !strings.HasSuffix(src, ".wxgf") {
			extra["src"] = src
			appendRef(refs, "image", src)
		}
		return "image", "[图片]", extra
	case 34:
		ms := asInt64(xmlAttr(body, "voicelength"))
		seconds, label := voiceDuration(ms)
		extra["dur"] = seconds
		return "voice", "[语音 " + label + " 秒]", extra
	case 43:
		duration := asInt64(xmlAttr(body, "playlength"))
		extra["dur"] = duration
		extra["size"] = humanBytes(xmlAttr(body, "length"))
		if src, poster := index.video(xmlAttr(body, "md5")); src != "" {
			extra["src"], extra["poster"] = src, poster
			appendRef(refs, "video", src)
			if poster != "" {
				appendRef(refs, "video", poster)
			}
		}
		return "video", "[视频 " + formatInt64(duration) + " 秒]", extra
	case 47:
		extra["md5"] = xmlAttr(body, "md5")
		if src := index.image(xmlAttr(body, "md5")); src != "" && !strings.HasSuffix(src, ".wxgf") {
			extra["src"] = src
			appendRef(refs, "image", src)
		}
		return "sticker", "[表情]", extra
	case 42:
		extra["nick"] = xmlAttr(body, "nickname")
		extra["alias"] = xmlAttr(body, "alias")
		return "card", "[名片] " + firstText(extra["nick"].(string), extra["alias"].(string)), extra
	case 48:
		extra["poi"] = xmlAttr(body, "poiname")
		extra["label"] = xmlAttr(body, "label")
		return "location", "[位置] " + firstText(extra["poi"].(string), extra["label"].(string)), extra
	case 50:
		return "voip", "[语音通话] " + xmlTag(body, "msg"), extra
	case 49:
		return parseAppMessage(body, sender, index, refs)
	case 10000:
		match := sysTypePattern.FindStringSubmatch(body)
		sub := ""
		if len(match) > 1 {
			sub = match[1]
		}
		extra["sub"] = sub
		switch sub {
		case "revokemsg":
			extra["revoke"] = true
			return "sys", strings.ReplaceAll(xmlTag(body, "content"), "\u2005", " "), extra
		case "sysmsgtemplate":
			if match := templateText.FindStringSubmatch(body); len(match) > 1 {
				return "sys", cleanText(htmlTagPattern.ReplaceAllString(match[1], "")), extra
			}
			return "sys", cleanText(htmlTagPattern.ReplaceAllString(body, " ")), extra
		case "paymsg":
			return "sys", firstText(xmlTag(body, "content"), "[支付消息]"), extra
		default:
			if sub == "" {
				extra["sub"] = "?"
			}
			return "sys", cleanText(htmlTagPattern.ReplaceAllString(body, " ")), extra
		}
	default:
		extra["raw"] = truncate(body, 300)
		return "unknown", firstText(cleanText(htmlTagPattern.ReplaceAllString(body, " ")), "[type="+formatInt64(t)+"]"), extra
	}
}

func parseAppMessage(body, sender string, index *mediaIndex, refs *[]mediaRef) (string, string, map[string]any) {
	sub := xmlTag(body, "type")
	title := xmlTag(body, "title")
	desc := firstText(xmlTag(body, "des"), xmlTag(body, "desc"))
	source := firstText(xmlTag(body, "sourcedisplayname"), xmlTag(body, "appname"))
	link := xmlTag(body, "url")
	extra := map[string]any{"sub": sub, "title": title, "desc": desc, "src": source, "url": link}
	switch sub {
	case "57":
		quote := parseQuote(body)
		if quote != nil && asString(quote["name"]) == "" {
			quote["name"] = "引用"
		}
		if quote != nil {
			extra["quote"] = quote
		}
		return "quote", title, extra
	case "5":
		return "link", firstText(title, link), extra
	case "6":
		extra["size"] = humanBytes(xmlTag(body, "totallen"))
		extra["ext"] = xmlTag(body, "fileext")
		return "file", title, extra
	case "33", "36", "51", "63":
		return "mini", firstText(title, desc, "[卡片]"), extra
	case "2000":
		extra["amount"] = firstText(xmlTag(body, "feedesc"), desc)
		return "pay", firstText(title, "[转账]"), extra
	case "19":
		items := parseForward(body, index, refs)
		extra["items"] = items
		extra["count"] = len(items)
		return "forward", firstText(title, "[聊天记录]"), extra
	case "53":
		return "solan", firstText(title, "[接龙]"), extra
	case "62":
		return "sys", firstText(title, "[拍一拍]"), map[string]any{"sub": sub}
	default:
		return "app", firstText(title, desc, "[卡片 type="+sub+"]"), extra
	}
}

func parseQuote(xml string) map[string]any {
	match := regexp.MustCompile(`(?s)<refermsg>(.*?)</refermsg>`).FindStringSubmatch(xml)
	if len(match) < 2 {
		return nil
	}
	inner := match[1]
	content := ""
	if xmlTag(inner, "svrid") != "" {
		content = xmlTag(inner, "content")
	}
	content = html.UnescapeString(content)
	brief := ""
	if strings.HasPrefix(strings.TrimSpace(content), "<") {
		switch {
		case strings.Contains(content, "<voicemsg"):
			brief = "[语音]"
		case strings.Contains(content, "<img"):
			brief = "[图片]"
		case strings.Contains(content, "<videomsg"):
			brief = "[视频]"
		case strings.Contains(content, "<appmsg"):
			brief = firstText(xmlTag(content, "title"), "[卡片]")
		case strings.Contains(content, "<emoji"):
			brief = "[表情]"
		case strings.Contains(content, "<location"):
			brief = "[位置] " + xmlAttr(content, "poiname")
		default:
			brief = truncate(cleanText(htmlTagPattern.ReplaceAllString(content, "")), 160)
		}
	} else {
		brief = truncate(cleanText(content), 160)
	}
	return map[string]any{
		"name": xmlTag(inner, "displayname"),
		"type": xmlTag(inner, "type"),
		"text": brief,
	}
}

func parseForward(body string, index *mediaIndex, refs *[]mediaRef) []map[string]any {
	match := regexp.MustCompile(`(?s)<recorditem>\s*<!\[CDATA\[(.*?)\]\]>\s*</recorditem>`).FindStringSubmatch(body)
	inner := ""
	if len(match) > 1 {
		inner = match[1]
	} else {
		match = regexp.MustCompile(`(?s)<recorditem>(.*?)</recorditem>`).FindStringSubmatch(body)
		if len(match) > 1 {
			inner = match[1]
		}
	}
	if inner == "" {
		return nil
	}
	if !strings.Contains(inner, "<dataitem") && strings.Contains(inner, "&lt;dataitem") {
		inner = html.UnescapeString(inner)
	}
	out := []map[string]any{}
	for _, block := range forwardBlock.FindAllString(inner, -1) {
		dataType := "1"
		if match := dataTypePattern.FindStringSubmatch(block); len(match) > 1 {
			dataType = match[1]
		}
		item := map[string]any{
			"ty":  asInt64(dataType),
			"t":   forwardTime(block),
			"n":   xmlTag(block, "sourcename"),
			"x":   xmlTag(block, "datadesc"),
			"ti":  xmlTag(block, "datatitle"),
			"fmt": xmlTag(block, "datafmt"),
		}
		switch dataType {
		case "2", "3", "4":
			md5 := firstText(xmlTag(block, "thumbfullmd5"), xmlTag(block, "fullmd5"))
			src := index.image(md5)
			item["src"] = src
			if src != "" {
				appendRef(refs, "image", src)
			}
		case "8":
			md5 := xmlTag(block, "fullmd5")
			if href := index.file(md5); href != "" {
				item["href"] = href
				appendRef(refs, "file", href)
				if info, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(index.fileAbs(md5))), href)); err == nil {
					item["sz"] = humanBytes(info.Size())
				}
			}
			size := humanBytes(xmlTag(block, "datasize"))
			if size != "" {
				item["sz"] = size
			}
			if asString(item["fmt"]) == "" {
				name := asString(item["ti"])
				item["fmt"] = strings.TrimPrefix(filepath.Ext(name), ".")
			}
		}
		if asString(item["x"]) == "" && asString(item["ti"]) == "" {
			item["x"] = "[" + forwardLabel(dataType) + "]"
		}
		if dataType == "1" && asString(item["ti"]) == "" {
			delete(item, "ti")
		}
		out = append(out, item)
	}
	return out
}

func forwardTime(block string) int64 {
	value := xmlTag(block, "srcMsgCreateTime")
	if value != "" {
		ts := asInt64(value)
		if ts > 100000000000 {
			return ts / 1000
		}
		return ts
	}
	match := timeWithAPPattern.FindStringSubmatch(xmlTag(block, "sourcetime"))
	if len(match) == 0 {
		return 0
	}
	year := asInt64(match[1])
	month := asInt64(match[2])
	day := asInt64(match[3])
	hour := asInt64(match[5])
	minute := asInt64(match[6])
	if match[4] == "下午" && hour < 12 {
		hour += 12
	}
	if match[4] == "上午" && hour == 12 {
		hour = 0
	}
	return parseLocalTime(year, month, day, hour, minute)
}

var forwardLabels = map[string]string{
	"1": "文本", "2": "图片", "3": "语音", "4": "视频", "5": "链接", "8": "文件", "17": "聊天记录", "19": "视频号",
}

func forwardLabel(dataType string) string {
	if label := forwardLabels[dataType]; label != "" {
		return label
	}
	return "类型" + dataType
}

func xmlAttr(source, name string) string {
	pattern := regexp.MustCompile(`(?:^|[^A-Za-z0-9_])` + regexp.QuoteMeta(name) + `="([^"]*)"`)
	match := pattern.FindStringSubmatch(source)
	if len(match) < 2 {
		return ""
	}
	return html.UnescapeString(strings.TrimSpace(match[1]))
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if limit <= 0 || len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func appendRef(refs *[]mediaRef, kind, src string) {
	if refs == nil || src == "" {
		return
	}
	*refs = append(*refs, mediaRef{Kind: kind, Src: src, Dest: strings.TrimPrefix(src, "chat-export/")})
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (m mediaIndex) image(md5 string) string {
	if md5 == "" {
		return ""
	}
	stem := m.byMsg[md5]
	if stem == "" {
		stem = md5
	}
	if src := m.images[stem]; src != "" {
		return src
	}
	return m.images[md5]
}

func (m mediaIndex) video(md5 string) (string, string) {
	stem := m.videoMD5[md5]
	if stem == "" {
		return "", ""
	}
	src := m.videoSrc[stem]
	if src == "" {
		return "", ""
	}
	poster := ""
	if _, ok := m.videoSrc[stem+".jpg"]; ok {
		poster = "media/" + stem + ".jpg"
	}
	return "media/" + stem + ".mp4", poster
}

func (m mediaIndex) file(md5 string) string {
	name := m.fileMD5[md5]
	if name == "" {
		return ""
	}
	if m.fileSrc[name] == "" {
		return ""
	}
	return "files/" + filepath.Base(name)
}

func (m mediaIndex) fileAbs(md5 string) string {
	name := m.fileMD5[md5]
	return filepath.Join("files", filepath.Base(name))
}

func parseLocalTime(year, month, day, hour, minute int64) int64 {
	if year <= 0 || month <= 0 || day <= 0 {
		return 0
	}
	return timeDateUnix(int(year), int(month), int(day), int(hour), int(minute))
}

//go:build wxhelper

package export

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	_ "modernc.org/sqlite"
)

type article struct {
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
	Views       int    `json:"-"`
	sources     []string
	publishTS   int64
}

var (
	tagPattern        = regexp.MustCompile(`(?s)<([A-Za-z0-9_]+)>(.*?)</[A-Za-z0-9_]+>`)
	cdataPattern      = regexp.MustCompile(`(?s)^\s*<!\[CDATA\[(.*?)\]\]>\s*$`)
	mpURLPattern      = regexp.MustCompile(`https?://mp\.weixin\.qq\.com/[^\s"'<>]+`)
	createTimePattern = regexp.MustCompile(`(?s)<source[^>]*>.*?<createtime>(\d+)</createtime>`)
)

// ExportArticles collects articles from all five local sources and writes the
// normalized JSON. HTML is written separately so tests can assert on records.
func ExportArticles(ctx context.Context, config Config, decrypted string, progress func(Progress)) ([]article, error) {
	names := loadContactNames(filepath.Join(decrypted, "contact", "contact.db"))
	var all []article
	stages := []struct {
		name string
		load func() ([]article, error)
	}{
		{"push", func() ([]article, error) {
			return articlesFromBiz(filepath.Join(decrypted, "message", "biz_message_0.db"), names)
		}},
		{"favorite", func() ([]article, error) {
			return articlesFromFavorite(filepath.Join(decrypted, "favorite", "favorite.db"), names)
		}},
		{"history", func() ([]article, error) { return articlesFromHistory(config.HistoryRoot) }},
		{"chat", func() ([]article, error) {
			return articlesFromChat(filepath.Join(decrypted, "message", "message_0.db"), names)
		}},
		{"moments", func() ([]article, error) { return articlesFromSNS(filepath.Join(decrypted, "sns", "sns.db")) }},
	}
	report(progress, Progress{Stage: StageArticles, Detail: "sources", Total: len(stages)})
	for index, stage := range stages {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		items, err := stage.load()
		if err != nil {
			report(progress, Progress{Stage: StageArticles, Detail: stage.name + ": " + err.Error(), Done: index + 1, Total: len(stages)})
		} else {
			all = append(all, items...)
			report(progress, Progress{Stage: StageArticles, Detail: stage.name, Done: index + 1, Total: len(stages)})
		}
	}
	fillArticleAccounts(all)
	merged := mergeArticles(all)
	for index := range merged {
		setArticleTimes(&merged[index])
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].TS > merged[j].TS })
	data, err := json.MarshalIndent(merged, "", " ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(config.Output, "wechat-articles.json"), data, 0o600); err != nil {
		return nil, err
	}
	return merged, nil
}

func openReadOnly(path string) (*sql.DB, error) {
	if !isFile(path) {
		return nil, fmt.Errorf("missing %s", filepath.Base(path))
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return nil, err
	}
	return db, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func decodeContent(value any, compressed any) string {
	var raw []byte
	switch typed := value.(type) {
	case []byte:
		raw = typed
	case string:
		return typed
	default:
		return ""
	}
	if asInt(compressed) == 4 {
		decoder, err := zstd.NewReader(nil)
		if err == nil {
			if plain, err := decoder.DecodeAll(raw, nil); err == nil {
				decoder.Close()
				return string(plain)
			}
			decoder.Close()
		}
	}
	return string(raw)
}

func asInt(value any) int {
	switch typed := value.(type) {
	case int64:
		return int(typed)
	case int:
		return typed
	case float64:
		return int(typed)
	case string:
		n, _ := strconv.Atoi(typed)
		return n
	default:
		return 0
	}
}

func cleanText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func xmlTag(source, name string) string {
	pattern := regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(name) + `>(.*?)</` + regexp.QuoteMeta(name) + `>`)
	match := pattern.FindStringSubmatch(source)
	if len(match) < 2 {
		return ""
	}
	value := strings.TrimSpace(match[1])
	if cdata := cdataPattern.FindStringSubmatch(value); len(cdata) > 1 {
		value = cdata[1]
	}
	return html.UnescapeString(strings.TrimSpace(value))
}

func rawXMLTag(source, name string) string {
	pattern := regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(name) + `>(.*?)</` + regexp.QuoteMeta(name) + `>`)
	match := pattern.FindStringSubmatch(source)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimSpace(match[1])
}

func xmlTags(source, name string) []string {
	pattern := regexp.MustCompile(`(?s)<` + regexp.QuoteMeta(name) + `>(.*?)</` + regexp.QuoteMeta(name) + `>`)
	var out []string
	for _, match := range pattern.FindAllStringSubmatch(source, -1) {
		value := strings.TrimSpace(match[1])
		if cdata := cdataPattern.FindStringSubmatch(value); len(cdata) > 1 {
			value = cdata[1]
		}
		out = append(out, html.UnescapeString(strings.TrimSpace(value)))
	}
	return out
}

func loadContactNames(path string) map[string]string {
	names := map[string]string{}
	db, err := openReadOnly(path)
	if err != nil {
		return names
	}
	defer db.Close()
	rows, err := db.Query(`select username, nick_name, remark from contact`)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var username, nick, remark string
		if rows.Scan(&username, &nick, &remark) == nil && username != "" {
			names[username] = cleanText(remark)
			if names[username] == "" {
				names[username] = cleanText(nick)
			}
		}
	}
	return names
}

func messageTables(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`select name from sqlite_master where type='table' and name like 'Msg\_%' escape '\'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			tables = append(tables, name)
		}
	}
	return tables, nil
}

func articlesFromBiz(path string, names map[string]string) ([]article, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`select rowid, user_name from Name2Id`)
	if err != nil {
		return nil, err
	}
	idToUser := map[int64]string{}
	userToID := map[string]int64{}
	for rows.Next() {
		var id int64
		var user string
		if rows.Scan(&id, &user) == nil {
			idToUser[id] = user
			userToID[user] = id
		}
	}
	rows.Close()
	tables, err := messageTables(db)
	if err != nil {
		return nil, err
	}
	var out []article
	for _, table := range tables {
		account := ""
		hash := strings.TrimPrefix(table, "Msg_")
		for user := range userToID {
			if md5Hex(user) == hash {
				account = user
				break
			}
		}
		rows, err := db.Query(fmt.Sprintf(`select create_time, local_type, message_content, WCDB_CT_message_content, real_sender_id from "%s"`, table))
		if err != nil {
			continue
		}
		for rows.Next() {
			var ts, localType int64
			var content, compressed any
			var senderID int64
			if rows.Scan(&ts, &localType, &content, &compressed, &senderID) != nil || localType&0xFFFF != 49 {
				continue
			}
			xml := decodeContent(content, compressed)
			if !strings.Contains(xml, "mp.weixin.qq.com") {
				continue
			}
			link := xmlTag(xml, "url")
			if !strings.Contains(link, "mp.weixin.qq.com") || strings.Contains(link, "waerrpage") {
				continue
			}
			title := cleanText(xmlTag(xml, "title"))
			if title == "" {
				continue
			}
			source := ""
			if match := regexp.MustCompile(`(?s)<mmreader>.*?<name>\s*<!\[CDATA\[(.*?)\]\]>`).FindStringSubmatch(xml); len(match) > 1 {
				source = cleanText(match[1])
			}
			if source == "" {
				source = names[idToUser[senderID]]
			}
			if source == "" {
				source = names[account]
			}
			out = append(out, article{Title: title, URL: link, Account: source, AccountID: account, TS: ts, publishTS: ts, sources: []string{"推送"}})
		}
		rows.Close()
	}
	return out, nil
}

func articlesFromFavorite(path string, names map[string]string) ([]article, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`select local_id, update_time, content from fav_db_item`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []article
	for rows.Next() {
		var localID int64
		var updateTime any
		var content any
		if rows.Scan(&localID, &updateTime, &content) != nil {
			continue
		}
		xml := decodeContent(content, nil)
		if !strings.Contains(xml, "mp.weixin.qq.com") {
			continue
		}
		title := ""
		for _, tag := range []string{"datatitle", "pagetitle", "title", "desc"} {
			title = cleanText(html.UnescapeString(stripTags(rawXMLTag(xml, tag))))
			if title != "" {
				break
			}
		}
		link := ""
		for _, tag := range []string{"clean_url", "link", "stream_weburl", "url"} {
			candidate := xmlTag(xml, tag)
			if strings.Contains(candidate, "mp.weixin.qq.com") {
				link = candidate
				break
			}
		}
		if link == "" {
			continue
		}
		source := cleanText(xmlTag(xml, "srcdisplayname"))
		account := cleanText(xmlTag(xml, "srcusername"))
		if source == "" {
			brand := cleanText(xmlTag(xml, "brandid"))
			if !strings.HasPrefix(brand, "gh_") {
				fromUser := cleanText(xmlTag(xml, "fromusr"))
				if strings.HasPrefix(fromUser, "gh_") {
					brand = fromUser
				} else {
					brand = ""
				}
			}
			source = names[brand]
			if account == "" {
				account = brand
			}
		}
		publishTS := int64(0)
		if match := createTimePattern.FindStringSubmatch(xml); len(match) > 1 {
			publishTS, _ = strconv.ParseInt(match[1], 10, 64)
		}
		if title == "" {
			title = "(无标题)"
		}
		if !strings.HasPrefix(account, "gh_") {
			account = ""
		}
		out = append(out, article{Title: title, URL: link, Account: source, AccountID: account,
			TS: int64(asInt(updateTime)), publishTS: publishTS,
			sources: []string{"收藏"}})
	}
	return out, nil
}

func stripTags(value string) string {
	return regexp.MustCompile(`<[^>]+>`).ReplaceAllString(value, "")
}

func articlesFromChat(path string, names map[string]string) ([]article, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tables, err := messageTables(db)
	if err != nil {
		return nil, err
	}
	var out []article
	for _, table := range tables {
		rows, err := db.Query(fmt.Sprintf(`select create_time, message_content, WCDB_CT_message_content from "%s" where (local_type & 65535) = 49`, table))
		if err != nil {
			continue
		}
		for rows.Next() {
			var ts int64
			var content, compressed any
			if rows.Scan(&ts, &content, &compressed) != nil {
				continue
			}
			xml := decodeContent(content, compressed)
			if !strings.Contains(xml, "mp.weixin.qq.com") || strings.Contains(xml, "waerrpage") {
				continue
			}
			link := xmlTag(xml, "url")
			if !strings.Contains(link, "mp.weixin.qq.com") || strings.Contains(link, "waerrpage") {
				continue
			}
			title := cleanText(xmlTag(xml, "title"))
			if title == "" {
				title = cleanText(xmlTag(xml, "des"))
			}
			if title == "" {
				continue
			}
			source := ""
			if match := regexp.MustCompile(`(?s)<mmreader>.*?<name>\s*<!\[CDATA\[(.*?)\]\]>`).FindStringSubmatch(xml); len(match) > 1 {
				source = cleanText(match[1])
			}
			out = append(out, article{Title: title, URL: link, Account: source, TS: ts, sources: []string{"聊天分享"}})
		}
		rows.Close()
	}
	return out, nil
}

func articlesFromSNS(path string) ([]article, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`select content from SnsTimeLine`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []article
	for rows.Next() {
		var content any
		if rows.Scan(&content) != nil {
			continue
		}
		xml := decodeContent(content, nil)
		if !strings.Contains(xml, "mp.weixin.qq.com") {
			continue
		}
		title := cleanText(xmlTag(xml, "title"))
		if title == "" {
			title = cleanText(xmlTag(xml, "contentDesc"))
		}
		link := xmlTag(xml, "url")
		if !strings.Contains(link, "mp.weixin.qq.com") {
			if match := mpURLPattern.FindString(xml); match != "" {
				link = html.UnescapeString(match)
			}
		}
		if title == "" || !strings.Contains(link, "mp.weixin.qq.com") {
			continue
		}
		ts, _ := strconv.ParseInt(xmlTag(xml, "createTime"), 10, 64)
		source := cleanText(xmlTag(xml, "sourcedisplayname"))
		if source == "" {
			source = cleanText(xmlTag(xml, "nickname"))
		}
		out = append(out, article{Title: title, URL: link, Account: source, TS: ts, sources: []string{"朋友圈"}})
	}
	return out, nil
}

func articlesFromHistory(root string) ([]article, error) {
	if root == "" || !isDir(root) {
		return nil, nil
	}
	matches, _ := filepath.Glob(filepath.Join(root, "*", "History"))
	var out []article
	for _, path := range matches {
		temp, err := os.CreateTemp("", "motty-wxhistory-*.db")
		if err != nil {
			continue
		}
		name := temp.Name()
		_ = temp.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			_ = os.Remove(name)
			continue
		}
		if err := os.WriteFile(name, data, 0o600); err != nil {
			_ = os.Remove(name)
			continue
		}
		db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(name)+"?mode=ro")
		if err != nil {
			_ = os.Remove(name)
			continue
		}
		rows, err := db.Query(`select url, title, visit_count, last_visit_time from urls where url like '%mp.weixin.qq.com%'`)
		if err == nil {
			for rows.Next() {
				var link, title string
				var views, chromiumTime int64
				if rows.Scan(&link, &title, &views, &chromiumTime) != nil || chromiumTime == 0 {
					continue
				}
				ts := chromiumTime/1_000_000 - 11644473600
				if title == "" {
					title = "(无标题)"
				}
				if views <= 0 {
					views = 1
				}
				out = append(out, article{Title: cleanText(title), URL: link, TS: ts, Views: int(views), sources: []string{"浏览"}})
			}
			rows.Close()
		}
		_ = db.Close()
		_ = os.Remove(name)
	}
	return out, nil
}

func fillArticleAccounts(articles []article) {
	bizNames := map[string]string{}
	for _, item := range articles {
		if item.Account != "" {
			if biz := bizID(item.URL); biz != "" {
				if _, ok := bizNames[biz]; !ok {
					bizNames[biz] = item.Account
				}
			}
		}
	}
	for index := range articles {
		if articles[index].Account == "" {
			if name := bizNames[bizID(articles[index].URL)]; name != "" {
				articles[index].Account = name
			}
		}
	}
}

func bizID(link string) string {
	parsed, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return parsed.Query().Get("__biz")
}

type queryField struct {
	name  string
	value string
}

// parseQueryFields mirrors urllib.parse.parse_qs: it keeps the insertion order,
// uses only the first value of repeated keys, decodes percent escapes and plus
// signs, and drops blank values.
func parseQueryFields(raw string) ([]queryField, map[string]string) {
	var fields []queryField
	values := map[string]string{}
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		parts := strings.SplitN(pair, "=", 2)
		name, err := url.QueryUnescape(parts[0])
		if err != nil {
			continue
		}
		value := ""
		if len(parts) == 2 {
			value, err = url.QueryUnescape(parts[1])
			if err != nil {
				continue
			}
		}
		if value == "" {
			continue
		}
		if _, exists := values[name]; exists {
			continue
		}
		values[name] = value
		fields = append(fields, queryField{name: name, value: value})
	}
	return fields, values
}

func normalizeArticleURL(link string) (string, string) {
	link = html.UnescapeString(strings.TrimSpace(link))
	if link == "" {
		return "", ""
	}
	if strings.HasPrefix(link, "http://") {
		link = "https://" + link[7:]
	}
	parsed, err := url.Parse(link)
	if err != nil {
		return link, link
	}
	if !strings.Contains(parsed.Host, "mp.weixin.qq.com") {
		clean := strings.Split(link, "#")[0]
		return clean, clean
	}
	fields, values := parseQueryFields(parsed.RawQuery)
	if values["__biz"] != "" && values["mid"] != "" {
		idx := values["idx"]
		if idx == "" {
			idx = "1"
		}
		key := "mp:" + values["__biz"] + ":" + values["mid"] + ":" + idx
		if sn := values["sn"]; sn != "" {
			key += ":" + sn
		}
		parts := make([]string, 0, len(fields))
		for _, field := range fields {
			switch field.name {
			case "__biz", "mid", "idx", "sn", "chksm":
				parts = append(parts, field.name+"="+field.value)
			}
		}
		parsed.RawQuery = strings.Join(parts, "&")
		parsed.Fragment = ""
		return key, parsed.String()
	}
	if strings.HasPrefix(parsed.Path, "/s/") {
		key := "mp:short:" + strings.Trim(strings.TrimPrefix(parsed.Path, "/s/"), "/")
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return key, parsed.String()
	}
	clean := strings.Split(link, "#")[0]
	return clean, clean
}

func articleTitleKey(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), ""))
}

func articlePublishTS(item article) int64 {
	if item.publishTS != 0 {
		return item.publishTS
	}
	for _, source := range item.sources {
		if source == "推送" {
			return item.TS
		}
	}
	return 0
}

func mergeArticles(all []article) []article {
	merged := map[string]*article{}
	var order []string
	for _, item := range all {
		key, link := normalizeArticleURL(item.URL)
		if key == "" {
			continue
		}
		current, ok := merged[key]
		if !ok {
			copy := item
			copy.URL = link
			copy.sources = append([]string(nil), item.sources...)
			copy.publishTS = articlePublishTS(copy)
			merged[key] = &copy
			order = append(order, key)
			continue
		}
		current.sources = appendUnique(current.sources, item.sources...)
		if current.Account == "" {
			current.Account = item.Account
		}
		if current.AccountID == "" {
			current.AccountID = item.AccountID
		}
		if current.publishTS == 0 {
			current.publishTS = articlePublishTS(item)
		}
		if item.TS > current.TS {
			current.TS = item.TS
		}
	}
	byTitle := map[string][]*article{}
	for _, key := range order {
		item := merged[key]
		if item.TS == 0 {
			continue
		}
		titleKey := articleTitleKey(item.Title)
		byTitle[titleKey] = append(byTitle[titleKey], item)
	}
	dropped := map[*article]bool{}
	for titleKey, group := range byTitle {
		if len(group) < 2 || len([]rune(titleKey)) < 6 {
			continue
		}
		accounts := map[string]bool{}
		for _, item := range group {
			if item.Account != "" {
				accounts[item.Account] = true
			}
		}
		if len(accounts) > 1 {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool {
			iAccount := group[i].Account != ""
			jAccount := group[j].Account != ""
			if iAccount != jAccount {
				return iAccount
			}
			if len(group[i].sources) != len(group[j].sources) {
				return len(group[i].sources) > len(group[j].sources)
			}
			return group[i].TS > group[j].TS
		})
		base := group[0]
		for _, item := range group[1:] {
			base.sources = appendUnique(base.sources, item.sources...)
			if base.Account == "" {
				base.Account = item.Account
			}
			if base.publishTS == 0 {
				base.publishTS = articlePublishTS(*item)
			}
			if item.TS > base.TS {
				base.TS = item.TS
			}
			dropped[item] = true
		}
	}
	out := make([]article, 0, len(order))
	for _, key := range order {
		item := merged[key]
		if item != nil && item.TS > 0 && !dropped[item] {
			out = append(out, *item)
		}
	}
	return out
}

func appendUnique(target []string, values ...string) []string {
	for _, value := range values {
		found := false
		for _, existing := range target {
			if existing == value {
				found = true
				break
			}
		}
		if !found {
			target = append(target, value)
		}
	}
	return target
}

func setArticleTimes(item *article) {
	stamp := time.Unix(item.TS, 0).Local()
	item.DisplayTime = stamp.Format("2006-01-02 15:04")
	item.YearMonth = stamp.Format("2006-01")
	if item.publishTS > 0 {
		item.PublishDate = time.Unix(item.publishTS, 0).Local().Format("2006-01-02")
		item.CollectedTS = item.publishTS
	}
	item.Source = strings.Join(item.sources, "、")
}

func md5Hex(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

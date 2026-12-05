//go:build wxhelper

package workbench

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/audio"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/i18n"
	"motty/internal/wechat"
	wechatexport "motty/internal/wechat/export"
)

type wechatTab uint8

const (
	wechatTabOverview wechatTab = iota
	wechatTabChat
	wechatTabArticles
	wechatTabVoice
	wechatTabSearch
)

func (tab wechatTab) name() string {
	switch tab {
	case wechatTabChat:
		return "chat"
	case wechatTabArticles:
		return "articles"
	case wechatTabVoice:
		return "voice"
	case wechatTabSearch:
		return "search"
	}
	return "overview"
}

func wechatTabFromName(name string) (wechatTab, bool) {
	switch strings.TrimSpace(name) {
	case "chat":
		return wechatTabChat, true
	case "articles":
		return wechatTabArticles, true
	case "voice":
		return wechatTabVoice, true
	case "search":
		return wechatTabSearch, true
	case "overview":
		return wechatTabOverview, true
	}
	return wechatTabOverview, false
}

type wechatImportResult struct {
	stats wechat.Stats
	err   error
}

type wechatExportResult struct {
	result wechatexport.Result
	err    error
}

type weChatThumb struct {
	bitmap  gfx.Bitmap
	err     string
	loading bool
	lastUse uint64
}

type weChatThumbResult struct {
	key    string
	bitmap gfx.Bitmap
	err    error
}

type weChatAudioDone struct {
	token   uint64
	message string
}

type wechatState struct {
	archive   *wechat.Archive
	loaded    bool
	loadErr   string
	tab       wechatTab
	importDir string
	// liveExport is the reader's consent to read the running client's keys and
	// decrypt its databases. It is saved with the window and off by default.
	liveExport bool
	// keepDecrypted leaves keys.json and decrypted/ behind after a live export.
	// It is only meaningful while liveExport is on.
	keepDecrypted bool

	importing     bool
	importStarted time.Time
	imports       chan wechatImportResult
	progressCh    chan wechat.ImportProgress
	progress      wechat.ImportProgress
	status        string

	// selfWXID is the account that counts as the reader in exported chats. It
	// is a local setting, never a name baked into the source, and it is saved
	// in state.json rather than shown to anyone else.
	selfWXID string

	exporting        bool
	exportStarted    time.Time
	exportSource     string
	exportOutput     string
	exports          chan wechatExportResult
	exportProgressCh chan wechatexport.Progress
	exportProgress   wechatexport.Progress

	overview        wechat.Overview
	sessions        []wechat.Session
	messages        map[string][]wechat.Message
	articles        []wechat.Article
	voices          []wechat.Voice
	voiceByKey      map[string]wechat.Voice
	voicesBySession map[string][]wechat.Voice

	sessionQuery       ui.Field
	sessionQueryShown  string
	messageQuery       ui.Field
	messageQueryShown  string
	messageKind        string
	messageKinds       []string
	messageOnlySelf    bool
	articleQuery       ui.Field
	articleQueryShown  string
	articleSource      string
	articleMonth       string
	articleMonths      []string
	articleAccount     string
	articleAccounts    []string
	articleTag         string
	articleTags        []string
	articleStarredOnly bool
	tags               []wechat.Tag
	tagMap             map[int64][]string
	tagInput           ui.Field
	voiceQuery         ui.Field
	voiceQueryShown    string
	searchQuery        ui.Field
	searchShown        string

	sessionRows []int
	messageRows []int
	articleRows []int
	voiceRows   []int
	search      wechat.SearchResults

	selectedSession string
	selectedArticle int64
	selectedVoice   int64

	sessionList ui.ListState
	messageList ui.ListState
	articleList ui.ListState
	voiceList   ui.ListState

	audioOutput   *audio.Output
	audioVoice    int64
	audioStarted  time.Time
	audioDuration int
	audioStatus   string
	audioDone     chan weChatAudioDone
	audioToken    uint64
	audioTick     chan struct{}
	audioTicking  bool
	audioMu       sync.Mutex

	thumbs       map[string]*weChatThumb
	thumbSlots   chan struct{}
	thumbResults chan weChatThumbResult
	thumbUse     uint64
}

func (state *State) ensureWeChatArchiveLoaded() {
	if state.wechat.loaded {
		return
	}
	state.loadWeChatArchive()
}

func (state *State) wechatArchivePath() string {
	dir := filepath.Dir(state.options.StatePath)
	if strings.TrimSpace(state.options.StatePath) == "" || dir == "." {
		if config, err := os.UserConfigDir(); err == nil {
			dir = filepath.Join(config, "motty")
		}
	}
	return filepath.Join(dir, "wechat", "archive.db")
}

func (state *State) loadWeChatArchive() {
	wechatState := &state.wechat
	if wechatState.archive != nil {
		wechatState.archive.Close()
		wechatState.archive = nil
	}
	archive, err := wechat.Open(state.wechatArchivePath())
	if err != nil {
		wechatState.loaded = true
		wechatState.loadErr = err.Error()
		return
	}
	wechatState.archive = archive
	wechatState.loaded = true
	wechatState.loadErr = ""
	state.reloadWeChatData()
}

func (state *State) reloadWeChatData() {
	wechatState := &state.wechat
	if wechatState.archive == nil {
		return
	}
	ctx := context.Background()
	overview, err := wechatState.archive.Overview(ctx)
	if err != nil {
		wechatState.loadErr = err.Error()
		return
	}
	sessions, err := wechatState.archive.Sessions(ctx)
	if err != nil {
		wechatState.loadErr = err.Error()
		return
	}
	messages := make(map[string][]wechat.Message, len(sessions))
	for _, session := range sessions {
		rows, err := wechatState.archive.Messages(ctx, session.ID)
		if err != nil {
			wechatState.loadErr = err.Error()
			return
		}
		messages[session.ID] = rows
	}
	articles, _, err := wechatState.archive.Articles(ctx, "", "all", 1<<20)
	if err != nil {
		wechatState.loadErr = err.Error()
		return
	}
	tags, err := wechatState.archive.Tags(ctx)
	if err != nil {
		wechatState.loadErr = err.Error()
		return
	}
	tagMap, err := wechatState.archive.ArticleTagMap(ctx)
	if err != nil {
		wechatState.loadErr = err.Error()
		return
	}
	for index := range articles {
		articles[index].Tags = append([]string(nil), tagMap[articles[index].ID]...)
	}
	voices, err := wechatState.archive.Voices(ctx, "")
	if err != nil {
		wechatState.loadErr = err.Error()
		return
	}
	wechatState.overview = overview
	wechatState.tags = tags
	wechatState.tagMap = tagMap
	wechatState.sessions = sessions
	wechatState.messages = messages
	wechatState.articles = articles
	wechatState.voices = voices
	wechatState.voiceByKey = indexWeChatVoices(voices)
	wechatState.voicesBySession = indexWeChatVoiceSessions(voices)
	wechatState.selectedSession = ""
	if len(sessions) > 0 {
		wechatState.selectedSession = sessions[0].ID
	}
	wechatState.selectedArticle = 0
	if len(articles) > 0 {
		wechatState.selectedArticle = articles[0].ID
	}
	wechatState.selectedVoice = 0
	if len(voices) > 0 {
		wechatState.selectedVoice = voices[0].ID
	}
	state.rebuildWeChatFacets()
	state.rebuildWeChatRows()
}

func (state *State) rebuildWeChatFacets() {
	wechatState := &state.wechat
	wechatState.messageKinds = append([]string{"all"}, []string{
		"text", "image", "voice", "video", "file", "link", "quote", "forward", "sticker", "mini", "app", "sys", "unknown",
	}...)
	wechatState.messageKind = "all"
	months := map[string]bool{"all": true}
	accounts := map[string]int{"all": 0}
	for _, article := range wechatState.articles {
		if article.YearMonth != "" {
			months[article.YearMonth] = true
		}
		name := article.Account
		if name == "" {
			name = state.wechatText2("Unknown account", "未知公众号")
		}
		accounts[name]++
	}
	wechatState.articleMonths = make([]string, 0, len(months))
	for month := range months {
		wechatState.articleMonths = append(wechatState.articleMonths, month)
	}
	sort.Slice(wechatState.articleMonths, func(i, j int) bool {
		if wechatState.articleMonths[i] == "all" {
			return true
		}
		if wechatState.articleMonths[j] == "all" {
			return false
		}
		return wechatState.articleMonths[i] > wechatState.articleMonths[j]
	})
	wechatState.articleAccounts = make([]string, 0, len(accounts))
	for name := range accounts {
		wechatState.articleAccounts = append(wechatState.articleAccounts, name)
	}
	sort.Slice(wechatState.articleAccounts, func(i, j int) bool {
		if wechatState.articleAccounts[i] == "all" {
			return true
		}
		if wechatState.articleAccounts[j] == "all" {
			return false
		}
		left, right := accounts[wechatState.articleAccounts[i]], accounts[wechatState.articleAccounts[j]]
		if left != right {
			return left > right
		}
		return wechatState.articleAccounts[i] < wechatState.articleAccounts[j]
	})
	wechatState.articleTags = make([]string, 0, len(wechatState.tags)+1)
	wechatState.articleTags = append(wechatState.articleTags, "all")
	for _, tag := range wechatState.tags {
		wechatState.articleTags = append(wechatState.articleTags, tag.Name)
	}
	wechatState.articleMonth, wechatState.articleAccount = "all", "all"
	wechatState.articleTag = "all"
}

func (state *State) rebuildWeChatRows() {
	wechatState := &state.wechat
	wechatState.sessionRows = wechatState.sessionRows[:0]
	query := strings.ToLower(strings.TrimSpace(wechatState.sessionQuery.Text()))
	wechatState.sessionQueryShown = query
	for index, session := range wechatState.sessions {
		if query != "" && !strings.Contains(strings.ToLower(session.Name), query) && !strings.Contains(strings.ToLower(session.ID), query) {
			continue
		}
		wechatState.sessionRows = append(wechatState.sessionRows, index)
	}
	state.rebuildWeChatMessageRows()
	state.rebuildWeChatArticleRows()
	state.rebuildWeChatVoiceRows()
	state.rebuildWeChatSearch()
}

func (state *State) rebuildWeChatMessageRows() {
	wechatState := &state.wechat
	wechatState.messageRows = wechatState.messageRows[:0]
	query := strings.ToLower(strings.TrimSpace(wechatState.messageQuery.Text()))
	wechatState.messageQueryShown = query
	kind := wechatState.messageKind
	if kind == "" {
		kind = "all"
	}
	for index, message := range wechatState.messages[wechatState.selectedSession] {
		if query != "" && !wechatMessageMatches(message, query) {
			continue
		}
		if kind != "all" && message.Kind != kind {
			continue
		}
		if wechatState.messageOnlySelf && !message.IsSelf {
			continue
		}
		wechatState.messageRows = append(wechatState.messageRows, index)
	}
	if wechatState.messageList.Selected() >= len(wechatState.messageRows) {
		wechatState.messageList.Select(-1)
	}
}

func wechatMessageMatches(message wechat.Message, query string) bool {
	return strings.Contains(strings.ToLower(message.Text), query) ||
		strings.Contains(strings.ToLower(message.Transcript), query) ||
		strings.Contains(strings.ToLower(message.Sender), query)
}

func (state *State) rebuildWeChatArticleRows() {
	wechatState := &state.wechat
	wechatState.articleRows = wechatState.articleRows[:0]
	query := strings.ToLower(strings.TrimSpace(wechatState.articleQuery.Text()))
	wechatState.articleQueryShown = query
	wechatState.articleSource = strings.TrimSpace(wechatState.articleSource)
	if wechatState.articleSource == "" {
		wechatState.articleSource = "all"
	}
	month := wechatState.articleMonth
	if month == "" {
		month = "all"
	}
	account := wechatState.articleAccount
	if account == "" {
		account = "all"
	}
	tag := wechatState.articleTag
	if tag == "" {
		tag = "all"
	}
	for index, article := range wechatState.articles {
		if wechatState.articleStarredOnly && !article.Starred {
			continue
		}
		if tag != "all" {
			found := false
			for _, name := range article.Tags {
				if name == tag {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if query != "" && !strings.Contains(strings.ToLower(article.Title), query) && !strings.Contains(strings.ToLower(article.Account), query) {
			continue
		}
		if wechatState.articleSource != "" && wechatState.articleSource != "all" && !strings.Contains(article.Source, wechatState.articleSource) {
			continue
		}
		if month != "all" && article.YearMonth != month {
			continue
		}
		if account != "all" {
			name := article.Account
			if name == "" {
				name = state.wechatText2("Unknown account", "未知公众号")
			}
			if name != account {
				continue
			}
		}
		wechatState.articleRows = append(wechatState.articleRows, index)
	}
	if wechatState.articleList.Selected() >= len(wechatState.articleRows) {
		wechatState.articleList.Select(-1)
	}
}

func (state *State) rebuildWeChatVoiceRows() {
	wechatState := &state.wechat
	wechatState.voiceRows = wechatState.voiceRows[:0]
	query := strings.ToLower(strings.TrimSpace(wechatState.voiceQuery.Text()))
	wechatState.voiceQueryShown = query
	for index, voice := range wechatState.voices {
		if query != "" && !strings.Contains(strings.ToLower(voice.Transcript), query) &&
			!strings.Contains(strings.ToLower(voice.SessionName), query) &&
			!strings.Contains(strings.ToLower(voice.Sender), query) {
			continue
		}
		wechatState.voiceRows = append(wechatState.voiceRows, index)
	}
	if wechatState.voiceList.Selected() >= len(wechatState.voiceRows) {
		wechatState.voiceList.Select(-1)
	}
}

func (state *State) rebuildWeChatSearch() {
	wechatState := &state.wechat
	query := strings.TrimSpace(wechatState.searchQuery.Text())
	wechatState.searchShown = query
	wechatState.search = wechat.SearchResults{Query: query}
	if query == "" {
		return
	}
	lower := strings.ToLower(query)
	for _, sessionID := range wechatState.sessionIDs() {
		for _, message := range wechatState.messages[sessionID] {
			if !wechatMessageMatches(message, lower) {
				continue
			}
			wechatState.search.MessageHit++
			if len(wechatState.search.Messages) < 40 {
				wechatState.search.Messages = append(wechatState.search.Messages, message)
			}
		}
	}
	for _, article := range wechatState.articles {
		if !strings.Contains(strings.ToLower(article.Title), lower) && !strings.Contains(strings.ToLower(article.Account), lower) {
			continue
		}
		wechatState.search.ArticleHit++
		if len(wechatState.search.Articles) < 40 {
			wechatState.search.Articles = append(wechatState.search.Articles, article)
		}
	}
	for _, voice := range wechatState.voices {
		if !strings.Contains(strings.ToLower(voice.Transcript), lower) &&
			!strings.Contains(strings.ToLower(voice.SessionName), lower) &&
			!strings.Contains(strings.ToLower(voice.Sender), lower) {
			continue
		}
		wechatState.search.VoiceHit++
		if len(wechatState.search.Voices) < 40 {
			wechatState.search.Voices = append(wechatState.search.Voices, voice)
		}
	}
}

func wechatChoiceValue(values []string, index int) string {
	if index < 0 || index >= len(values) {
		return "all"
	}
	return values[index]
}

func (wechatState *wechatState) sessionIDs() []string {
	ids := make([]string, 0, len(wechatState.sessions))
	for _, session := range wechatState.sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

func (state *State) selectedWeChatSession() (wechat.Session, bool) {
	for _, session := range state.wechat.sessions {
		if session.ID == state.wechat.selectedSession {
			return session, true
		}
	}
	return wechat.Session{}, false
}

func (state *State) selectedWeChatArticle() (wechat.Article, bool) {
	for _, article := range state.wechat.articles {
		if article.ID == state.wechat.selectedArticle {
			return article, true
		}
	}
	return wechat.Article{}, false
}

func (state *State) reloadWeChatDataKeepingArticle(id int64) {
	state.wechat.selectedArticle = id
	state.reloadWeChatData()
	state.wechat.selectedArticle = id
	state.rebuildWeChatArticleRows()
	state.syncWeChatArticleSelection()
	state.wakeWeChat()
}

func (state *State) selectedWeChatVoice() (wechat.Voice, bool) {
	for _, voice := range state.wechat.voices {
		if voice.ID == state.wechat.selectedVoice {
			return voice, true
		}
	}
	return wechat.Voice{}, false
}

func (state *State) isWeChatHit(id gfx.ID) bool {
	return id == hitWeChatTabOverview || id == hitWeChatTabChat || id == hitWeChatTabArticles ||
		id == hitWeChatTabVoice || id == hitWeChatTabSearch || id == hitWeChatImport ||
		id == hitWeChatSync || id == hitWeChatChooseSource || id == hitWeChatSelfAccount || id == hitWeChatSettings || id == hitWeChatOnlySelf || id == hitWeChatRefresh || id == hitWeChatOpenArticle || id == hitWeChatPlayVoice ||
		id == hitWeChatStopVoice || id == hitWeChatArticleStar || id == hitWeChatStarToggle || id == hitWeChatAddTag ||
		id.Scope() == hitWeChatArticleTagRemove || id.Scope() == hitWeChatSearchMessages ||
		id.Scope() == hitWeChatSearchArticles || id.Scope() == hitWeChatSearchVoices ||
		id.Scope() == hitWeChatArticleSource || id.Scope() == hitWeChatMessageVoice
}

func (state *State) handleWeChatClick(id gfx.ID) {
	switch {
	case id.Scope() == hitWeChatMessageVoice:
		index := item(id)
		if index < 0 || index >= len(state.wechat.messageRows) {
			return
		}
		rowIndex := state.wechat.messageRows[index]
		rows := state.wechat.messages[state.wechat.selectedSession]
		if rowIndex < 0 || rowIndex >= len(rows) {
			return
		}
		voice, ok := state.wechatVoiceForMessage(rows[rowIndex])
		if !ok {
			return
		}
		if state.wechat.audioVoice == voice.ID {
			state.stopWeChatVoice()
			state.wechat.audioStatus = ""
		} else {
			state.playWeChatVoiceClip(voice.ID, state.wechatVoicePath(voice.WAVPath), voice.DurationMS)
		}
		return
	case id.Scope() == hitWeChatSearchMessages:
		if index := item(id); index >= 0 && index < len(state.wechat.search.Messages) {
			state.focusWeChatMessage(state.wechat.search.Messages[index])
		}
		return
	case id.Scope() == hitWeChatArticleSource:
		if index := item(id); index >= 0 && index < len(weChatArticleSources) {
			state.wechat.articleSource = weChatArticleSources[index].value
			state.rebuildWeChatArticleRows()
		}
		return
	case id.Scope() == hitWeChatArticleTagRemove:
		article, ok := state.selectedWeChatArticle()
		if !ok || state.wechat.archive == nil {
			return
		}
		names := state.wechat.tagMap[article.ID]
		index := item(id)
		if index < 0 || index >= len(names) {
			return
		}
		ctx := context.Background()
		tags, err := state.wechat.archive.Tags(ctx)
		if err != nil {
			state.wechat.status = err.Error()
			state.wakeWeChat()
			return
		}
		for _, tag := range tags {
			if tag.Name != names[index] {
				continue
			}
			err = state.wechat.archive.SetArticleTag(ctx, article.ID, tag.ID, false)
			break
		}
		if err != nil {
			state.wechat.status = err.Error()
			state.wakeWeChat()
			return
		}
		state.wechat.status = fmt.Sprintf(state.wechatText2("Tag removed: %s", "已移除标签：%s"), names[index])
		state.reloadWeChatDataKeepingArticle(article.ID)
		return
	case id.Scope() == hitWeChatSearchArticles:
		if index := item(id); index >= 0 && index < len(state.wechat.search.Articles) {
			article := state.wechat.search.Articles[index]
			state.wechat.selectedArticle = article.ID
			state.wechat.tab = wechatTabArticles
			state.wechat.articleQuery.SetText("")
			state.wechat.articleSource = "all"
			state.rebuildWeChatArticleRows()
		}
		return
	case id.Scope() == hitWeChatSearchVoices:
		if index := item(id); index >= 0 && index < len(state.wechat.search.Voices) {
			voice := state.wechat.search.Voices[index]
			state.wechat.selectedVoice = voice.ID
			state.wechat.tab = wechatTabVoice
			state.wechat.voiceQuery.SetText("")
			state.rebuildWeChatVoiceRows()
		}
		return
	}
	switch id {
	case hitWeChatTabOverview:
		state.wechat.tab = wechatTabOverview
	case hitWeChatTabChat:
		state.wechat.tab = wechatTabChat
	case hitWeChatTabArticles:
		state.wechat.tab = wechatTabArticles
	case hitWeChatTabVoice:
		state.wechat.tab = wechatTabVoice
	case hitWeChatTabSearch:
		state.wechat.tab = wechatTabSearch
	case hitWeChatRefresh:
		state.reloadWeChatData()
		if state.wechat.loadErr == "" {
			state.wechat.status = state.wechatText2("Archive refreshed", "档案已刷新")
		}
	case hitWeChatImport:
		state.chooseWeChatExport()
	case hitWeChatSync:
		state.startWeChatSync()
	case hitWeChatChooseSource:
		state.chooseWeChatSourceDir()
	case hitWeChatSelfAccount:
		state.openWeChatSelfAccountForm()
	case hitWeChatSettings:
		state.openWeChatSettings()
	case hitWeChatOnlySelf:
		state.wechat.messageOnlySelf = !state.wechat.messageOnlySelf
		state.rebuildWeChatMessageRows()
	case hitWeChatArticleStar:
		state.wechat.articleStarredOnly = !state.wechat.articleStarredOnly
		state.rebuildWeChatArticleRows()
	case hitWeChatStarToggle:
		article, ok := state.selectedWeChatArticle()
		if !ok || state.wechat.archive == nil {
			return
		}
		starred := !article.Starred
		if err := state.wechat.archive.SetArticleStar(context.Background(), article.ID, starred); err != nil {
			state.wechat.status = err.Error()
			state.wakeWeChat()
			return
		}
		state.wechat.status = state.wechatText2("Important mark updated.", "重点标记已更新。")
		state.reloadWeChatDataKeepingArticle(article.ID)
	case hitWeChatAddTag:
		article, ok := state.selectedWeChatArticle()
		if !ok || state.wechat.archive == nil {
			return
		}
		name := strings.TrimSpace(state.wechat.tagInput.Text())
		if name == "" {
			state.wechat.status = state.wechatText2("Enter a tag name first.", "请先输入标签名。")
			state.wakeWeChat()
			return
		}
		ctx := context.Background()
		tag, err := state.wechat.archive.CreateTag(ctx, name)
		if err == nil {
			err = state.wechat.archive.SetArticleTag(ctx, article.ID, tag.ID, true)
		}
		if err != nil {
			state.wechat.status = err.Error()
			state.wakeWeChat()
			return
		}
		state.wechat.tagInput.SetText("")
		state.wechat.status = fmt.Sprintf(state.wechatText2("Tag added: %s", "已添加标签：%s"), tag.Name)
		state.reloadWeChatDataKeepingArticle(article.ID)
	case hitWeChatOpenArticle:
		article, ok := state.selectedWeChatArticle()
		if !ok || article.URL == "" {
			return
		}
		target, err := weChatArticleURL(article.URL)
		if err != nil {
			state.wechat.status = err.Error()
			return
		}
		if err := state.options.OpenURL(target); err != nil {
			state.wechat.status = err.Error()
		}
	case hitWeChatPlayVoice:
		state.playWeChatVoice()
	case hitWeChatStopVoice:
		state.stopWeChatVoice()
	}
}

func (state *State) focusWeChatMessage(message wechat.Message) {
	state.wechat.selectedSession = message.SessionID
	state.wechat.tab = wechatTabChat
	state.wechat.messageQuery.SetText("")
	state.rebuildWeChatRows()
	for index, rowIndex := range state.wechat.messageRows {
		if state.wechat.messages[message.SessionID][rowIndex].ID == message.ID {
			state.wechat.messageList.Select(index)
			break
		}
	}
}

func (state *State) chooseWeChatExport() {
	if state.wechat.importing {
		return
	}
	title := state.wechatText2("Choose an existing data folder", "选择已有数据目录")
	dir, err := state.options.OpenDirectory(app.OpenDirectoryOptions{Title: title, InitialDirectory: state.wechat.importDir})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		state.wechat.status = err.Error()
		return
	}
	if strings.TrimSpace(dir) == "" {
		return
	}
	state.startWeChatImport(dir)
}

// weChatLiveExportAllowed reports whether the reader has turned on the one
// path that reads the running WeChat client's database keys. A wxhelper build
// only makes the page possible; this setting is the consent, and it is off
// until the reader turns it on in the assistant's own settings.
func (state *State) weChatLiveExportAllowed() bool {
	return state.wechat.liveExport
}

// weChatArticleURL accepts only a web address for the "open article" action.
// The URL came out of an archive that may be hand-edited; handing `file:` or a
// custom scheme to the shell would open whatever the row named.
func weChatArticleURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("article link is not valid: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return "", errors.New("only http and https article links can be opened")
	}
	if parsed.Host == "" {
		return "", errors.New("article link has no host")
	}
	return parsed.String(), nil
}

// startWeChatSync is the one-click path. It never asks for directories: the
// account folder is remembered from a previous run or detected from the known
// WeChat install locations, and the sync data folder is derived from it.
func (state *State) startWeChatSync() {
	if state.wechat.exporting || state.wechat.importing {
		return
	}
	if !state.weChatLiveExportAllowed() {
		state.wechat.status = state.wechatText2(
			"Live sync is off. Import an existing export folder, or turn on live reading in WeChat settings.",
			"实时同步已关闭。请导入已有导出目录，或在「微信设置」里开启实时读取。")
		state.wakeWeChat()
		return
	}
	source, err := state.weChatSource()
	if err != nil {
		state.wechat.status = err.Error()
		state.wakeWeChat()
		return
	}
	state.wechat.status = state.wechatText2("Syncing from WeChat. Keep WeChat signed in.", "正在从微信同步，请保持微信已登录。")
	state.startWeChatExport(source, weChatSyncOutput(source), sourceParent(source), filepath.Base(source))
}

func (state *State) weChatSource() (string, error) {
	ctx := context.Background()
	if archive := state.wechat.archive; archive != nil {
		for _, key := range []string{"wechat_source", "wechat_source_dir"} {
			if saved := strings.TrimSpace(archive.Meta(ctx, key)); saved != "" {
				source, _, _ := normalizeWeChatExportSource(saved)
				if weChatSourceValid(source) {
					return source, nil
				}
			}
		}
	}
	if saved := strings.TrimSpace(state.wechat.exportSource); saved != "" {
		source, _, _ := normalizeWeChatExportSource(saved)
		if weChatSourceValid(source) {
			return source, nil
		}
	}
	if exportDir := strings.TrimSpace(state.wechat.overview.ExportDir); exportDir != "" {
		source, _, _ := normalizeWeChatExportSource(filepath.Dir(exportDir))
		if weChatSourceValid(source) {
			return source, nil
		}
	}
	if configured := strings.TrimSpace(os.Getenv("MOTTY_WECHAT_DIR")); configured != "" {
		source, _, _ := normalizeWeChatExportSource(configured)
		if weChatSourceValid(source) {
			return source, nil
		}
	}
	if source, ok := detectWeChatSource(); ok {
		return source, nil
	}
	return "", errors.New(state.wechatText2(
		"WeChat account folder not found. Open Overview and set it once, then Sync needs no further clicks.",
		"没有找到微信账号目录。请在「概览」里设置一次，之后点「同步」即可。"))
}

func weChatSourceValid(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func sourceParent(source string) string {
	source = filepath.Clean(source)
	if strings.EqualFold(filepath.Base(source), "db_storage") {
		return filepath.Dir(source)
	}
	return filepath.Dir(source)
}

func weChatSyncOutput(source string) string {
	return filepath.Join(source, "motty-export")
}

func detectWeChatSource() (string, bool) {
	roots := []string{}
	if configured := strings.TrimSpace(os.Getenv("MOTTY_WECHAT_FILES")); configured != "" {
		roots = append(roots, configured)
	}
	roots = append(roots, `D:\xwechat_files`, `E:\xwechat_files`)
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Documents", "xwechat_files"), filepath.Join(home, "xwechat_files"))
	}
	var best string
	var bestTime time.Time
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "wxid_") {
				continue
			}
			candidate := filepath.Join(root, entry.Name())
			dbDir := filepath.Join(candidate, "db_storage")
			info, err := os.Stat(dbDir)
			if err != nil || !info.IsDir() {
				continue
			}
			if best == "" || info.ModTime().After(bestTime) {
				best, bestTime = candidate, info.ModTime()
			}
		}
	}
	return best, best != ""
}

// chooseWeChatSourceDir is the one-time setup for an unusual install location.
func (state *State) chooseWeChatSourceDir() {
	if state.wechat.exporting || state.wechat.importing {
		return
	}
	initial := ""
	if source, err := state.weChatSource(); err == nil {
		initial = source
	}
	title := state.wechatText2("Set the WeChat account folder", "设置微信账号目录")
	dir, err := state.options.OpenDirectory(app.OpenDirectoryOptions{Title: title, InitialDirectory: initial})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		state.wechat.status = err.Error()
		state.wakeWeChat()
		return
	}
	source, _, _ := normalizeWeChatExportSource(dir)
	if !weChatSourceValid(source) {
		state.wechat.status = state.wechatText2("That folder is not a WeChat account folder.", "这个目录不是微信账号目录。")
		state.wakeWeChat()
		return
	}
	state.wechat.exportSource = source
	if archive, err := wechat.Open(state.wechatArchivePath()); err == nil {
		ctx := context.Background()
		err = archive.PutMeta(ctx, "wechat_source", source)
		if err == nil {
			err = archive.PutMeta(ctx, "wechat_output", weChatSyncOutput(source))
		}
		_ = archive.Close()
		if err != nil {
			state.wechat.status = err.Error()
			state.wakeWeChat()
			return
		}
	}
	state.wechat.status = fmt.Sprintf(state.wechatText2("Sync folder set to %s", "同步目录已设为 %s"), source)
	state.wakeWeChat()
}

func normalizeWeChatExportSource(dir string) (string, string, string) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if strings.EqualFold(filepath.Base(dir), "db_storage") {
		dir = filepath.Dir(dir)
	}
	base := filepath.Base(dir)
	if strings.HasPrefix(base, "wxid_") {
		return dir, filepath.Dir(dir), base
	}
	return dir, dir, ""
}

// openWeChatSelfAccountForm lets the reader name the account that counts as
// "me" in exported chats. It used to be guessed from a name in the source; a
// setting is both private and correct when the account changes.
func (state *State) openWeChatSelfAccountForm() {
	form := state.openForm(formDialog{
		title: state.wechatText2("My WeChat account", "我的微信账号"),
		description: state.wechatText2("The wxid used to tell your messages from the other side's. Stored locally only.",
			"用于区分你和其他人的消息的 wxid，只保存在本机。"),
		submit: state.wechatText2("Save", "保存"),
		run:    (*State).runSaveWeChatSelfAccount,
	},
		formField{
			label:       state.wechatText2("My wxid", "我的 wxid"),
			placeholder: state.wechatText2("wxid_…", "wxid_…"),
		},
	)
	form.set(0, state.wechat.selfWXID)
}

func (state *State) runSaveWeChatSelfAccount(form *formDialog) string {
	value := strings.TrimSpace(form.value(0))
	// Clearing the field is allowed: an empty value means "not configured",
	// which the export reports instead of silently attributing messages.
	state.wechat.selfWXID = value
	state.save()
	if value == "" {
		state.wechat.status = state.wechatText2("My account cleared. Messages will not be attributed until it is set again.",
			"已清除我的账号。重新设置前，消息不会区分发送方。")
	} else {
		state.wechat.status = state.wechatText2("My WeChat account saved locally.", "我的微信账号已保存到本机。")
	}
	state.wakeWeChat()
	return ""
}

// openWeChatSettings is the assistant's own settings dialog. Live reading is
// never turned on by a build tag or by launching an executable from a shell:
// the reader turns it on here, sees what it does, and can turn it off again.
// The second consent only appears while the first is on.
func (state *State) openWeChatSettings() {
	form := state.openForm(formDialog{
		title: state.wechatText2("WeChat settings", "微信设置"),
		description: state.wechatText2(
			"Live reading is the only path that reads the running WeChat client's database keys. Importing an existing export folder never needs it.",
			"实时读取是唯一会读取当前微信客户端数据库密钥的路径。只导入已有导出目录时不需要开启。"),
		submit: state.wechatText2("Save", "保存"),
		run:    (*State).runSaveWeChatSettings,
	})
	form.checkLabel = state.wechatText2("Read WeChat data live", "允许实时读取微信数据")
	form.checkDescription = state.wechatText2(
		"Motty reads the keys held by the running WeChat client and decrypts its local databases on this machine. Leave this off unless you are actively syncing.",
		"Motty 会读取当前微信客户端持有的密钥，并在本机解密其数据库。除非正在主动同步，否则请保持关闭。")
	form.checked = state.wechat.liveExport
	form.check2Label = state.wechatText2("Keep decrypted copies", "保留解密副本")
	form.check2Description = state.wechatText2(
		"Debug only. keys.json and decrypted/ stay on disk after the run, and anyone who can read them can read the archive without WeChat.",
		"仅用于调试。运行结束后 keys.json 和 decrypted/ 会留在磁盘上，能读取它们的人无需微信客户端也能读取归档。")
	form.checked2 = state.wechat.keepDecrypted
}

func (state *State) runSaveWeChatSettings(form *formDialog) string {
	live := form.checked
	// Keeping decrypted copies has no meaning without a live export. Clearing
	// the second switch too avoids a saved setting that would silently keep
	// plaintext keys the next time live reading is turned on.
	keep := live && form.checked2
	state.wechat.liveExport = live
	state.wechat.keepDecrypted = keep
	state.save()
	switch {
	case !live:
		state.wechat.status = state.wechatText2(
			"Live reading is off. The assistant imports existing export folders only.",
			"实时读取已关闭。助手只导入已有导出目录。")
	case keep:
		state.wechat.status = state.wechatText2(
			"Live reading is on. Decrypted keys and databases will be kept after the run.",
			"实时读取已开启。运行结束后会保留解密密钥和数据库副本。")
	default:
		state.wechat.status = state.wechatText2(
			"Live reading is on. Decrypted keys and databases are removed after the run.",
			"实时读取已开启。运行结束后会删除解密密钥和数据库副本。")
	}
	state.wakeWeChat()
	return ""
}

// weChatExportConfig is the single place a run's configuration is built. The
// reader's own account is a local setting; the data directory's wxid is a
// different thing and stays in WXID. Nothing is guessed from a name in source.
func (state *State) weChatExportConfig(source, output, dataRoot, wxid string) wechatexport.Config {
	keep := state.wechat.liveExport && state.wechat.keepDecrypted
	return wechatexport.Config{
		Source:        source,
		Output:        output,
		DataRoot:      dataRoot,
		WXID:          wxid,
		SelfWXID:      state.wechat.selfWXID,
		KeepDecrypted: keep,
	}
}

func (state *State) startWeChatExport(source, output, dataRoot, wxid string) {
	wechatState := &state.wechat
	if wechatState.exporting || wechatState.importing {
		return
	}
	if !state.weChatLiveExportAllowed() {
		wechatState.status = state.wechatText2(
			"Live export is off; import an existing folder instead.",
			"实时导出已关闭，请改为导入已有目录。")
		state.wakeWeChat()
		return
	}
	if strings.TrimSpace(output) == "" {
		output = filepath.Join(source, "motty-export")
	}
	wechatState.exporting = true
	wechatState.exportStarted = time.Now()
	wechatState.exportSource = source
	wechatState.exportOutput = output
	wechatState.status = state.wechatText2("Syncing data from WeChat. Keep WeChat signed in while keys are read.",
		"正在从微信同步数据。读取密钥时请保持微信已登录。")
	wechatState.exports = make(chan wechatExportResult, 1)
	wechatState.exportProgressCh = make(chan wechatexport.Progress, 16)
	wechatState.exportProgress = wechatexport.Progress{}
	results := wechatState.exports
	progressCh := wechatState.exportProgressCh
	config := state.weChatExportConfig(source, output, dataRoot, wxid)
	state.wakeWeChat()
	go func() {
		result, err := wechatexport.Run(context.Background(), config, func(value wechatexport.Progress) {
			select {
			case progressCh <- value:
			default:
			}
		})
		results <- wechatExportResult{result: result, err: err}
	}()
}

func (state *State) startWeChatImport(dir string) {
	wechatState := &state.wechat
	if wechatState.importing {
		return
	}
	wechatState.importing = true
	wechatState.importDir = dir
	wechatState.importStarted = time.Now()
	wechatState.status = state.wechatText2("Updating the local archive; unchanged data is skipped.", "正在更新本地档案，未变化的数据会跳过。")
	wechatState.imports = make(chan wechatImportResult, 1)
	wechatState.progressCh = make(chan wechat.ImportProgress, 8)
	wechatState.progress = wechat.ImportProgress{}
	progressCh := wechatState.progressCh
	path := state.wechatArchivePath()
	state.wakeWeChat()
	go func() {
		archive, err := wechat.Open(path)
		if err != nil {
			wechatState.imports <- wechatImportResult{err: err}
			return
		}
		defer archive.Close()
		ctx := context.Background()
		stats, err := archive.ImportDirWithProgress(ctx, dir, func(value wechat.ImportProgress) {
			select {
			case progressCh <- value:
			default:
			}
		})
		if err == nil && strings.TrimSpace(wechatState.exportSource) != "" {
			_ = archive.PutMeta(ctx, "wechat_source", wechatState.exportSource)
			_ = archive.PutMeta(ctx, "wechat_output", dir)
		}
		wechatState.imports <- wechatImportResult{stats: stats, err: err}
	}()
}

func (state *State) wakeWeChat() {
	if state.options.Invalidate != nil {
		state.options.Invalidate()
	}
}

func (state *State) pumpWeChat() {
	wechatState := &state.wechat
	if wechatState.audioDone == nil {
		wechatState.audioDone = make(chan weChatAudioDone, 1)
	}
	if wechatState.audioTick == nil {
		wechatState.audioTick = make(chan struct{}, 1)
	}
	if wechatState.thumbResults != nil {
		changed := false
		for {
			select {
			case result := <-wechatState.thumbResults:
				if item := wechatState.thumbs[result.key]; item != nil {
					item.loading = false
					item.bitmap = result.bitmap
					item.err = ""
					if result.err != nil {
						item.err = result.err.Error()
					}
				}
				changed = true
			default:
				goto thumbsDrained
			}
		}
	thumbsDrained:
		if changed {
			state.trimWeChatThumbs()
			state.wakeWeChat()
		}
	}

	select {
	case result := <-wechatState.audioDone:
		// A clip that was stopped or superseded must not clear the clip the
		// user is listening to now.
		if result.token != wechatState.audioToken {
			break
		}
		wechatState.audioMu.Lock()
		wechatState.audioOutput = nil
		wechatState.audioVoice = 0
		wechatState.audioStarted = time.Time{}
		wechatState.audioDuration = 0
		wechatState.audioMu.Unlock()
		if result.message == "" {
			wechatState.audioStatus = state.wechatText2("Playback finished.", "播放完成。")
		} else {
			wechatState.audioStatus = result.message
		}
	default:
	}

	if wechatState.audioOutput != nil && !wechatState.audioTicking {
		wechatState.audioTicking = true
		tick := wechatState.audioTick
		go func() {
			time.Sleep(180 * time.Millisecond)
			select {
			case tick <- struct{}{}:
			default:
			}
		}()
	}
	select {
	case <-wechatState.audioTick:
		wechatState.audioTicking = false
		if wechatState.audioOutput != nil {
			state.wakeWeChat()
		}
	default:
	}

	if wechatState.exportProgressCh != nil {
		for {
			select {
			case value := <-wechatState.exportProgressCh:
				wechatState.exportProgress = value
			default:
				goto exportProgressDrained
			}
		}
	}
exportProgressDrained:
	if wechatState.progressCh != nil {
		for {
			select {
			case value := <-wechatState.progressCh:
				wechatState.progress = value
			default:
				goto progressDrained
			}
		}
	}
progressDrained:
	if wechatState.exports != nil {
		select {
		case result := <-wechatState.exports:
			wechatState.exporting = false
			wechatState.exports = nil
			wechatState.exportProgressCh = nil
			wechatState.exportProgress = wechatexport.Progress{}
			if result.err != nil {
				wechatState.status = result.err.Error()
				state.wakeWeChat()
				return
			}
			wechatState.status = fmt.Sprintf(state.wechatText2("Synced %d articles, %d sessions, %d messages, %d voices and %d WAV files.",
				"已同步 %d 篇文章、%d 个会话、%d 条消息、%d 条语音和 %d 个 WAV 文件。"),
				result.result.Articles, result.result.Sessions, result.result.Messages,
				result.result.Voices, result.result.WAVs)
			if len(result.result.Warnings) > 0 {
				wechatState.status += fmt.Sprintf(state.wechatText2(" %d warnings.", " %d 条警告。"), len(result.result.Warnings))
			}
			state.startWeChatImport(wechatState.exportOutput)
		default:
		}
	}
	if wechatState.imports == nil {
		return
	}
	select {
	case result := <-wechatState.imports:
		wechatState.importing = false
		wechatState.imports = nil
		wechatState.progressCh = nil
		wechatState.progress = wechat.ImportProgress{}
		if result.err != nil {
			wechatState.status = result.err.Error()
			state.wakeWeChat()
			return
		}
		state.loadWeChatArchive()
		wechatState.status = fmt.Sprintf(state.wechatText2("Archive updated: %d articles, %d chats, %d messages and %d voice clips.",
			"档案已更新：%d 篇文章、%d 个会话、%d 条消息、%d 条语音。"),
			result.stats.Articles, result.stats.Sessions, result.stats.Messages, result.stats.Voices)
		if len(result.stats.Skipped) > 0 {
			wechatState.status += state.wechatText2(" Unchanged sources were skipped.", " 未变化的来源已跳过。")
		}
		state.wakeWeChat()
	default:
	}
}

func (state *State) wechatText(en, zh, tw string) string {
	switch state.language {
	case i18n.Chinese:
		return zh
	case i18n.TraditionalChinese:
		if tw != "" {
			return tw
		}
		return zh
	}
	return en
}

func (state *State) wechatText2(en, zh string) string {
	return state.wechatText(en, zh, zh)
}

func (state *State) wechatSessionKind(session wechat.Session) string {
	switch session.Kind {
	case "group":
		return state.wechatText2(fmt.Sprintf("Group · %d members", session.MemberCount), fmt.Sprintf("群聊 · %d 人", session.MemberCount))
	case "official":
		return state.wechatText2("Official account", "公众号")
	}
	return state.wechatText2("Direct chat", "私聊")
}

func (state *State) wechatVoicePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return path
	}
	export := strings.TrimSpace(state.wechat.overview.ExportDir)
	if export == "" {
		return path
	}
	relative := filepath.FromSlash(path)
	if strings.HasPrefix(filepath.ToSlash(relative), "wav/") {
		return filepath.Join(export, "voice", relative)
	}
	return filepath.Join(export, "voice", "wav", relative)
}

func indexWeChatVoices(voices []wechat.Voice) map[string]wechat.Voice {
	out := make(map[string]wechat.Voice)
	for _, voice := range voices {
		if voice.WAVPath == "" {
			continue
		}
		key := fmt.Sprintf("%s|%d", voice.SessionID, voice.TS)
		if current, ok := out[key]; ok && current.SvrID != 0 && voice.SvrID == 0 {
			continue
		}
		out[key] = voice
	}
	return out
}

func indexWeChatVoiceSessions(voices []wechat.Voice) map[string][]wechat.Voice {
	out := make(map[string][]wechat.Voice)
	for _, voice := range voices {
		if voice.WAVPath == "" {
			continue
		}
		out[voice.SessionID] = append(out[voice.SessionID], voice)
	}
	return out
}

func (state *State) wechatVoiceForMessage(message wechat.Message) (wechat.Voice, bool) {
	if message.Kind != "voice" {
		return wechat.Voice{}, false
	}
	if voice, ok := state.wechat.voiceByKey[fmt.Sprintf("%s|%d", message.SessionID, message.TS)]; ok && voice.WAVPath != "" {
		return voice, true
	}
	// The exporter records voice times a few seconds apart from the chat row
	// in some builds, so fall back to the nearest clip in the same chat.
	var best wechat.Voice
	bestDelta := int64(5)
	for _, voice := range state.wechat.voicesBySession[message.SessionID] {
		delta := voice.TS - message.TS
		if delta < 0 {
			delta = -delta
		}
		if delta > bestDelta {
			continue
		}
		if message.DurationMS > 0 && voice.DurationMS > 0 {
			durationDelta := voice.DurationMS - int(message.DurationMS)
			if durationDelta < 0 {
				durationDelta = -durationDelta
			}
			if durationDelta > 600 {
				continue
			}
		}
		if best.WAVPath == "" || delta < bestDelta {
			best, bestDelta = voice, delta
		}
	}
	return best, best.WAVPath != ""
}

func (state *State) playWeChatVoice() {
	voice, ok := state.selectedWeChatVoice()
	if !ok || voice.WAVPath == "" {
		state.wechat.audioStatus = state.wechatText2("This voice clip has no local WAV file.", "这条语音没有本地 WAV 文件。")
		return
	}
	state.playWeChatVoiceClip(voice.ID, state.wechatVoicePath(voice.WAVPath), voice.DurationMS)
}

func (state *State) playWeChatVoiceClip(id int64, path string, duration int) {
	state.stopWeChatVoice()
	format, pcm, err := readWAV(path)
	if err != nil {
		state.wechat.audioStatus = err.Error()
		return
	}
	output, err := audio.Open(format)
	if err != nil {
		state.wechat.audioStatus = err.Error()
		return
	}
	state.wechat.audioOutput = output
	state.wechat.audioVoice = id
	if duration <= 0 && format.SampleRate > 0 && format.Channels > 0 {
		duration = len(pcm) / (2 * format.Channels) * 1000 / format.SampleRate
	}
	if state.wechat.audioDone == nil {
		state.wechat.audioDone = make(chan weChatAudioDone, 1)
	}
	state.wechat.audioToken++
	token := state.wechat.audioToken
	state.wechat.audioStarted = time.Now()
	state.wechat.audioDuration = duration
	state.wechat.audioStatus = state.wechatText2("Playing…", "正在播放…")
	done := state.wechat.audioDone
	go func() {
		_, writeErr := output.Write(pcm)
		closeErr := output.Close()
		message := ""
		switch {
		case writeErr != nil:
			message = writeErr.Error()
		case closeErr != nil:
			message = closeErr.Error()
		}
		select {
		case done <- weChatAudioDone{token: token, message: message}:
		default:
		}
	}()
}

func (state *State) stopWeChatVoice() {
	state.wechat.audioMu.Lock()
	output := state.wechat.audioOutput
	state.wechat.audioOutput = nil
	state.wechat.audioVoice = 0
	state.wechat.audioStarted = time.Time{}
	state.wechat.audioDuration = 0
	state.wechat.audioToken++
	state.wechat.audioMu.Unlock()
	if output != nil {
		_ = output.Close()
	}
}

func readWAV(path string) (audio.Format, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return audio.Format{}, nil, err
	}
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return audio.Format{}, nil, errors.New("not a WAV file")
	}
	var format audio.Format
	var pcm []byte
	for offset := 12; offset+8 <= len(data); {
		id := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		body := offset + 8
		end := body + size
		if end > len(data) {
			end = len(data)
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				channels := int(binary.LittleEndian.Uint16(data[body+2 : body+4]))
				rate := int(binary.LittleEndian.Uint32(data[body+4 : body+8]))
				bits := int(binary.LittleEndian.Uint16(data[body+14 : body+16]))
				if bits != 16 {
					return audio.Format{}, nil, fmt.Errorf("unsupported WAV sample size: %d bits", bits)
				}
				format = audio.Format{SampleRate: rate, Channels: channels}
			}
		case "data":
			pcm = data[body:end]
		}
		offset = end
		if size%2 == 1 {
			offset++
		}
	}
	if format.SampleRate == 0 || format.Channels == 0 || len(pcm) == 0 {
		return audio.Format{}, nil, errors.New("WAV has no PCM data")
	}
	return format, pcm, nil
}

// sortedArticleYears is retained for the article filter's future date facet.
func (state *State) sortedWeChatArticleSources() []string {
	sources := map[string]bool{"all": true}
	for _, article := range state.wechat.articles {
		for _, source := range strings.Split(article.Source, "、") {
			if source = strings.TrimSpace(source); source != "" {
				sources[source] = true
			}
		}
	}
	out := make([]string, 0, len(sources))
	for source := range sources {
		out = append(out, source)
	}
	sort.Strings(out)
	return out
}

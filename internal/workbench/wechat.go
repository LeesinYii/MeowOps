package workbench

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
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

	importing     bool
	importStarted time.Time
	imports       chan wechatImportResult
	progressCh    chan wechat.ImportProgress
	progress      wechat.ImportProgress
	status        string

	overview        wechat.Overview
	sessions        []wechat.Session
	messages        map[string][]wechat.Message
	articles        []wechat.Article
	voices          []wechat.Voice
	voiceByKey      map[string]wechat.Voice
	voicesBySession map[string][]wechat.Voice

	sessionQuery      ui.Field
	sessionQueryShown string
	messageQuery      ui.Field
	messageQueryShown string
	articleQuery      ui.Field
	articleQueryShown string
	articleSource     string
	voiceQuery        ui.Field
	voiceQueryShown   string
	searchQuery       ui.Field
	searchShown       string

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
	voices, err := wechatState.archive.Voices(ctx, "")
	if err != nil {
		wechatState.loadErr = err.Error()
		return
	}
	wechatState.overview = overview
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
	state.rebuildWeChatRows()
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
	for index, message := range wechatState.messages[wechatState.selectedSession] {
		if query != "" && !wechatMessageMatches(message, query) {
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
	for index, article := range wechatState.articles {
		if query != "" && !strings.Contains(strings.ToLower(article.Title), query) && !strings.Contains(strings.ToLower(article.Account), query) {
			continue
		}
		if wechatState.articleSource != "" && wechatState.articleSource != "all" && !strings.Contains(article.Source, wechatState.articleSource) {
			continue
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
		id == hitWeChatRefresh || id == hitWeChatOpenArticle || id == hitWeChatPlayVoice ||
		id == hitWeChatStopVoice || id.Scope() == hitWeChatSearchMessages ||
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
	case hitWeChatOpenArticle:
		article, ok := state.selectedWeChatArticle()
		if !ok || article.URL == "" {
			return
		}
		if err := state.options.OpenURL(article.URL); err != nil {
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
	title := state.wechatText2("Choose the WeChat export folder", "选择微信导出目录")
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

func (state *State) startWeChatImport(dir string) {
	wechatState := &state.wechat
	if wechatState.importing {
		return
	}
	wechatState.importing = true
	wechatState.importDir = dir
	wechatState.importStarted = time.Now()
	wechatState.status = state.wechatText2("Importing the export; unchanged sources are skipped.", "正在增量导入导出数据，未变化的来源会跳过。")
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
		stats, err := archive.ImportDirWithProgress(context.Background(), dir, func(value wechat.ImportProgress) {
			select {
			case progressCh <- value:
			default:
			}
		})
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

	if wechatState.progressCh == nil {
		return
	}
	for {
		select {
		case value := <-wechatState.progressCh:
			wechatState.progress = value
		default:
			goto progressDrained
		}
	}
progressDrained:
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
		wechatState.status = fmt.Sprintf(state.wechatText2("Imported %d articles, %d chats, %d messages and %d voice clips.",
			"已导入 %d 篇文章、%d 个会话、%d 条消息、%d 条语音。"),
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

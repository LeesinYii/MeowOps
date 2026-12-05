package workbench

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"motty/internal/i18n"
	"motty/internal/wiki"
	"motty/internal/wikiloop"
)

// wikiPageState is the knowledge base page's own state: what the bundle holds,
// which page is open, and what the last action said.
type wikiPageState struct {
	bundle  *wiki.Bundle
	loaded  bool
	loadErr string
	root    string

	stats wiki.Stats
	rows  []wiki.Page
	// recent is the landing page's short list: the pages maintenance touched
	// last. It is rebuilt with the rows so the two lists cannot disagree.
	recent []wiki.Page
	// drafts is what the loop wrote and the standard held back. It is read
	// with the rows so the button that counts them costs no extra scan on a
	// repaint, and it is never part of stats or the search.
	drafts []wiki.Page
	detail wiki.Page
	open   string
	// sources are the pages this detail cites, resolved when it was opened. The
	// frontmatter keeps the citation; this slice is what the reader can click.
	sources       []wiki.Page
	sourceMissing []string
	status        string
	// statusTone is what kind of news the status line carries. The colour of
	// the line under the actions follows it, so a failure is never painted in
	// the colour of a note.
	statusTone wikiTone
	issues     []wiki.LinkIssue

	// view is which shape the page is in: the landing page, or the results of a
	// search. The window opens on the landing page because the first thing a
	// reader with a library does is look something up, not browse a list.
	view     wikiView
	query    text.Editor
	hits     []wiki.Hit
	searched bool
	// queryField is bound to query once, so typing survives every repaint.
	queryField ui.Field
	queryBound bool
	// wantFocus asks for the cursor in the search box on the next paint. It is
	// one-shot: asking again every frame would take the focus back from
	// whatever the reader clicked a moment later.
	wantFocus bool

	// voice is the microphone's state.
	voice voiceState
	// round is the growth loop's state: the round in progress, or the last one
	// that ran.
	round wikiRoundState
	// asrCommand, asrArgs, asrBaseURL and asrModel configure the recogniser. A
	// command is what a machine with whisper.cpp installed uses; the address is
	// a service that answers the OpenAI transcription call; the model is what
	// that service needs. The key is not here: it lives in the vault, so it
	// travels with the providers' keys and never lands in the state file.
	asrCommand string
	asrArgs    []string
	asrBaseURL string
	asrModel   string

	// pull carries the result of a background delivery pass. The pass runs off
	// the window thread, so it reports over a channel and the paint that reads
	// it is the one that takes the result in.
	pull chan wikiPullResult
	// busy is set while a pass is running, so a second press does not start
	// another one over the same inbox.
	busy bool
	// blocks is the open page's body, already cut into paragraphs and headings.
	// Re-parsing it on every paint would repeat work a page change already did.
	blocks []wikiBlock
	// bodyLinks are the internal links written in the body, in the order their
	// tokens appear. A block token points into this list by index; a link
	// whose target is not a page in the bundle is kept but has no path, so a
	// missing cross-reference is visible instead of silently inert.
	bodyLinks []wikiBodyLink
	// detailEmpty says the open page has no readable text at all. It is decided
	// when the page is opened, because the paint runs every frame and cleaning
	// an eight-megabyte body per frame to ask the same question is work that
	// does not change between frames.
	detailEmpty bool

	// whisper is the one-time look for a whisper.cpp installed on this machine,
	// kept because the microphone asks on every press and the search stats a
	// dozen directories and up to sixteen model files.
	whisper whisperProbe
}

// wikiBlock is one paragraph of a page's body.
type wikiBlock struct {
	Heading bool
	Level   int
	Text    string
	// Runs are the same paragraph split at its links. Text remains the plain
	// fallback for tests and for blocks without links; a block with links is
	// laid out from Runs so its labels can be pressed.
	Runs []wikiBlockRun
}

// wikiBlockRun is one run of a paragraph: text, and when Ref is not empty the
// page it links to. Link is the index into wikiPageState.bodyLinks once the
// open page has been resolved; -1 means plain text.
type wikiBlockRun struct {
	Text string
	Ref  string
	Link int
}

// wikiBodyLink is one link written in the body, resolved against the bundle.
type wikiBodyLink struct {
	Ref      string
	Path     string
	Missing  bool
	External bool
}

// wikiPullResult is what a delivery pass did. taken is filled in by the pass
// itself, after it has taken the inbox in: the window thread only reports the
// numbers, it does not do the scanning or writing.
type wikiPullResult struct {
	delivered int
	skipped   int
	fetched   int
	failed    int
	taken     int
	err       error
}

// wikiRowHeight is the height of one page row.
const wikiRowHeight = float32(34)

// wikiRootPath is where the bundle lives: beside the state file, so a portable
// copy keeps it inside its own folder and an installed one keeps it under the
// user's configuration directory.
func (state *State) wikiRootPath() string {
	dir := filepath.Dir(state.options.StatePath)
	if strings.TrimSpace(state.options.StatePath) == "" || dir == "." {
		if config, err := os.UserConfigDir(); err == nil {
			dir = filepath.Join(config, "motty")
		}
	}
	return filepath.Join(dir, "wiki")
}

// wikiText picks the page's wording. The knowledge base is in every build, so it
// cannot borrow the WeChat page's text helper, which only exists with the
// assistant.
func (state *State) wikiText(en, zh string) string {
	switch state.language {
	case i18n.Chinese, i18n.TraditionalChinese:
		return zh
	}
	return en
}

// ensureWikiLoaded opens the bundle once and counts it.
func (state *State) ensureWikiLoaded() {
	if state.wiki.loaded && state.wiki.loadErr == "" {
		return
	}
	// A failed open is a state, not a verdict: the next paint may find the
	// directory writable, and the landing page's Refresh asks for that now.
	state.reloadWiki()
}

// reloadWiki reopens the bundle and refreshes everything the page shows.
func (state *State) reloadWiki() {
	view := &state.wiki
	view.loaded = true
	view.root = state.wikiRootPath()
	bundle, err := wiki.Open(view.root)
	if err != nil {
		state.resetWikiView()
		view.loadErr = err.Error()
		return
	}
	view.bundle = bundle
	view.loadErr = ""
	// One read of the library serves the status line, the landing page's short
	// list and the query below. Counting, listing and searching each walked the
	// directory on their own, which opened every page three times before
	// anything had drawn.
	pages, err := bundle.Snapshot()
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	view.stats = wiki.StatsFrom(pages, bundle.InboxCount())
	// A link check is a separate pass, so a reload only recounts pages. Keep
	// the last broken count beside the issues still drawn on the page instead
	// of showing zero with a list of problems underneath it.
	broken := 0
	for _, issue := range view.issues {
		if issue.Problem == "broken" || issue.Problem == "missing-source" {
			broken++
		}
	}
	view.stats.Broken = broken
	// The newest round record lives beside the bundle, so the page can say what
	// the last round did without keeping a copy in the state file.
	if last, ok := wikiloop.LastRound(bundle); ok {
		view.round.last, view.round.hasLast = last, true
	}
	// The candidates are read here so the landing page can say how many are
	// waiting without touching the disk on every frame. A failure keeps the
	// previous list: the drafts are a secondary list, and losing it must not
	// take the whole reload down with it.
	if drafts, err := bundle.Drafts(); err == nil {
		view.drafts = drafts
	}
	state.refreshWikiLists(pages)
}

// resetWikiView clears everything that belongs to an open bundle. A library
// that failed to open must not keep rendering a page from the last good open.
func (state *State) resetWikiView() {
	view := &state.wiki
	view.bundle = nil
	view.rows = nil
	view.recent = nil
	view.drafts = nil
	view.hits = nil
	view.searched = false
	view.open = ""
	view.detail = wiki.Page{}
	view.blocks = nil
	view.bodyLinks = nil
	view.detailEmpty = false
	view.issues = nil
	state.setWikiStatus("", wikiToneQuiet)
	view.view = wikiViewHome
}

// refreshWikiLists rebuilds what the page reads off the pages a reload already
// read: the landing page's short list, and, when a query is on screen, the
// results of that same query. Re-running the query is what makes a refresh mean
// something after a page was edited in another editor; passing the pages in is
// what keeps that refresh from walking the library a second time.
func (state *State) refreshWikiLists(pages []wiki.Page) {
	view := &state.wiki
	if view.bundle == nil {
		view.rows = nil
		view.recent = nil
		return
	}
	view.recent = recentPages(pages, wikiRecentLimit)
	if view.view == wikiViewDrafts {
		// A refresh inside the draft list refreshes the list, not a search:
		// the drafts view has no query to re-run.
		state.applyWikiDrafts(view.drafts)
		return
	}
	if view.searched && strings.TrimSpace(view.query.String()) != "" {
		state.wikiRunSearchIn(pages, true)
		return
	}
	if view.open != "" {
		if page, err := view.bundle.Read(view.open); err == nil {
			state.showWikiDetail(page)
		}
	}
}

// showWikiDetail makes a page the open one and cuts its preview. Both halves of
// that are decided here, once per opened page: the paint is called on every
// frame, and cleaning the body there only to learn whether it is empty repeats
// work the open has already done.
func (state *State) showWikiDetail(page wiki.Page) {
	view := &state.wiki
	view.open = page.Path
	view.detail = page
	view.blocks = wikiBodyBlocks(page.Body)
	view.bodyLinks = nil
	if view.bundle != nil {
		for bi := range view.blocks {
			for ri := range view.blocks[bi].Runs {
				ref := strings.TrimSpace(view.blocks[bi].Runs[ri].Ref)
				if ref == "" {
					continue
				}
				link := wikiBodyLink{Ref: ref}
				if strings.Contains(ref, "://") {
					link.External = true
				} else if target, err := view.bundle.PageByRef(ref); err == nil {
					link.Path = target.Path
				} else {
					link.Missing = true
				}
				view.bodyLinks = append(view.bodyLinks, link)
				view.blocks[bi].Runs[ri].Link = len(view.bodyLinks) - 1
			}
		}
	}
	view.sources = nil
	view.sourceMissing = nil
	if view.bundle != nil {
		seen := map[string]bool{}
		for _, ref := range page.Sources {
			source, err := view.bundle.PageByRef(ref)
			if err != nil {
				view.sourceMissing = append(view.sourceMissing, ref)
				continue
			}
			if source.Path != "" && !seen[source.Path] {
				seen[source.Path] = true
				view.sources = append(view.sources, source)
			}
		}
	}
	// Both tests are kept as they were: the blocks are what the page draws, and
	// the cleaned body answers the one case the blocks cannot — a body that is
	// nothing but marks.
	view.detailEmpty = len(view.blocks) == 0 && strings.TrimSpace(wikiReadableBody(page.Body)) == ""
}

// openWikiSource follows a citation. The source opens in the same reading pane,
// with its own provenance and source list; Esc or Back returns to the question.
func (state *State) openWikiSource(index int) {
	view := &state.wiki
	if index < 0 || index >= len(view.sources) {
		return
	}
	state.showWikiDetail(view.sources[index])
}

// openWikiBodyLink follows a link written inside a page's prose. A missing
// target was left in the list so the reader can see what broke, but it is not
// pressable; only a link with a page path or a web address gets here.
func (state *State) openWikiBodyLink(index int) {
	view := &state.wiki
	if index < 0 || index >= len(view.bodyLinks) {
		return
	}
	link := view.bodyLinks[index]
	if link.External {
		target, err := wikiExternalURL(link.Ref)
		if err != nil {
			state.setWikiStatus(err.Error(), wikiToneDanger)
			return
		}
		if state.options.OpenURL == nil {
			state.setWikiStatus(state.wikiText("No browser opener is configured.", "没有配置浏览器打开方式。"), wikiToneDanger)
			return
		}
		if err := state.options.OpenURL(target); err != nil {
			state.setWikiStatus(err.Error(), wikiToneDanger)
		}
		return
	}
	if link.Path == "" || view.bundle == nil {
		return
	}
	page, err := view.bundle.Read(link.Path)
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	state.showWikiDetail(page)
}

// toggleWikiStar writes the reader's own "important" mark back to the page.
// The mark lives in frontmatter so it survives a restart and shows up in the
// index; it is not part of the review score.
func (state *State) toggleWikiStar() {
	view := &state.wiki
	if view.bundle == nil || view.detail.Path == "" {
		return
	}
	starred := !view.detail.Starred
	page, err := view.bundle.SetStarred(view.detail.Path, starred)
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	state.reloadWiki()
	state.showWikiDetail(page)
	if starred {
		state.setWikiStatus(state.wikiText("Marked as important.", "已标为重点。"), wikiToneInfo)
	} else {
		state.setWikiStatus(state.wikiText("Important mark removed.", "已取消重点。"), wikiToneInfo)
	}
}

// wikiExternalURL accepts only a web address from a page's prose. A wiki body
// is a file a person can edit, and handing an arbitrary scheme to the system
// shell could start a local program; the default browser is the one place an
// outside link belongs.
func wikiExternalURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("wiki: external link is not valid: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return "", errors.New("wiki: only http and https links can be opened")
	}
	if parsed.Host == "" {
		return "", errors.New("wiki: external link has no host")
	}
	return parsed.String(), nil
}

// recentPages returns the written pages that changed last, newest first.
// Material is left out: articles arriving is not the library changing.
func recentPages(pages []wiki.Page, limit int) []wiki.Page {
	written := make([]wiki.Page, 0, len(pages))
	for _, page := range pages {
		if page.Kind == wiki.KindSource {
			continue
		}
		written = append(written, page)
	}
	sort.SliceStable(written, func(i, j int) bool {
		left, right := written[i], written[j]
		if !left.Updated.Equal(right.Updated) {
			return left.Updated.After(right.Updated)
		}
		return left.Title < right.Title
	})
	if limit > 0 && len(written) > limit {
		written = written[:limit]
	}
	return written
}

// openWikiRecent opens a page from the landing page's short list. The page
// appears in the results shape with a list of one, which is where every other
// page is read; the list fills in when a query is asked.
func (state *State) openWikiRecent(index int) {
	view := &state.wiki
	if index < 0 || index >= len(view.recent) || view.bundle == nil {
		return
	}
	page := view.recent[index]
	full, err := view.bundle.Read(page.Path)
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	view.view = wikiViewResults
	view.hits = nil
	view.searched = false
	view.rows = []wiki.Page{page}
	state.showWikiDetail(full)
}

// isWikiHit reports whether an identity belongs to the knowledge base page.
func (state *State) isWikiHit(id gfx.ID) bool {
	switch id {
	case hitWikiIngest, hitWikiReindex, hitWikiCheck, hitWikiRefresh, hitWikiPull,
		hitWikiQuery, hitWikiHome, hitWikiVoiceSetup, hitWikiRound, hitWikiDrafts, hitWikiDraftFile, hitWikiStar:
		return true
	}
	scope := id.Scope()
	return scope == hitWikiPage || scope == hitWikiRecent || scope == hitWikiDraft || scope == hitWikiSource || scope == hitWikiBodyLink
}

// clickWiki opens the page or runs one of its controls.
func (state *State) clickWiki(id gfx.ID) {
	state.clearBroadcast()
	if id == hitWiki {
		state.setActiveSection(sectionWiki)
		state.ensureWikiLoaded()
		return
	}
	switch {
	case id == hitWikiIngest:
		state.ingestWikiInbox()
	case id == hitWikiReindex:
		state.reindexWiki()
	case id == hitWikiCheck:
		state.checkWikiLinks()
	case id == hitWikiRefresh:
		state.reloadWiki()
	case id == hitWikiPull:
		state.pullWikiSources()
	case id == hitWikiHome:
		state.wikiBackToHome()
	case id == hitWikiVoiceSetup:
		state.openWikiVoiceSetup()
	case id == hitWikiRound:
		state.startWikiRound()
	case id == hitWikiDrafts:
		state.openWikiDrafts()
	case id == hitWikiStar:
		state.toggleWikiStar()
	case id == hitWikiDraftFile:
		state.revealWikiDraft()
	case id.Scope() == hitWikiRecent:
		state.openWikiRecent(item(id))
	case id.Scope() == hitWikiDraft:
		state.openWikiDraft(item(id))
	case id.Scope() == hitWikiSource:
		state.openWikiSource(item(id))
	case id.Scope() == hitWikiBodyLink:
		state.openWikiBodyLink(item(id))
	case id.Scope() == hitWikiPage:
		state.openWikiPage(item(id))
	}
	state.wakeWiki()
}

// pumpWiki takes in the result of a background delivery pass. It runs on the
// window thread, from the paint that follows the pass, so the state it changes
// is the state this thread owns.
func (state *State) pumpWiki() {
	view := &state.wiki
	if view.pull == nil {
		return
	}
	select {
	case result := <-view.pull:
		view.pull = nil
		view.busy = false
		if result.err != nil {
			state.setWikiStatus(result.err.Error(), wikiToneDanger)
			return
		}
		// The pass took the inbox in and rebuilt before it reported, so this
		// thread only says what happened and reloads once. A hundred deliveries
		// written one by one on the window thread would freeze the UI.
		state.setWikiStatus(state.wikiText(
			"Took in "+strconv.Itoa(result.taken)+", with "+strconv.Itoa(result.fetched)+" full texts; "+
				strconv.Itoa(result.skipped)+" already here, "+strconv.Itoa(result.failed)+" failed.",
			"收进来 "+strconv.Itoa(result.taken)+" 篇，其中抓到正文 "+strconv.Itoa(result.fetched)+
				" 篇；已存在 "+strconv.Itoa(result.skipped)+" 篇，失败 "+strconv.Itoa(result.failed)+" 篇。"),
			wikiIngestTone(result.taken, result.failed))
		state.reloadWiki()
	default:
	}
}

// wakeWiki asks for the repaint that shows what an action changed.
func (state *State) wakeWiki() {
	if state.options.Invalidate != nil {
		state.options.Invalidate()
	}
}

// setWikiStatus records what an action said and what kind of news it was. The
// two are stored together because the sentence outlives the call that produced
// it: it is read on a later paint, where the only thing left to colour it by is
// what was written down here.
func (state *State) setWikiStatus(message string, tone wikiTone) {
	state.wiki.status = message
	state.wiki.statusTone = tone
}

// ingestWikiInbox takes every delivery in the inbox into the bundle.
func (state *State) ingestWikiInbox() {
	view := &state.wiki
	if view.bundle == nil {
		return
	}
	report, err := view.bundle.Ingest(wiki.IngestOptions{})
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	summary, tone := wikiIngestSummary(state, report)
	state.setWikiStatus(summary, tone)
	if _, err := view.bundle.RebuildIndex(); err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	state.reloadWiki()
}

// wikiIngestSummary turns a pass into one line, in the window's language. The
// line is read by a reader who may not read Chinese, and a status is the one
// place where a sentence in the wrong language is the only thing on screen.
func wikiIngestSummary(state *State, report wiki.IngestReport) (string, wikiTone) {
	if report.Empty() {
		return state.wikiText("The inbox is empty.", "投递箱是空的，没有新素材。"), wikiToneQuiet
	}
	parts := make([]string, 0, 3)
	if len(report.Taken) > 0 {
		parts = append(parts, state.wikiText(
			countWords(len(report.Taken), "piece taken in", "pieces taken in"),
			strconv.Itoa(len(report.Taken))+" 篇收进来了"))
	}
	if len(report.Skipped) > 0 {
		parts = append(parts, state.wikiText(
			strconv.Itoa(len(report.Skipped))+" already here",
			strconv.Itoa(len(report.Skipped))+" 篇已存在"))
	}
	if len(report.Failed) > 0 {
		parts = append(parts, state.wikiText(
			strconv.Itoa(len(report.Failed))+" failed",
			strconv.Itoa(len(report.Failed))+" 篇失败"))
	}
	line := strings.Join(parts, state.wikiText(", ", "，")) + state.wikiText(".", "。")
	return line, wikiIngestTone(len(report.Taken), len(report.Failed))
}

// wikiIngestTone is what a taking-in pass is worth saying: a result when it
// brought something in cleanly, a thing to look at when part of it failed, and
// nothing at all when the inbox was already empty.
func wikiIngestTone(taken, failed int) wikiTone {
	switch {
	case failed > 0:
		return wikiToneWarning
	case taken > 0:
		return wikiToneSuccess
	}
	return wikiToneQuiet
}

// reindexWiki regenerates index.md from the pages on disk.
func (state *State) reindexWiki() {
	view := &state.wiki
	if view.bundle == nil {
		return
	}
	if _, err := view.bundle.RebuildIndex(); err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	// Rebuilding the index used to leave the reader with a status line and no
	// way to read what was rebuilt. Open the derived page in the reading pane;
	// Esc or Home still returns to the question.
	if page, err := view.bundle.Read(wiki.FileIndex); err == nil {
		view.view = wikiViewResults
		view.hits = nil
		view.searched = false
		view.rows = []wiki.Page{page}
		state.showWikiDetail(page)
	}
	state.setWikiStatus(state.wikiText("Index rebuilt.", "索引已重建。"), wikiToneSuccess)
}

// checkWikiLinks walks every link and keeps the ones that point nowhere.
func (state *State) checkWikiLinks() {
	view := &state.wiki
	if view.bundle == nil {
		return
	}
	report, err := view.bundle.CheckLinks()
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	view.issues = report.Issues
	view.stats.Broken = report.Broken()
	// A broken link is a thing to fix, not a failure: the pages were read and
	// the report is what was asked for. Anything to fix makes it a warning.
	tone := wikiToneSuccess
	if report.Broken() > 0 || len(report.Orphans) > 0 {
		tone = wikiToneWarning
	}
	state.setWikiStatus(state.wikiText(
		"Broken links: "+strconv.Itoa(report.Broken())+", orphans: "+strconv.Itoa(len(report.Orphans))+".",
		"断链 "+strconv.Itoa(report.Broken())+" 处，孤页 "+strconv.Itoa(len(report.Orphans))+" 个。"), tone)
}

// openWikiPage opens the page a list row names.
func (state *State) openWikiPage(index int) {
	view := &state.wiki
	if index < 0 || index >= len(view.rows) || view.bundle == nil {
		return
	}
	page := view.rows[index]
	full, err := view.bundle.Read(page.Path)
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	state.showWikiDetail(full)
}

// wikiHeadings turns a Markdown heading line into its level and text.
var wikiHeading = regexp.MustCompile(`^(#{1,6})[ \t]+(.*)$`)

// wikiBodyBlocks cuts a body into the paragraphs the preview shows. A heading is
// kept apart from the paragraph it starts so the preview can give it weight: a
// page whose headings read like its prose has no visible structure at all.
func wikiBodyBlocks(body string) []wikiBlock {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	raw := strings.Split(body, "\n\n")
	blocks := make([]wikiBlock, 0, len(raw))
	for _, chunk := range raw {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		if match := wikiHeading.FindStringSubmatch(chunk); match != nil && !strings.Contains(match[2], "\n") {
			blocks = append(blocks, wikiBlock{
				Heading: true,
				Level:   len(match[1]),
				Text:    wikiReadableBody(match[2]),
			})
			continue
		}
		if text := wikiReadableBody(chunk); text != "" {
			blocks = append(blocks, wikiBlock{Text: text, Runs: wikiParagraphRuns(chunk)})
		}
	}
	return blocks
}

// wikiButtonVariant is how an action is dressed. An action is a quiet outline
// button, except the one that stops what is running: that is an outline in the
// danger colour, so the press that ends a round does not look like the press
// that started it.
type wikiButtonVariant uint8

const (
	wikiButtonAction wikiButtonVariant = iota
	wikiButtonStop
)

// wikiActionButton declares one of the page's actions. A button that would do
// nothing is shown disabled rather than removed, so the row keeps its width when
// the inbox empties. Both shapes of the page declare their actions here, so the
// same action cannot look like a different kind of control depending on which
// shape it happens to be shown in.
func (state *State) wikiActionButton(c ui.C, id gfx.ID, label string, enabled bool, variant wikiButtonVariant) {
	button := ui.Button(c, label).Small().Shrink(0)
	if variant == wikiButtonStop {
		button = button.DestructiveOutline()
	} else {
		button = button.Outline()
	}
	button.Hit(id, label).Disabled(!enabled)
}

// declareWikiRowDivider draws the line under a row, or the bar beside the open
// one. It mirrors the WeChat page's divider, which lives behind the assistant's
// build tag and so cannot be called from a page every build has. The bar is the
// info blue rather than the accent: the accent is the primary action's ink, and
// a selection is a state, not something to press.
func (state *State) declareWikiRowDivider(c ui.C, selected bool, left, right float32) {
	pal := state.pal
	if selected {
		ui.Slot(c).Absolute().Left(0).Top(9).Bottom(9).Width(2).Radius(1).Background(pal.info)
		return
	}
	ui.Slot(c).Absolute().Left(left).Right(right).Bottom(0).Height(1).Background(pal.line)
}

// declareWikiDetail declares the open page: its provenance line, then its text.
func (state *State) declareWikiDetail(c ui.C) {
	view := &state.wiki
	pal := state.pal
	metrics := state.theme.Metrics
	if view.open == "" {
		// A search that found nothing is answered by the page itself, so this
		// only speaks when there are results and none of them is open yet.
		message := state.wikiText(
			"Pick a page on the left. These are plain Markdown files — any editor opens the same ones.",
			"从左边选一页。这里的页面就是普通 Markdown 文件，任何编辑器打开的都是同一份。")
		ui.Column(c).Fill().Children(func() {
			ui.Spacer(c).Grow(2).Basis(0)
			ui.Column(c).FillWidth().Items(ui.Center).Children(func() {
				ui.Wrap(c, message).MaxWidth(420).
					FontSize(metrics.FontSizeS).Color(pal.muted).LineHeight(20).
					TextCenter()
			})
			ui.Spacer(c).Grow(3).Basis(0)
		})
		return
	}
	page := view.detail
	scroll := ui.Scroll(c).Fill().Shrink(0).Gap(8)
	scroll.Children(func() {
		// The heading block is capped at the same measure as the text under it:
		// a title that runs to the right edge of a wide window while the
		// paragraph below stops at 720 reads as two documents, one of them cut
		// short.
		ui.Column(c).FillWidth().MaxWidth(wikiReadWidth).PadSides(22, 22, 16, 22).Gap(6).Children(func() {
			// The capsule ends the title's line: the page's name and how settled
			// it is are read together, and a badge at the end of a header is
			// where a reader already looks for a status. Long titles ellipsise
			// rather than push it away.
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				// A draft is labelled before its name, because the reader is
				// deciding whether this page should exist at all: what it is
				// comes before what it is called.
				if view.view == wikiViewDrafts {
					state.declareWikiPill(c, state.wikiText("draft", "草稿"), pal.warning)
				}
				ui.Text(c, page.Title).FontSize(metrics.FontSizeL).Weight(gfx.WeightMedium).
					Color(pal.text).Ellipsis().Grow(1)
				starIcon, starLabel := iconStar, state.wikiText("Mark important", "标为重点")
				if page.Starred {
					starIcon, starLabel = iconStarSolid, state.wikiText("Remove important mark", "取消重点")
				}
				state.declareIconButton(c, hitWikiStar, starIcon, starLabel, page.Starred, iconButtonQuiet).Size(24, 24)
				state.declareWikiConfidence(c, page.Confidence)
			})
			if facts := state.wikiFacts(page); facts != "" {
				ui.Text(c, facts).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis()
			}
		})
		// Whether the page has any readable text was decided when it was
		// opened. Asking again here meant four regex passes over the whole
		// body on every frame, for an answer that cannot change.
		if view.detailEmpty {
			message := state.wikiText("This page has no body.", "这一页没有正文。")
			ui.Column(c).FillWidth().PadSides(22, 22, 0, 22).Children(func() {
				ui.Wrap(c, message).FontSize(metrics.FontSizeS).Color(pal.muted).LineHeight(21)
			})
		} else {
			// Long lines lose the reader on a wide window: the body is capped
			// at a measure a paragraph can be followed in, and stays on the
			// left margin like a document rather than centring like a card.
			ui.Column(c).FillWidth().MaxWidth(wikiReadWidth).PadSides(22, 22, 0, 22).Gap(10).Children(func() {
				for index, block := range view.blocks {
					if block.Heading {
						size, above := wikiHeadingSize(metrics, block.Level)
						label := ui.Text(c, block.Text).FontSize(size).Weight(gfx.WeightMedium).
							Color(pal.text).LineHeight(size * 1.5)
						if index > 0 {
							label.MarginTop(above)
						}
						continue
					}
					if block.HasLink() {
						state.declareWikiLinkedParagraph(c, block, metrics.FontSizeS, 21)
						continue
					}
					ui.Wrap(c, block.Text).FontSize(metrics.FontSizeS).Color(pal.text).LineHeight(21)
				}
			})
		}
		if len(view.issues) > 0 {
			state.declareWikiIssues(c, page.Path)
		}
		if len(view.sources) > 0 || len(view.sourceMissing) > 0 {
			state.declareWikiSources(c)
		}
		if view.view == wikiViewDrafts {
			state.declareWikiDraftProblems(c)
		}
	})
}

// HasLink reports whether the block carries a link that needs inline layout.
func (block wikiBlock) HasLink() bool {
	for _, run := range block.Runs {
		if run.Ref != "" {
			return true
		}
	}
	return false
}

// declareWikiLinkedParagraph draws a paragraph whose links have targets. The
// plain case stays one wrapped text; this path cuts the paragraph into tokens
// and packs them in Flow lines, so each link label is its own pressable box
// without losing the surrounding prose. Tokens are words in Latin text and
// single characters in Han text, which is how Flow can wrap at all.
func (state *State) declareWikiLinkedParagraph(c ui.C, block wikiBlock, fontSize float32, lineHeight float32) {
	pal := state.pal
	for _, line := range wikiRunLines(block.Runs) {
		if len(line) == 0 {
			continue
		}
		ui.Flow(c).FillWidth().Gap(0).LineGap(0).Children(func() {
			for _, token := range wikiTokenize(line) {
				label := token.Text
				text := ui.Text(c, label).FontSize(fontSize).LineHeight(lineHeight)
				if token.Link < 0 || token.Link >= len(state.wiki.bodyLinks) {
					text.Color(pal.text)
					continue
				}
				link := state.wiki.bodyLinks[token.Link]
				switch {
				case link.External:
					label := strings.TrimSpace(label)
					if label == "" {
						label = link.Ref
					}
					text.Link().Color(pal.info).Hit(hitWikiBodyLink.At(token.Link), label).Tooltip(state.wikiText(
						"Open this web address in the default browser.",
						"在默认浏览器中打开这个网址。"))
				case link.Missing:
					label := strings.TrimSpace(label)
					if label == "" {
						label = link.Ref
					}
					text.Color(pal.warning).Hit(hitWikiBodyLink.At(token.Link), label).Tooltip(state.wikiText(
						"This link points at no page in the library.",
						"这个链接指向的页面不在知识库里。"))
				case link.Path != "":
					label := strings.TrimSpace(label)
					if label == "" {
						label = link.Ref
					}
					text.Link().Color(pal.accent).Hit(hitWikiBodyLink.At(token.Link), label)
				default:
					text.Color(pal.text)
				}
			}
		})
	}
}

// wikiRunLines cuts runs at their newlines. A page body's line breaks are
// visible structure (lists and quoted lines), so each line is its own Flow.
func wikiRunLines(runs []wikiBlockRun) [][]wikiBlockRun {
	lines := [][]wikiBlockRun{{}}
	for _, run := range runs {
		parts := strings.Split(run.Text, "\n")
		for i, part := range parts {
			if i > 0 {
				lines = append(lines, nil)
			}
			if part == "" {
				continue
			}
			partRun := run
			partRun.Text = part
			lines[len(lines)-1] = append(lines[len(lines)-1], partRun)
		}
	}
	return lines
}

// wikiTokenize cuts one line into Flow tokens. Whitespace stays attached to
// the token before it, and a closing mark stays with the character before it,
// so a line does not open with a comma or an orphaned space. Han characters
// are tokens of one because the Flow itself has no line-breaking rules for
// them; Latin words stay whole.
func wikiTokenize(runs []wikiBlockRun) []wikiBlockRun {
	var tokens []wikiBlockRun
	var word strings.Builder
	wordLink := -1
	flushWord := func() {
		if word.Len() == 0 {
			return
		}
		text := word.String()
		word.Reset()
		tokens = append(tokens, wikiBlockRun{Text: text, Link: wordLink})
		wordLink = -1
	}
	for _, run := range runs {
		wordLink = run.Link
		for _, r := range run.Text {
			switch {
			case unicode.IsSpace(r):
				if word.Len() > 0 {
					word.WriteRune(' ')
					flushWord()
				} else if len(tokens) > 0 {
					tokens[len(tokens)-1].Text += " "
				}
			case unicode.Is(unicode.Han, r):
				flushWord()
				tokens = append(tokens, wikiBlockRun{Text: string(r), Link: run.Link})
			case unicode.IsPunct(r) || unicode.IsSymbol(r):
				if word.Len() > 0 {
					word.WriteRune(r)
				} else if len(tokens) > 0 {
					tokens[len(tokens)-1].Text += string(r)
				} else {
					tokens = append(tokens, wikiBlockRun{Text: string(r), Link: run.Link})
				}
			default:
				word.WriteRune(r)
			}
		}
		flushWord()
	}
	return tokens
}

// declareWikiDraftProblems lists the structural gates the open draft fails.
// A score alone does not tell a reader whether the page is close to the bar or
// missing a section; the standard already knows, so the draft view says it here
// rather than making the reader infer it from a number.
func (state *State) declareWikiDraftProblems(c ui.C) {
	view := &state.wiki
	if view.bundle == nil || view.detail.Path == "" {
		return
	}
	problems := view.bundle.CheckDraft(view.detail)
	ui.Column(c).FillWidth().MaxWidth(wikiReadWidth).PadSides(22, 22, 8, 22).Gap(3).Children(func() {
		if len(problems) == 0 {
			ui.Text(c, state.wikiText("Structure passes; waiting for review.", "结构门槛已过，等评审结论。")).
				FontSize(state.theme.Metrics.FontSizeS).Color(state.pal.muted)
			return
		}
		ui.Text(c, fmt.Sprintf(state.wikiText("Held by %d structural gates", "%d 道结构门槛未过"), len(problems))).
			FontSize(state.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(state.pal.warning)
		for _, problem := range problems {
			ui.Wrap(c, problem.Rule+" · "+problem.Detail).
				FontSize(state.theme.Metrics.FontSizeS).Color(state.pal.muted).
				LineHeight(18).MaxWidth(wikiReadWidth)
		}
	})
}

// declareWikiSources is the reader's half of the citation contract. The body
// keeps the labels the writer put beside a claim; this list keeps the targets
// those labels point at, so the claim can be followed to the material without
// leaving the library. A source that no longer resolves is shown too: a missing
// citation is more useful than a silently shortened one.
func (state *State) declareWikiSources(c ui.C) {
	view := &state.wiki
	metrics := state.theme.Metrics
	pal := state.pal
	if len(view.sources) == 0 && len(view.sourceMissing) == 0 {
		return
	}
	ui.Column(c).FillWidth().MaxWidth(wikiReadWidth).PadSides(22, 22, 4, 22).Gap(4).Children(func() {
		ui.Text(c, fmt.Sprintf(state.wikiText("Sources · %d", "引用来源 · %d"), len(view.sources)+len(view.sourceMissing))).
			FontSize(metrics.FontSizeS).Weight(gfx.WeightMedium).Color(pal.muted)
		for index, source := range view.sources {
			title := source.Title
			if title == "" {
				title = source.Slug()
			}
			ui.Row(c).Height(28).FillWidth().Gap(8).Items(ui.Center).
				Hit(hitWikiSource.At(index), title).Children(func() {
				ui.Text(c, title).FontSize(metrics.FontSizeS).Color(pal.text).Grow(1).Ellipsis()
				ui.Text(c, wikiKindLabel(source.Kind)).FontSize(10).Color(pal.muted).Shrink(0)
				ui.Text(c, state.wikiText("Open", "打开")).FontSize(10).Color(pal.info).Shrink(0)
			})
			state.declareWikiRowDivider(c, false, 0, 0)
		}
		for _, ref := range view.sourceMissing {
			ui.Row(c).Height(28).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, state.wikiText("Missing source", "来源缺失")).FontSize(10).Color(pal.danger).Shrink(0)
				ui.Text(c, ref).FontSize(metrics.FontSizeS).Color(pal.muted).Grow(1).Ellipsis()
			})
		}
	})
}

// wikiHeadingSize is the size a heading of this level is drawn at and the air it
// takes above itself. Both follow the interface text size, so a reader who made
// the window's text larger gets larger headings instead of 13px islands inside
// a page of 16px prose. The levels step down by one size each and the space
// above them steps down with them, which is what makes a document skimmable
// without a table of contents.
func wikiHeadingSize(m gfx.Metrics, level int) (size, above float32) {
	switch level {
	case 1:
		return m.FontSizeM + 2, 12
	case 2:
		return m.FontSizeM, 10
	case 3:
		return m.FontSizeS + 1, 8
	}
	return m.FontSizeS, 8
}

// declareWikiConfidence draws the page's own estimate of how settled it is as a
// capsule beside its provenance. It used to be one more word in the
// dot-separated line, which made the thing a reader most needs to decide with —
// whether to trust the page — the least visible word in it.
func (state *State) declareWikiConfidence(c ui.C, confidence wiki.Confidence) {
	if confidence == "" {
		return
	}
	label, color := state.wikiConfidence(confidence)
	state.declareWikiPill(c, label, color)
}

// declareWikiPill draws a small label beside a title: the confidence estimate
// and the word "draft" are the same shape of fact, and one shape means a reader
// does not have to learn a second reading for the second one.
func (state *State) declareWikiPill(c ui.C, label string, color gfx.Color) {
	ui.Text(c, label).FontSize(11).Color(color).Shrink(0).
		Height(18).PadX(6).Radius(radius.control).
		Background(state.pal.surfaceSoft)
}

// wikiConfidence turns the frontmatter's word into the two things a capsule
// needs: what it says and what colour that is. A value nobody anticipated is
// still shown — in the quiet colour and in its own words, because dropping it
// would leave a page that says something about itself saying nothing.
func (state *State) wikiConfidence(confidence wiki.Confidence) (string, gfx.Color) {
	switch confidence {
	case wiki.ConfidenceVerified:
		return state.wikiText("verified", "已核实"), state.pal.success
	case wiki.ConfidenceLikely:
		return state.wikiText("likely", "可能"), state.pal.info
	case wiki.ConfidenceUnverified:
		return state.wikiText("unverified", "未核实"), state.pal.warning
	case wiki.ConfidenceDisputed:
		return state.wikiText("disputed", "有争议"), state.pal.danger
	}
	return string(confidence), state.pal.muted
}

// declareWikiIssues lists the broken links that belong to the open page, so a
// link report is actionable where it is read rather than only in a count.
func (state *State) declareWikiIssues(c ui.C, pagePath string) {
	metrics := state.theme.Metrics
	var lines []string
	for _, issue := range state.wiki.issues {
		if issue.Page != pagePath {
			continue
		}
		lines = append(lines, "第 "+strconv.Itoa(issue.Line)+" 行 → "+issue.Target+"（"+issue.Problem+"）")
	}
	if len(lines) == 0 {
		return
	}
	ui.Column(c).FillWidth().PadSides(22, 22, 14, 22).Gap(2).Children(func() {
		ui.Text(c, state.wikiText("Links to fix", "需要修的链接")).FontSize(metrics.FontSizeS).
			Weight(gfx.WeightMedium).Color(state.pal.warning)
		for _, line := range lines {
			// Wrapped rather than ellipsised: a link report cut off mid-path
			// says a link is broken and not which one.
			ui.Wrap(c, line).FontSize(metrics.FontSizeS).Color(state.pal.muted).
				LineHeight(18).MaxWidth(wikiReadWidth)
		}
	})
}

// wikiFacts is the short provenance line under a page's title. It names what a
// reader decides with — what kind of page this is, where it came from, when —
// and leaves the file's own path out: the path is how the bundle addresses the
// page, not something a reader needs to see. Confidence is not here either: it
// is a capsule of its own, because it is the one fact a reader weighs first.
func (state *State) wikiFacts(page wiki.Page) string {
	parts := []string{wikiKindLabel(page.Kind)}
	if page.Origin != "" {
		parts = append(parts, page.Origin)
	}
	if !page.Published.IsZero() {
		parts = append(parts, page.Published.Format("2006-01-02"))
	}
	if len(page.Tags) > 0 {
		parts = append(parts, strings.Join(page.Tags, ", "))
	}
	if len(page.Sources) > 0 {
		parts = append(parts, fmt.Sprintf(state.wikiText("%d sources", "%d 篇来源"), len(page.Sources)))
	}
	return strings.Join(parts, " · ")
}

// imageLine matches a Markdown image, which a text preview cannot show.
var (
	imageLine        = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	inlineLink       = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	headingMark      = regexp.MustCompile(`(?m)^#{1,6}[ \t]+`)
	blockquoteMark   = regexp.MustCompile(`(?m)^>[ \t]?`)
	emphasisMarkdown = strings.NewReplacer("**", "", "__", "", "`", "")
)

// wikiParagraphRuns splits a paragraph at its internal links. A paragraph
// without a link has no runs and is still drawn as one wrapped text, which
// keeps the common case's typography. A paragraph with a link keeps the label
// in place and remembers where it points, so pressing the label can open the
// page it cites.
func wikiParagraphRuns(chunk string) []wikiBlockRun {
	chunk = imageLine.ReplaceAllString(chunk, "")
	matches := inlineLink.FindAllStringSubmatchIndex(chunk, -1)
	if len(matches) == 0 {
		return nil
	}
	runs := make([]wikiBlockRun, 0, len(matches)*3)
	last := 0
	for _, match := range matches {
		if match[0] > last {
			runs = appendWikiRun(runs, wikiCleanInline(chunk[last:match[0]]), "")
		}
		label := strings.TrimSpace(wikiCleanInline(chunk[match[2]:match[3]]))
		target := strings.TrimSpace(chunk[match[4]:match[5]])
		if label == "" {
			label = target
		}
		if label != "" {
			runs = appendWikiRun(runs, label, target)
		}
		last = match[1]
	}
	if last < len(chunk) {
		runs = appendWikiRun(runs, wikiCleanInline(chunk[last:]), "")
	}
	return runs
}

// appendWikiRun adds one run unless it is empty. Ref is only set for the label
// of a link; the plain text around it stays plain.
func appendWikiRun(runs []wikiBlockRun, text, ref string) []wikiBlockRun {
	if text == "" {
		return runs
	}
	return append(runs, wikiBlockRun{Text: text, Ref: ref, Link: -1})
}

// wikiCleanInline removes the marks that are instructions to a renderer without
// touching the spaces between words. A paragraph is split at links before this
// runs, so a trailing space before a label must survive.
func wikiCleanInline(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = headingMark.ReplaceAllString(text, "")
	text = blockquoteMark.ReplaceAllString(text, "")
	text = emphasisMarkdown.Replace(text)
	text = strings.ReplaceAll(text, "\n- ", "\n· ")
	text = strings.ReplaceAll(text, "\n* ", "\n· ")
	if strings.HasPrefix(text, "- ") || strings.HasPrefix(text, "* ") {
		text = "· " + text[2:]
	}
	return text
}

// wikiReadableBody turns a page body into the plain text the preview shows. The
// preview is text, not rendered Markdown, so the marks that only exist to tell a
// renderer what to do are removed rather than left in the reader's way: a heading
// keeps its words and loses its hashes, a link keeps its label and loses its
// address, a list keeps its items and takes a dot.
func wikiReadableBody(body string) string {
	body = imageLine.ReplaceAllString(body, "")
	body = inlineLink.ReplaceAllString(body, "$1")
	body = wikiCleanInline(body)
	for strings.Contains(body, "\n\n\n") {
		body = strings.ReplaceAll(body, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(body)
}

// wikiKindLabel names a kind in the list.
func wikiKindLabel(kind wiki.Kind) string {
	switch kind {
	case wiki.KindConcept:
		return "概念"
	case wiki.KindSource:
		return "素材"
	case wiki.KindProject:
		return "项目"
	case wiki.KindClaim:
		return "断言"
	case wiki.KindPerson:
		return "人物"
	case wiki.Kind("Index"):
		return "索引"
	}
	return string(kind)
}

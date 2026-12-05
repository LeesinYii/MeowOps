package workbench

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"motty/internal/i18n"
	"motty/internal/speech"
	"motty/internal/wiki"
	"motty/internal/workbench/icons"
)

// newWikiState makes a state whose knowledge base holds the seeded bundle.
func newWikiState(t *testing.T) *State {
	t.Helper()
	// The search for a local whisper.cpp install reads the machine's PATH and
	// its tool directories, so a developer who has one installed would otherwise
	// see the "no recogniser" tests fail. Turning the search off here makes the
	// tests say the same thing everywhere; the tests that want a found
	// recogniser set one up themselves.
	t.Setenv("MOTTY_WHISPER", "")
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	bundle, err := wiki.Open(state.wikiRootPath())
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}
	seedWikiBundle(t, bundle)
	state.reloadWiki()
	return state
}

// The shipped window opens on the knowledge base, not on the hosts page. That
// is a product decision, so it is asserted against the state New actually
// builds, before any test moves to the page it drives.
func TestTheShippedWindowOpensOnTheKnowledgeBase(t *testing.T) {
	_, options := newWorld(t)
	state := buildTestState(t, options)
	if state.activeSection != sectionWiki {
		t.Fatalf("the window opens on section %d, want the knowledge base (%d)",
			state.activeSection, sectionWiki)
	}
	// And a state file that named a page reopens there: the default is what a
	// new window does, not what an old one is forced into.
	state.restoreWorkspace("hosts")
	if state.activeSection != sectionHosts || !state.restoredPage {
		t.Fatalf("a saved hosts page restored to section %d (restored=%v)",
			state.activeSection, state.restoredPage)
	}
}

// Enter in the search box is the whole gesture: the reader types a question and
// presses a key, and results appear beside the page they open.
func TestEnterInTheSearchBoxShowsResults(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.query = *text.NewEditor("知识管理")

	result := state.Key(gfx.KeyEvent{Key: gfx.KeyEnter, Target: hitWikiQuery})
	if !result.Handled {
		t.Fatal("Enter in the search box was not handled")
	}
	if state.wiki.view != wikiViewResults {
		t.Fatalf("view = %v, want results", state.wiki.view)
	}
	if len(state.wiki.hits) == 0 {
		t.Fatal("no results for a query the bundle holds")
	}
	if state.wiki.open == "" {
		t.Fatal("the best result was not opened")
	}
	if state.activeSection != sectionWiki {
		t.Fatalf("the search left the page: %v", state.activeSection)
	}
}

// Escape walks back one step at a time: first out of a recording, then out of
// the results. A reader in a search should never have to hunt for the way back.
func TestEscapeWalksBackFromResults(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.query = *text.NewEditor("知识管理")
	state.Key(gfx.KeyEvent{Key: gfx.KeyEnter, Target: hitWikiQuery})
	if state.wiki.view != wikiViewResults {
		t.Fatal("setup: no results")
	}

	result := state.Key(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !result.Handled {
		t.Fatal("Escape was not handled")
	}
	if state.wiki.view != wikiViewHome {
		t.Fatalf("view = %v, want home", state.wiki.view)
	}
	if state.wiki.query.String() != "" {
		t.Fatalf("query survived the way back: %q", state.wiki.query.String())
	}
}

// A blank query is not a search: it returns to the landing page instead of
// listing every page in the bundle.
func TestEnterOnABlankQueryStaysOnTheLandingPage(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.query = *text.NewEditor("   ")

	state.Key(gfx.KeyEvent{Key: gfx.KeyEnter, Target: hitWikiQuery})
	if state.wiki.view != wikiViewHome {
		t.Fatalf("view = %v", state.wiki.view)
	}
	if len(state.wiki.hits) != 0 {
		t.Fatalf("a blank query produced %d hits", len(state.wiki.hits))
	}
}

// A query that matches nothing keeps the reader on the results page with the
// query still in the box, so it can be corrected rather than retyped.
func TestSearchWithoutMatchesKeepsTheQuery(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.query = *text.NewEditor("量子退火")

	state.Key(gfx.KeyEvent{Key: gfx.KeyEnter, Target: hitWikiQuery})
	if state.wiki.view != wikiViewResults {
		t.Fatalf("view = %v", state.wiki.view)
	}
	if len(state.wiki.hits) != 0 {
		t.Fatalf("hits = %d", len(state.wiki.hits))
	}
	if state.wiki.query.String() != "量子退火" {
		t.Fatalf("query = %q", state.wiki.query.String())
	}
	if state.wiki.open != "" {
		t.Fatalf("a page stayed open with no results: %q", state.wiki.open)
	}
}

// The landing page's short list opens a page, which is the only way to read
// something without asking a question first.
func TestHomeCountsClaimsAndPeopleAsOrganisedPages(t *testing.T) {
	state := newWikiState(t)
	if _, err := state.wiki.bundle.Write(wiki.Page{
		Kind: wiki.KindClaim, Title: "一条断言", Confidence: wiki.ConfidenceLikely,
		Body: "这条断言可以被外部核验。\n",
	}); err != nil {
		t.Fatal(err)
	}
	state.reloadWiki()
	if subtitle := state.wikiHomeSubtitle(); !strings.Contains(subtitle, "3 条整理") {
		t.Fatalf("subtitle = %q, want the claim counted", subtitle)
	}
}

func TestCancellingTranscriptionClearsTheWait(t *testing.T) {
	state := newWikiState(t)
	voice := &state.wiki.voice
	voice.busy = true
	voice.heard = "上一次识别"
	state.cancelWikiVoice()
	if voice.busy || voice.heard != "" {
		t.Fatalf("cancel left busy=%v heard=%q", voice.busy, voice.heard)
	}
}

func TestASourceRowOpensTheCitedPage(t *testing.T) {
	state := newWikiState(t)
	state.openWikiRecent(0)
	if len(state.wiki.sources) == 0 {
		t.Fatal("the seeded concept resolved no sources")
	}
	want := state.wiki.sources[0].Path
	state.Click(hitWikiSource.At(0))
	if state.wiki.detail.Path != want {
		t.Fatalf("open = %q, want source %q", state.wiki.detail.Path, want)
	}
}

// A link written in the prose is a relation, not decoration. It used to keep
// its label but lose its address, so the reader could see a cross-reference and
// not follow it. The label now opens the cited page.
// Rebuilding the index writes index.md; it must also let the reader see it.
func TestReindexOpensTheIndexPage(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.Click(hitWikiReindex)
	if state.wiki.view != wikiViewResults || state.wiki.detail.Path != wiki.FileIndex {
		t.Fatalf("view=%v open=%q, want the rebuilt index", state.wiki.view, state.wiki.detail.Path)
	}
}

func TestStarringAWikiPagePersists(t *testing.T) {
	state := newWikiState(t)
	state.openWikiRecent(0)
	path := state.wiki.detail.Path
	body := state.wiki.detail.Body
	if path == "" {
		t.Fatal("no page opened")
	}
	before := state.wiki.detail.Starred
	state.Click(hitWikiStar)
	if state.wiki.detail.Starred == before {
		t.Fatalf("star did not toggle: %v", state.wiki.detail.Starred)
	}
	read, err := state.wiki.bundle.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if read.Starred != !before {
		t.Fatalf("starred on disk = %v, want %v", read.Starred, !before)
	}
	if read.Body != body {
		t.Fatalf("starring changed the body: %q -> %q", body, read.Body)
	}
	state.Click(hitWikiStar)
	if state.wiki.detail.Starred != before {
		t.Fatalf("second toggle left starred=%v", state.wiki.detail.Starred)
	}
}

func TestABodyLinkOpensTheCitedPage(t *testing.T) {
	state := newWikiState(t)
	target, err := state.wiki.bundle.Write(wiki.Page{
		Kind: wiki.KindConcept, Title: "正文链接目标", Confidence: wiki.ConfidenceLikely,
		Body: "这是被引用的页面。\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := state.wiki.bundle.Write(wiki.Page{
		Kind: wiki.KindConcept, Title: "正文链接来源", Confidence: wiki.ConfidenceLikely,
		Body: "见 [" + "正文链接目标" + "](" + target + ")。\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := state.wiki.bundle.Read(source)
	if err != nil {
		t.Fatal(err)
	}
	state.showWikiDetail(page)
	if len(state.wiki.bodyLinks) != 1 {
		t.Fatalf("body links = %+v", state.wiki.bodyLinks)
	}
	if state.wiki.bodyLinks[0].Path != target {
		t.Fatalf("resolved = %q, want %q", state.wiki.bodyLinks[0].Path, target)
	}
	state.Click(hitWikiBodyLink.At(0))
	if state.wiki.detail.Path != target {
		t.Fatalf("open = %q, want body link target %q", state.wiki.detail.Path, target)
	}
}

func TestAnExternalBodyLinkOpensInTheDefaultBrowser(t *testing.T) {
	state := newWikiState(t)
	opened := ""
	state.options.OpenURL = func(raw string) error {
		opened = raw
		return nil
	}
	source, err := state.wiki.bundle.Write(wiki.Page{
		Kind: wiki.KindConcept, Title: "外部链接来源", Confidence: wiki.ConfidenceLikely,
		Body: "见 [官网](https://example.com/docs)。\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := state.wiki.bundle.Read(source)
	if err != nil {
		t.Fatal(err)
	}
	state.showWikiDetail(page)
	if len(state.wiki.bodyLinks) != 1 || !state.wiki.bodyLinks[0].External {
		t.Fatalf("body links = %+v, want one external link", state.wiki.bodyLinks)
	}
	state.Click(hitWikiBodyLink.At(0))
	if opened != "https://example.com/docs" {
		t.Fatalf("opened = %q", opened)
	}

	bad, err := state.wiki.bundle.Write(wiki.Page{
		Kind: wiki.KindConcept, Title: "危险链接来源", Confidence: wiki.ConfidenceLikely,
		Body: "见 [本地程序](file:///C:/Windows/System32/calc.exe)。\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	badPage, err := state.wiki.bundle.Read(bad)
	if err != nil {
		t.Fatal(err)
	}
	state.showWikiDetail(badPage)
	opened = ""
	state.Click(hitWikiBodyLink.At(0))
	if opened != "" {
		t.Fatalf("a non-web scheme reached the shell: %q", opened)
	}
	if state.wiki.status == "" || state.wiki.statusTone != wikiToneDanger {
		t.Fatalf("bad link status = %q tone=%v", state.wiki.status, state.wiki.statusTone)
	}
}

func TestRecentListOpensAPage(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	if len(state.wiki.recent) == 0 {
		t.Fatal("the seeded bundle has no concept or project pages")
	}
	state.Click(hitWikiRecent.At(0))
	if state.wiki.open == "" {
		t.Fatal("no page opened from the recent list")
	}
	if state.wiki.view != wikiViewResults {
		t.Fatalf("view = %v, want results", state.wiki.view)
	}
}

// The back button is the mouse's way back, and it must do what Escape does.
func TestBackButtonReturnsToTheLandingPage(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.query = *text.NewEditor("知识管理")
	state.Key(gfx.KeyEvent{Key: gfx.KeyEnter, Target: hitWikiQuery})

	state.Click(hitWikiHome)
	if state.wiki.view != wikiViewHome {
		t.Fatalf("view = %v", state.wiki.view)
	}
}

// A fresh library must not lock the reader out: "Take in" stays pressable and
// says the inbox is empty when pressed. The landing page also carries the same
// refresh control as the results page, so a file edited elsewhere is picked up
// without having to search first.
func TestAnEmptyLibraryCanStillTakeInAndRefresh(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.setActiveSection(sectionWiki)
	state.reloadWiki()
	if state.wiki.bundle == nil || state.wiki.stats.Inbox != 0 {
		t.Fatalf("setup: bundle=%v inbox=%d", state.wiki.bundle, state.wiki.stats.Inbox)
	}

	canvas, _ := paintedTexts(state)
	takeIn, ok := canvasHit(canvas.Hits(), hitWikiIngest)
	if !ok || takeIn.Disabled {
		t.Fatalf("take-in is missing or disabled on an empty library: %+v", takeIn)
	}
	refresh, ok := canvasHit(canvas.Hits(), hitWikiRefresh)
	if !ok || refresh.Disabled {
		t.Fatalf("refresh is missing or disabled on the landing page: %+v", refresh)
	}

	state.Click(hitWikiIngest)
	if !strings.Contains(state.wiki.status, "投递箱是空的") {
		t.Fatalf("status = %q, want the empty-inbox hint", state.wiki.status)
	}

	// Refresh rereads the disk: put a page behind the page's back and press it.
	if _, err := state.wiki.bundle.Write(wiki.Page{
		Kind: wiki.KindSource, Title: "新素材", Origin: "note", Body: "正文\n",
	}); err != nil {
		t.Fatal(err)
	}
	before := state.wiki.stats.Sources
	state.Click(hitWikiRefresh)
	if state.wiki.stats.Sources != before+1 {
		t.Fatalf("refresh left %d sources, want %d", state.wiki.stats.Sources, before+1)
	}
}

// A transcription that lands after the reader has gone back must not fill the
// box or start a search. The epoch is what makes back actually go back.
func TestStaleTranscriptionIsDiscardedAfterGoingBack(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	voice := &state.wiki.voice
	voice.busy = true
	voice.epoch = 7
	stale := make(chan voiceResult, 1)
	voice.results = stale

	state.wikiBackToHome()
	// The recogniser's answer arrives after the reader left the page.
	stale <- voiceResult{epoch: 7, text: "过期的问题"}
	voice.results = stale
	state.pumpWikiVoice()

	if state.wiki.query.String() != "" {
		t.Fatalf("query = %q, want it empty after going back", state.wiki.query.String())
	}
	if state.wiki.view != wikiViewHome {
		t.Fatalf("view = %v, want home", state.wiki.view)
	}

	// A result from the current recording still applies: the guard is not a
	// blanket refusal of transcriptions.
	current := make(chan voiceResult, 1)
	voice.results = current
	current <- voiceResult{epoch: voice.epoch, text: "知识管理"}
	state.pumpWikiVoice()
	if state.wiki.query.String() != "知识管理" {
		t.Fatalf("current query = %q", state.wiki.query.String())
	}
	if state.wiki.view != wikiViewResults {
		t.Fatalf("view = %v, want results", state.wiki.view)
	}
}

// A bundle that cannot be opened is a state the reader can retry, not a reason
// to keep rendering pages from the last good open.
func TestFailedOpenClearsTheViewAndSearchExplainsTheRetry(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.query = *text.NewEditor("知识管理")
	state.wikiRunSearch(false)
	if state.wiki.view != wikiViewResults || state.wiki.open == "" {
		t.Fatal("setup: the search did not open a page")
	}

	root := state.wikiRootPath()
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	state.reloadWiki()
	if state.wiki.bundle != nil || state.wiki.loadErr == "" {
		t.Fatalf("a failed open left bundle=%v loadErr=%q", state.wiki.bundle, state.wiki.loadErr)
	}
	if state.wiki.view != wikiViewHome || len(state.wiki.hits) != 0 || state.wiki.open != "" {
		t.Fatalf("a failed open kept stale view state: %+v", state.wiki)
	}

	state.wiki.query = *text.NewEditor("知识管理")
	state.wikiRunSearch(false)
	if !strings.Contains(state.wiki.status, "刷新") {
		t.Fatalf("status = %q, want a visible retry hint", state.wiki.status)
	}
}

// Whether the open page has any text is decided once, when it opens, and the
// paint reads that answer. Cleaning the body in the paint meant four regex
// passes over the whole page on every frame, to answer a question the open had
// already answered: on a long article that is megabytes of work per frame.
func TestTheOpenPageDecidesOnceWhetherItHasABody(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	bundle := state.wiki.bundle
	// Roughly eight megabytes in one paragraph, which is the size a fetched
	// article can reach and the size that made the per-frame cleaning visible.
	big := strings.Repeat("正文里的一句话，用来把这一页撑得很大。", 140000)
	bigPath, err := bundle.Write(wiki.Page{Kind: wiki.KindConcept, Title: "一页很大的正文", Body: big})
	if err != nil {
		t.Fatalf("write the long page: %v", err)
	}
	// A body that is nothing but an image has no words to read at all.
	emptyPath, err := bundle.Write(wiki.Page{Kind: wiki.KindConcept, Title: "一页只有图片",
		Body: "![图](https://example.com/a.png)\n"})
	if err != nil {
		t.Fatalf("write the image page: %v", err)
	}

	state.wiki.view = wikiViewResults
	for _, test := range []struct {
		path  string
		empty bool
	}{
		{path: bigPath, empty: false},
		{path: emptyPath, empty: true},
	} {
		page, err := bundle.Read(test.path)
		if err != nil {
			t.Fatalf("read %s: %v", test.path, err)
		}
		state.showWikiDetail(page)
		if state.wiki.detailEmpty != test.empty {
			t.Errorf("%s: detailEmpty = %v, want %v", test.path, state.wiki.detailEmpty, test.empty)
		}
		if got := len(state.wiki.blocks) == 0; got != test.empty {
			t.Errorf("%s: %d blocks, want an empty preview to agree with detailEmpty", test.path, len(state.wiki.blocks))
		}
	}

	// The paint has to act on the stored answer, not on a body it cleans again:
	// the empty page says so instead of drawing nothing.
	page, err := bundle.Read(emptyPath)
	if err != nil {
		t.Fatalf("read %s: %v", emptyPath, err)
	}
	state.showWikiDetail(page)
	_, texts := paintedTexts(state)
	if !contains(texts, "这一页没有正文") {
		t.Fatalf("the empty page drew no explanation: %v", texts)
	}
}

// A recogniser failure the reader can fix has to bring the way to fix it, and
// none of them may show the library's own English sentence: "dial tcp: connect:
// connection refused" says nothing a reader can act on.
func TestAFailedTranscriptionOffersTheFixAndSpeaksPlainly(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	unreachable := errors.New(`Post "http://127.0.0.1:1/v1/audio/transcriptions": dial tcp: connect: connection refused`)
	for _, test := range []struct {
		name      string
		err       error
		needSetup bool
		tone      wikiTone
	}{
		{name: "nothing configured", err: speech.ErrNoTranscriber, needSetup: true, tone: wikiToneWarning},
		{name: "service unreachable", err: unreachable, needSetup: true, tone: wikiToneDanger},
		{name: "heard nothing", err: speech.ErrSilent, tone: wikiToneInfo},
	} {
		message, tone, fixable := state.wikiVoiceError(test.err)
		if fixable != test.needSetup {
			t.Errorf("%s: offers the setup form = %v, want %v", test.name, fixable, test.needSetup)
		}
		if tone != test.tone {
			t.Errorf("%s: tone = %v, want %v", test.name, tone, test.tone)
		}
		if message == "" {
			t.Errorf("%s: said nothing", test.name)
		}
		if strings.Contains(message, "dial tcp") || strings.Contains(message, test.err.Error()) {
			t.Errorf("%s: the raw error reached the reader: %q", test.name, message)
		}
	}

	// The pump is where a recogniser's failure actually lands, and it has to
	// carry both halves: the sentence and whether the button belongs with it.
	voice := &state.wiki.voice
	results := make(chan voiceResult, 1)
	voice.results, voice.busy, voice.err, voice.needSetup = results, true, "", false
	results <- voiceResult{epoch: voice.epoch, err: speech.ErrNoTranscriber}
	state.pumpWikiVoice()
	if voice.err == "" || !voice.needSetup {
		t.Fatalf("a missing recogniser left err=%q needSetup=%v", voice.err, voice.needSetup)
	}
	state.wiki.voice.needSetup = false
	state.wiki.voice.err = ""
	results = make(chan voiceResult, 1)
	voice.results, voice.busy = results, true
	results <- voiceResult{epoch: voice.epoch, err: unreachable}
	state.pumpWikiVoice()
	if voice.err == "" || !voice.needSetup {
		t.Fatalf("an unreachable service left err=%q needSetup=%v", voice.err, voice.needSetup)
	}
}

// A reload recounts pages but must not erase a notice the reader needs, nor
// the broken count beside the issues still drawn on the page.
func TestReloadKeepsTheNoticeAndTheBrokenCount(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.wiki.query = *text.NewEditor("知识管理")
	state.wikiRunSearch(false)
	state.checkWikiLinks()
	broken := state.wiki.stats.Broken
	// The notice is written after the link check, as it is after a real pull.
	state.wiki.status = "Took in 12"
	if broken == 0 {
		t.Fatal("setup: the seeded bundle has no broken link")
	}
	state.reloadWiki()
	if state.wiki.status != "Took in 12" {
		t.Fatalf("status = %q, the reload overwrote the notice", state.wiki.status)
	}
	if state.wiki.stats.Broken != broken {
		t.Fatalf("broken = %d, want %d after reload", state.wiki.stats.Broken, broken)
	}
}

func TestVoiceMessageSaysWhatTheMicrophoneIsDoing(t *testing.T) {
	state := newWikiState(t)
	voice := &state.wiki.voice

	if got := state.wikiVoiceMessage(); got != "" {
		t.Fatalf("idle message = %q", got)
	}
	voice.active = true
	if got := state.wikiVoiceMessage(); got == "" {
		t.Fatal("recording has no message")
	}
	voice.active = false
	voice.busy = true
	if got := state.wikiVoiceMessage(); got == "" {
		t.Fatal("transcribing has no message")
	}
	voice.busy = false
	voice.err = "没有麦克风"
	if got := state.wikiVoiceMessage(); got != "没有麦克风" {
		t.Fatalf("error message = %q", got)
	}
}

// Stopping a recorder that was never started must do nothing rather than panic:
// the button and Escape can both arrive at once.
func TestStoppingAnIdleRecorderDoesNothing(t *testing.T) {
	state := newWikiState(t)
	state.stopWikiVoice()
	if state.wiki.voice.active {
		t.Fatal("an idle recorder became active")
	}
}

// The microphone is drawn rather than typed, so a missing glyph cannot turn it
// into an asterisk in the box.
func TestVoiceIconHasPaths(t *testing.T) {
	if len(icons.Voice.Commands) == 0 {
		t.Fatal("the microphone icon has no paths")
	}
	if icons.Voice.ViewBox != 24 {
		t.Fatalf("view box = %v", icons.Voice.ViewBox)
	}
}

// The microphone in the search box is a press on the field's action slot. It
// must either start a recording or say why it cannot; it must never do nothing
// and leave the reader pressing a dead control.
func TestVoiceButtonStartsRecordingOrExplainsWhy(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	session, err := headless.Open(app.Config{
		Width: 1200, Height: 800, Tree: Tree(), Paint: state.Paint,
		OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key,
	}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	// The action slot of a field is its own name at index zero.
	// A field's action is the element's own name at index zero.
	target := tree.Sub(hitWikiQuery.Scope(), hitWikiQuery.Name()).At(0)
	var x, y, width, height float32
	found := false
	for _, hit := range session.Snapshot().Hits {
		if hit.ID == target {
			x, y, width, height, found = hit.Bounds.X, hit.Bounds.Y, hit.Bounds.Width, hit.Bounds.Height, true
			break
		}
	}
	if !found {
		t.Fatalf("the microphone is not on screen: %v", target)
	}
	if err := session.Click(x+width/2, y+height/2); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	voice := &state.wiki.voice
	if voice.active {
		// A microphone was opened. Release it without asking a recogniser
		// anything: this test is about the button, not about the network.
		if voice.recorder != nil {
			voice.recorder.Abandon()
		}
		voice.recorder = nil
		voice.active = false
		return
	}
	if state.modal == modalForm {
		// No recogniser: the button asks for one before it opens the
		// microphone. A sentence spoken into nothing is a sentence wasted, so
		// the form comes first.
		return
	}
	if voice.err == "" {
		t.Fatal("the microphone neither recorded nor said why")
	}
}

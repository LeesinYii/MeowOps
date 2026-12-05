package workbench

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"motty/internal/ai/store"
	"motty/internal/i18n"
	"motty/internal/speech"
	"motty/internal/wiki"
)

// wikiView is which of the knowledge base's three shapes is on screen: the
// landing page that asks what you are looking for, the results of having asked,
// or the drafts the loop wrote and the standard has not passed yet.
type wikiView uint8

const (
	// wikiViewHome is the page the window opens on: a search box, the state of
	// the library, and what changed lately.
	wikiViewHome wikiView = iota
	// wikiViewResults is the search results beside the open page.
	wikiViewResults
	// wikiViewDrafts is the candidates waiting to be promoted. It is a separate
	// shape rather than a search result because a draft is not in the index: it
	// has no snippet to show, and opening one must not look like opening
	// knowledge.
	wikiViewDrafts
)

// wikiHitLimit is how many results one search returns. Beyond a few dozen the
// answer is not a longer list but a better query.
const wikiHitLimit = 50

// voiceState is the microphone's side of the search box.
type voiceState struct {
	recorder *speech.Recorder
	// active is set while the microphone is open.
	active bool
	// busy is set while a recording is being transcribed.
	busy bool
	// meter is the last loudness reading, drawn as a level bar.
	meter float64
	// err is why the microphone or the recogniser did not work, and errTone is
	// what kind of news that was: no recogniser configured yet is a thing to
	// do, a service that did not answer is a failure, and the two must not be
	// painted the same colour.
	err     string
	errTone wikiTone
	// needSetup is set when the reason is that no recogniser is configured:
	// that is the one failure the reader can fix here, so it is the one that
	// brings a button instead of only a sentence.
	needSetup bool
	// heard is the last text a recording produced, kept so the same words can
	// be corrected by hand instead of spoken again.
	heard string
	// results carries a finished transcription back to the window thread.
	results chan voiceResult
	// epoch changes whenever a recording is abandoned or superseded. A
	// recogniser runs on its own goroutine; a result carrying an old epoch is
	// stale and must not fill the box.
	epoch int
	// cancel stops the in-flight recogniser when its result is no longer wanted.
	cancel context.CancelFunc
}

// voiceResult is one transcription, delivered from the goroutine that ran it.
type voiceResult struct {
	epoch int
	text  string
	err   error
}

// invalidateVoice makes any transcription already in flight stale. It is the
// window-thread side of leaving, stopping or restarting a recording: the
// recogniser cannot be trusted to stop just because the reader pressed back.
func (state *State) invalidateVoice() {
	voice := &state.wiki.voice
	voice.epoch++
	if voice.cancel != nil {
		voice.cancel()
		voice.cancel = nil
	}
	voice.results = nil
	voice.busy = false
}

// abandonWikiVoice closes the microphone without asking a recogniser to hear a
// recording the reader has already left behind.
func (state *State) abandonWikiVoice() {
	voice := &state.wiki.voice
	if voice.recorder != nil {
		voice.recorder.Abandon()
		voice.recorder = nil
	}
	voice.active = false
	voice.meter = 0
	state.invalidateVoice()
}

// wikiRunSearch runs the query in the box and shows the results. quiet is set
// when the search is a side effect of a reload: the count must not replace a
// message the reader needs to see, such as "Took in 12".
func (state *State) wikiRunSearch(quiet bool) {
	state.wikiRunSearchIn(nil, quiet)
}

// wikiRunSearchIn is wikiRunSearch over pages the caller has already read. A
// reload passes the snapshot it took, so one visit to the page reads the library
// once; every other caller passes nil and the search reads the library itself.
func (state *State) wikiRunSearchIn(pages []wiki.Page, quiet bool) {
	view := &state.wiki
	query := strings.TrimSpace(view.query.String())
	if query == "" {
		view.view = wikiViewHome
		view.hits = nil
		view.searched = false
		return
	}
	if view.bundle == nil {
		state.ensureWikiLoaded()
	}
	if view.bundle == nil {
		// A library that failed to open is the one state the reader can fix
		// from here: the landing page's Refresh retries the open.
		state.setWikiStatus(state.wikiText(
			"The knowledge base is not open. Press Refresh to retry.",
			"知识库未打开，点刷新重试。"), wikiToneWarning)
		return
	}
	var hits []wiki.Hit
	if pages != nil {
		hits = wiki.SearchIn(pages, query, wikiHitLimit)
	} else {
		found, err := view.bundle.Search(query, wikiHitLimit)
		if err != nil {
			state.setWikiStatus(err.Error(), wikiToneDanger)
			return
		}
		hits = found
	}
	view.hits = hits
	view.view = wikiViewResults
	view.searched = true
	view.rows = make([]wiki.Page, 0, len(hits))
	for _, hit := range hits {
		view.rows = append(view.rows, hit.Page)
	}
	// Open the best result so the page beside the list is never blank after a
	// search: an empty pane reads as a failed search. The hit already carries
	// the page's text, so this needs no second read of the file.
	if len(hits) > 0 {
		state.showWikiDetail(hits[0].Page)
	} else {
		view.open = ""
		view.detail = wiki.Page{}
		view.blocks = nil
		view.detailEmpty = false
	}
	if !quiet {
		state.setWikiStatus(state.wikiText(
			countWords(len(hits), "result", "results"),
			"找到 "+strconv.Itoa(len(hits))+" 条"), wikiToneQuiet)
	}
}

// wikiBackToHome clears the search and returns to the landing page.
func (state *State) wikiBackToHome() {
	view := &state.wiki
	view.view = wikiViewHome
	view.hits = nil
	view.searched = false
	view.query = *text.NewEditor("")
	state.setWikiStatus("", wikiToneQuiet)
	// The page is back to asking one question, so the cursor goes back into the
	// box that asks it.
	view.wantFocus = true
	state.stopWikiVoice()
	// stopWikiVoice may just have started a recogniser. Nothing that comes back
	// from it belongs to the page the reader is now looking at.
	state.invalidateVoice()
}

// wikiSearchKey handles the keys the search box and result list own.
func (state *State) wikiSearchKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	view := &state.wiki
	if state.activeSection != sectionWiki {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyEscape:
		if event.Repeat || state.modal != modalNone {
			return gfx.EventResult{}, false
		}
		if view.voice.active {
			state.stopWikiVoice()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		if view.view != wikiViewHome {
			state.wikiBackToHome()
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	case gfx.KeyEnter:
		if event.Repeat || event.Target != hitWikiQuery {
			return gfx.EventResult{}, false
		}
		state.wikiRunSearch(false)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyUp, gfx.KeyDown:
		if view.view == wikiViewHome || event.Repeat {
			return gfx.EventResult{}, false
		}
		// In the results the arrow keys only work from the box that asked or a
		// row of the list. The drafts view has no box, so a row is the only
		// thing focus can be on and there is nothing to disambiguate.
		if view.view == wikiViewResults &&
			event.Target != hitWikiQuery && event.Target.Scope() != hitWikiPage {
			return gfx.EventResult{}, false
		}
		step := 1
		if event.Key == gfx.KeyUp {
			step = -1
		}
		state.moveWikiSelection(step)
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

// moveWikiSelection opens the next or previous result, which is how a list of
// search results is read without the mouse.
func (state *State) moveWikiSelection(step int) {
	view := &state.wiki
	if len(view.rows) == 0 {
		return
	}
	current := -1
	for index, page := range view.rows {
		if page.Path == view.open {
			current = index
			break
		}
	}
	next := current + step
	if next < 0 {
		next = 0
	}
	if next >= len(view.rows) {
		next = len(view.rows) - 1
	}
	state.openWikiPage(next)
}

// startWikiVoice opens the microphone. A failure is shown in the search box's
// own line rather than in a dialog: nothing about a missing microphone should
// interrupt what the reader was typing.
func (state *State) startWikiVoice() {
	voice := &state.wiki.voice
	if voice.busy || voice.active {
		return
	}
	state.invalidateVoice()
	// A new recording starts with no answer yet. The previous answer otherwise
	// stayed under the box and read as the result of this recording.
	voice.heard = ""
	voice.err, voice.errTone, voice.needSetup = "", wikiToneQuiet, false
	// Ask for the recogniser before the microphone opens. A reader who speaks a
	// sentence and only then learns nothing can hear it has spent the sentence
	// for nothing, and speaking is the slow way to find out.
	if transcriber, reason := state.wikiTranscriber(); transcriber == nil {
		if state.wikiCouldTranscribe() {
			// Everything is written down; only the vault is shut. That is a
			// sentence, not a form, and it is a thing to do rather than a
			// failure of the machine.
			voice.err, voice.errTone = reason, wikiToneWarning
			state.wakeWiki()
			return
		}
		state.openWikiVoiceSetup()
		return
	}
	recorder, err := speech.Start()
	if err != nil {
		voice.err = state.wikiText(
			"No microphone. Check the system's input device.",
			"没有可用的麦克风，检查系统输入设备。")
		voice.errTone = wikiToneDanger
		return
	}
	voice.recorder = recorder
	voice.active = true
	voice.meter = 0
	state.wakeWiki()
}

// cancelWikiVoice stops waiting for a transcription. The recogniser may still
// be running; invalidating its epoch means its answer is ignored when it
// arrives, which is the only cancellation a network call can honour.
func (state *State) cancelWikiVoice() {
	voice := &state.wiki.voice
	if !voice.busy {
		return
	}
	state.invalidateVoice()
	voice.heard = ""
	voice.err = state.wikiText("Transcription cancelled.", "已取消识别。")
	voice.errTone = wikiToneInfo
	state.wakeWiki()
}

// stopWikiVoice closes the microphone and sends what was said to the recogniser.
func (state *State) stopWikiVoice() {
	voice := &state.wiki.voice
	if !voice.active || voice.recorder == nil {
		return
	}
	// A stop makes every earlier transcription stale, including one the reader
	// started on a previous recording on this same page.
	state.invalidateVoice()
	clip, err := voice.recorder.Stop()
	voice.recorder = nil
	voice.active = false
	voice.meter = 0
	if err != nil {
		voice.err = state.wikiText(
			"The recording did not finish cleanly. Press the microphone again.",
			"这段录音没能正常收尾，再按一次麦克风。")
		voice.errTone = wikiToneDanger
		return
	}
	if clip.Empty() {
		// Not a failure: the reader pressed and let go too soon, which is an
		// instruction rather than a fault.
		voice.err = state.wikiText("That was too short. Hold the microphone a little longer.",
			"太短了，按住麦克风多说一会儿。")
		voice.errTone = wikiToneInfo
		return
	}
	if clip.Silent() {
		// The microphone was open and nobody was talking. A recogniser would
		// answer this with an invented subtitle credit rather than with nothing.
		voice.err = state.wikiText("The microphone heard nothing. Check that it is not muted.",
			"麦克风没有收到声音，看看是不是静音了。")
		voice.errTone = wikiToneWarning
		return
	}
	transcriber, reason := state.wikiTranscriber()
	if transcriber == nil {
		voice.err = reason
		// The setup form is the fix for a machine with nothing written down. A
		// vault that is still locked is fixed by unlocking it, so offering the
		// form there would ask for an address the reader has already typed.
		voice.needSetup = !state.wikiCouldTranscribe()
		voice.errTone = wikiToneWarning
		state.wakeWiki()
		return
	}
	voice.needSetup = false
	voice.busy = true
	voice.err = ""
	epoch := voice.epoch
	ctx, cancel := context.WithCancel(context.Background())
	voice.cancel = cancel
	results := make(chan voiceResult, 1)
	voice.results = results
	go func() {
		text, err := transcriber.Transcribe(ctx, clip, state.wikiVoiceLanguage())
		results <- voiceResult{epoch: epoch, text: text, err: err}
	}()
	state.wakeWiki()
}

// pumpWikiVoice takes a finished transcription on the window thread, fills the
// box with it and runs the search. One press should end with results on screen,
// not with text the reader then has to submit.
func (state *State) pumpWikiVoice() {
	voice := &state.wiki.voice
	if voice.active && voice.recorder != nil {
		voice.meter = voice.recorder.Level()
		if voice.recorder.Full() {
			state.stopWikiVoice()
		}
	}
	if voice.results == nil {
		return
	}
	select {
	case result := <-voice.results:
		voice.results = nil
		voice.busy = false
		if voice.cancel != nil {
			voice.cancel()
			voice.cancel = nil
		}
		if result.epoch != voice.epoch {
			// The reader left the page or started again while this was being
			// recognised. Throwing it away is why back actually goes back.
			return
		}
		if result.err != nil {
			voice.err, voice.errTone, voice.needSetup = state.wikiVoiceError(result.err)
			return
		}
		heard := speech.StripTimestamps(result.text)
		voice.heard = heard
		state.wiki.query = *text.NewEditor(heard)
		state.wikiRunSearch(false)
	default:
	}
}

// wikiVoiceError turns a recogniser failure into a sentence to show, the tone
// that sentence is painted in, and whether the reader can fix it here.
//
// The three answers differ: a reason the reader can act on brings the setup
// button with it, and one they cannot act on must not send them to a form that
// cannot help. The raw error is never shown — it is an English string from a
// library, and what the reader needs is which of the two things to change.
func (state *State) wikiVoiceError(err error) (string, wikiTone, bool) {
	switch {
	case errors.Is(err, speech.ErrSilent):
		return state.wikiText("Nothing was recognised. Try again, a little closer.",
			"没有识别到内容，靠近一点再说一次。"), wikiToneInfo, false
	case errors.Is(err, speech.ErrNoTranscriber):
		return state.wikiText("No recogniser is set up for voice search.",
			"还没有配置语音识别服务。"), wikiToneWarning, true
	}
	// Everything else came back from the recogniser itself: a command this
	// machine could not run, an address that did not answer, a key the service
	// refused. All three are fixed in the one form that describes both ways, and
	// all three are a failure rather than a note.
	return state.wikiText(
		"The recogniser did not work. Check the command or the service in voice settings.",
		"识别服务没能用起来。到语音设置里检查一下命令或服务地址。"), wikiToneDanger, true
}

// whisperProbe is the one-time look for a whisper.cpp install on this machine.
// The negative answer is kept too: a reader without one is the common case, and
// it is the one that would otherwise be paid on every press.
type whisperProbe struct {
	done    bool
	command *speech.Command
	found   bool
}

// localWhisper returns the whisper.cpp this machine has, looking once per
// window. The search runs exec.LookPath and stats a dozen directories and up to
// sixteen model files; on a home directory served over the network that is tens
// of milliseconds, and the microphone used to pay it on every press and the
// setup form again on every open. The answer is kept per state, so a test that
// installs a recogniser starts from its own empty probe.
func (state *State) localWhisper() (*speech.Command, bool) {
	probe := &state.wiki.whisper
	if !probe.done {
		probe.done = true
		probe.command, probe.found = speech.LocalWhisper()
	}
	return probe.command, probe.found
}

// wikiVoiceLanguage is the language hint handed to the recogniser. The window's
// own language decides, because a person searches in the language they read in.
func (state *State) wikiVoiceLanguage() string {
	switch state.language {
	case i18n.Chinese, i18n.TraditionalChinese:
		return "zh"
	}
	return "en"
}

// wikiTranscriber builds the recogniser this machine can use, or says why there
// is none. A machine with no configured provider still records; it just cannot
// turn the recording into words.
//
// The order is the order of how much the reader had to say: a command was typed
// on purpose, an address typed here was typed on purpose, and a provider from
// the AI settings is only a guess at which service can hear.
func (state *State) wikiTranscriber() (speech.Transcriber, string) {
	view := &state.wiki
	if view.asrCommand != "" {
		return &speech.Command{Path: view.asrCommand, Args: view.asrArgs}, ""
	}
	if address := view.asrBaseURL; address != "" {
		return &speech.HTTP{
			BaseURL: address,
			APIKey:  state.wikiASRKey(),
			Model:   view.asrModel,
		}, ""
	}
	// whisper.cpp on this machine is a recogniser someone installed on purpose,
	// so it is preferred over guessing that a chat provider can hear.
	if local, ok := state.localWhisper(); ok {
		return local, ""
	}
	provider, ok := state.wikiSpeechProvider()
	if !ok {
		// A locked vault is not an unconfigured machine: asking the reader to
		// type an address they already typed would be the wrong question.
		if state.wikiCouldTranscribe() {
			return nil, state.wikiText(
				"The transcription service's key is locked. Unlock the vault and press again.",
				"转写服务的密钥还没解锁。解锁密钥库后再按一次。")
		}
		// Short on purpose: the sentence sits beside the button that fixes it,
		// and the form behind that button says what the two ways are.
		return nil, state.wikiText("No recogniser yet.", "还没有识别服务。")
	}
	return &speech.HTTP{
		BaseURL: provider.BaseURL,
		APIKey:  provider.APIKey,
		Model:   view.asrModel,
	}, ""
}

// wikiASRKey is the key kept for the address typed in the voice form. It lives
// in the vault under the aikey prefix, so the sync engine carries it to another
// machine with the providers' keys.
func (state *State) wikiASRKey() string {
	if state.secrets.vault == nil {
		return ""
	}
	key, found, err := state.secrets.vault.Get(wikiASRSecretName())
	if err != nil || !found {
		return ""
	}
	return key
}

// transcriptionHosts are the services known to answer /audio/transcriptions on
// the same base URL their chat models use. A provider outside this list is not
// picked: sending a recording to a chat-only endpoint fails after the reader
// has already spoken, which is later and ruder than asking once.
var transcriptionHosts = [...]string{
	"api.openai.com",
	"api.groq.com",
	"api.siliconflow.cn",
	"api.deepinfra.com",
	"api.together.xyz",
}

// wikiCouldTranscribe reports whether a recogniser is configured at all, without
// asking the vault for its key. The two questions differ: a machine can be told
// where to send a recording and still be unable to open the door, and only the
// second case is the setup form's business.
func (state *State) wikiCouldTranscribe() bool {
	view := &state.wiki
	if view.asrCommand != "" || view.asrBaseURL != "" {
		return true
	}
	if _, ok := state.localWhisper(); ok {
		return true
	}
	opened, err := state.aiStore()
	if err != nil {
		return false
	}
	providers, err := opened.Providers()
	if err != nil {
		return false
	}
	for _, provider := range providers {
		if provider.Enabled && strings.TrimSpace(provider.BaseURL) != "" &&
			provider.Kind != store.KindAnthropic && !store.IsCLIKind(provider.Kind) &&
			speaksTranscriptions(provider.BaseURL) {
			return true
		}
	}
	return false
}

// speaksTranscriptions reports whether an address is one this program knows can
// turn a recording into words. A loopback address counts: that is where a local
// whisper server listens.
func speaksTranscriptions(baseURL string) bool {
	host := strings.ToLower(strings.TrimSpace(baseURL))
	if index := strings.Index(host, "://"); index >= 0 {
		host = host[index+3:]
	}
	if index := strings.IndexAny(host, "/:?"); index >= 0 {
		host = host[:index]
	}
	switch host {
	case "localhost", "127.0.0.1", "0.0.0.0", "::1":
		return true
	}
	for _, known := range transcriptionHosts {
		if host == known || strings.HasSuffix(host, "."+known) {
			return true
		}
	}
	return false
}

// wikiSpeechProvider picks the provider a recording is sent to. Only an HTTP
// provider can transcribe: a CLI provider runs a coding agent and has no audio
// route, and an Anthropic provider has none either. A provider whose address is
// not known to accept recordings is skipped rather than guessed at.
func (state *State) wikiSpeechProvider() (speechProvider, bool) {
	opened, err := state.aiStore()
	if err != nil {
		return speechProvider{}, false
	}
	providers, err := opened.Providers()
	if err != nil {
		return speechProvider{}, false
	}
	for _, provider := range providers {
		if !provider.Enabled || strings.TrimSpace(provider.BaseURL) == "" {
			continue
		}
		// Only an HTTP provider has an audio route. A CLI provider runs a coding
		// agent, and an Anthropic provider serves chat only.
		if provider.Kind == store.KindAnthropic || store.IsCLIKind(provider.Kind) {
			continue
		}
		if !speaksTranscriptions(provider.BaseURL) {
			continue
		}
		keyed, ok := state.aiKeyedProvider(provider, func() { state.wakeWiki() })
		if !ok {
			return speechProvider{}, false
		}
		return speechProvider{BaseURL: keyed.BaseURL, APIKey: keyed.APIKey}, true
	}
	return speechProvider{}, false
}

// speechProvider is the part of a provider a transcriber needs.
type speechProvider struct {
	BaseURL string
	APIKey  string
}

// wikiQueryField binds the search box to the query string exactly once, so what
// is typed survives every repaint.
func (state *State) wikiQueryField() *ui.Field {
	view := &state.wiki
	if !view.queryBound {
		view.queryField.Bind(&view.query)
		view.queryBound = true
	}
	return &view.queryField
}

// countWords writes "1 result" and "3 results" without a plural rule table.
func countWords(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return strconv.Itoa(count) + " " + many
}

package workbench

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/gfx"
	"motty/internal/i18n"
	"motty/internal/wikiloop"
)

// A round of the growth loop is the one action on this page that takes minutes
// instead of a paint. It therefore runs off the window thread and reports over
// channels, the same shape the WeChat delivery pass uses: the goroutine owns the
// work, the paint owns the state.

// wikiRoundState is the round in progress, or what the last one came to.
type wikiRoundState struct {
	running bool
	stage   wikiloop.Stage
	detail  string
	started time.Time
	events  chan wikiRoundEvent
	done    chan wikiRoundResult
	cancel  context.CancelFunc
	// last is the newest round record on disk. It is read when the page loads
	// and replaced when a round this window started finishes.
	last    wikiloop.Report
	hasLast bool
	// err is why a round could not start, in words the reader can act on.
	err string
}

// wikiRoundEvent is one progress line from the running round.
type wikiRoundEvent struct {
	stage  wikiloop.Stage
	detail string
}

// wikiRoundResult is what a finished round returns.
type wikiRoundResult struct {
	report wikiloop.Report
	err    error
}

// wikiRoundModel picks what a round talks to: the model this window is on,
// because that is the one the reader last chose. A missing model is answered
// before the round starts, not by surfacing a provider's 400 halfway through.
func (state *State) wikiRoundModel(retry func()) (wikiloop.Model, string) {
	if _, err := state.aiStore(); err != nil {
		return nil, state.wikiText(
			"The AI settings would not open: "+err.Error(),
			"打不开 AI 设置："+err.Error())
	}
	provider, ok := state.aiProviderByID(state.ai.modelProvider)
	if !ok || state.ai.modelName == "" {
		return nil, state.wikiText(
			"No model yet. Set one up in Settings, then press again; a round needs a model to read and write.",
			"还没有可用的模型。到「设置 → AI」配一个再按一次——这一轮要它读素材、写页面。")
	}
	provider, usable := state.aiKeyedProvider(provider, retry)
	if !usable {
		return nil, state.wikiText(
			"Unlock the key store and the round starts.",
			"密钥库锁着，解锁之后这一轮就会开始。")
	}
	return wikiloop.ProviderModel{
		Provider: state.aiProvider(provider),
		Name:     state.ai.modelName,
	}, ""
}

// startWikiRound begins a round, or stops the one that is running.
func (state *State) startWikiRound() {
	view := &state.wiki
	round := &view.round
	if round.running {
		state.stopWikiRound()
		return
	}
	state.ensureWikiLoaded()
	bundle := view.bundle
	if bundle == nil {
		state.setWikiStatus(state.wikiText("The library is not open yet.", "知识库还没打开。"), wikiToneWarning)
		return
	}
	model, problem := state.wikiRoundModel(func() { state.startWikiRound() })
	if model == nil {
		round.err = problem
		state.setWikiStatus(problem, wikiToneDanger)
		state.wakeWiki()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan wikiRoundEvent, 16)
	done := make(chan wikiRoundResult, 1)
	round.running = true
	round.err = ""
	round.stage = wikiloop.StageExtract
	round.detail = ""
	round.started = time.Now()
	round.cancel = cancel
	round.events = events
	round.done = done
	invalidate := state.options.Invalidate
	var lastWake atomic.Int64
	wake := func() {
		if invalidate == nil {
			return
		}
		// A round reports on every source and every page. Repainting for each
		// of them spends the window's whole budget on a progress line, so the
		// line is updated at most about once a second.
		now := time.Now().UnixMilli()
		if previous := lastWake.Load(); now-previous >= 800 && lastWake.CompareAndSwap(previous, now) {
			invalidate()
		}
	}
	reviewer := state.ai.modelName
	go func() {
		report, err := wikiloop.Run(ctx, wikiloop.Config{
			Bundle:   bundle,
			Model:    model,
			Review:   true,
			Reviewer: reviewer,
			Commit:   true,
			Progress: func(stage wikiloop.Stage, detail string) {
				select {
				case events <- wikiRoundEvent{stage: stage, detail: detail}:
				default:
					// A dropped progress line costs a sentence; blocking here
					// would cost the round.
				}
				wake()
			},
		})
		done <- wikiRoundResult{report: report, err: err}
		// The round ran off the window thread, so nothing else will paint the
		// result in: ask for the repaint that does.
		if invalidate != nil {
			invalidate()
		}
	}()
	state.wakeWiki()
}

// stopWikiRound asks the round to end at its next step. Cancelling does not
// interrupt a request already in flight; it stops the next one, which is what
// keeps a half-written page off the disk.
func (state *State) stopWikiRound() {
	round := &state.wiki.round
	if !round.running || round.cancel == nil {
		return
	}
	round.cancel()
	state.setWikiStatus(
		state.wikiText("Stopping after this step…", "正在停下，等当前这一步做完…"), wikiToneInfo)
	state.wakeWiki()
}

// pumpWikiRound takes in what the running round has said. It runs on the window
// thread, from the paint that follows, so the state it changes is the state this
// thread owns.
func (state *State) pumpWikiRound() {
	view := &state.wiki
	round := &view.round
	if !round.running {
		return
	}
	if round.events != nil {
		// The newest line is the only one worth showing, so drain to the end.
	drain:
		for {
			select {
			case event := <-round.events:
				round.stage, round.detail = event.stage, event.detail
			default:
				break drain
			}
		}
	}
	if round.done == nil {
		return
	}
	select {
	case result := <-round.done:
		round.running = false
		round.cancel = nil
		round.done = nil
		round.events = nil
		if result.err != nil {
			round.err = result.err.Error()
			state.setWikiStatus(result.err.Error(), wikiToneDanger)
			return
		}
		round.last, round.hasLast = result.report, true
		round.err = ""
		state.setWikiStatus(state.wikiRoundFinished(result.report), wikiToneSuccess)
		state.reloadWiki()
		state.wakeWiki()
	default:
	}
}

// wikiRoundLabel is the button's word. A round takes minutes, so the control
// that starts one has to be the one that ends it.
func (state *State) wikiRoundLabel() string {
	if state.wiki.round.running {
		return state.wikiText("Stop", "停止")
	}
	return state.wikiText("Grow a round", "跑一轮")
}

// wikiRoundColor gives the line under the actions the colour its meaning
// carries. It follows the same order of precedence wikiRoundLine uses, so the
// sentence on screen and its colour cannot disagree: a running round is
// information, a failure is a failure, another action's notice keeps the tone it
// was recorded with, and a finished round is a result. The accent is not used
// here — it is the primary action's ink, and a status line in it reads as one
// more thing to press.
func (state *State) wikiRoundColor() gfx.Color {
	view := &state.wiki
	round := &view.round
	switch {
	case round.running:
		return state.pal.info
	case round.err != "":
		return state.pal.danger
	case view.status != "":
		return state.toneColor(view.statusTone)
	case round.hasLast:
		return state.pal.success
	}
	return state.pal.muted
}

// wikiRoundLine is the quiet line under the actions: what the round is doing
// now, or what the last action came to. It is empty when there is nothing to say.
func (state *State) wikiRoundLine() string {
	view := &state.wiki
	round := &view.round
	switch {
	case round.running:
		return state.wikiRoundProgress()
	case view.status != "":
		// The landing page's other actions — take in, rebuild, check links — and
		// a round that could not start all say what happened here. Without this
		// line a press looks like nothing happened.
		return view.status
	case round.hasLast:
		return state.wikiRoundSummary(round.last)
	}
	return ""
}

// wikiRoundProgress is the running line: the step, what it is working on, and
// how long it has been at it. The seconds are there because a round that says
// nothing for two minutes reads as a frozen window.
func (state *State) wikiRoundProgress() string {
	round := &state.wiki.round
	var step string
	switch round.stage {
	case wikiloop.StageSelect:
		step = state.wikiText("Choosing which pages to write", "正在选题")
	case wikiloop.StageWrite:
		step = state.wikiText("Writing", "正在写")
	case wikiloop.StageReview:
		step = state.wikiText("Reviewing against the sources", "正在对照原文评审")
	default:
		step = state.wikiText("Reading material", "正在读素材")
	}
	if round.detail != "" {
		// Material is named by its file, not by its path: the directory is the
		// same for every line and would only push the name out of sight.
		step += " " + filepath.Base(round.detail)
	}
	seconds := strconv.Itoa(int(time.Since(round.started).Seconds()))
	return step + " · " + state.wikiText(seconds+"s", seconds+" 秒")
}

// wikiRoundSummary is one line about a finished round.
func (state *State) wikiRoundSummary(report wikiloop.Report) string {
	if state.language == i18n.Chinese || state.language == i18n.TraditionalChinese {
		return report.Summary()
	}
	pages, ready := report.Wrote()
	return fmt.Sprintf("Round %d: read %d, wrote %d, %d passed the gates",
		report.Round, len(report.Sources), pages, ready)
}

// wikiRoundFinished is the line a round just started leaves behind. It names
// where the pages went: a draft is not in the search results, so without this
// the reader has no way to open what was just written.
func (state *State) wikiRoundFinished(report wikiloop.Report) string {
	line := state.wikiRoundSummary(report)
	pages, _ := report.Wrote()
	if pages > 0 {
		line += state.wikiText(". Drafts are in the drafts folder.", "。草稿在 drafts 目录。")
	}
	return line
}

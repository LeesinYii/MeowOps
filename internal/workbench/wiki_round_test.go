package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"motty/internal/ai/llm"
	"motty/internal/ai/store"
	"motty/internal/wiki"
)

// paintUntil paints the knowledge base until done is true. A round reports over
// channels and only a paint takes the report in, so waiting without painting
// waits forever.
func paintUntil(t *testing.T, state *State, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		var canvas gfx.Canvas
		state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
		time.Sleep(2 * time.Millisecond)
	}
}

// roundAnswer is a model that answers the three questions a round asks with
// fixed text. The point of the test is the window's behaviour around a round,
// not the model's judgement, so the answers are constants.
type roundAnswer struct {
	// calls counts the questions asked, so a test can prove a round that could
	// not start never asked any.
	calls int
	// failWith makes every answer fail, for the branch where the provider is
	// reachable but wrong.
	failWith error
}

func (model *roundAnswer) Models(context.Context) ([]string, error) {
	return []string{"fake-model"}, nil
}

func (model *roundAnswer) Stream(_ context.Context, request llm.Request) (<-chan llm.Event, error) {
	model.calls++
	if model.failWith != nil {
		return nil, model.failWith
	}
	var answer string
	switch {
	case strings.Contains(request.System, "这一步只做抽取"):
		answer = `{"claims":[{"text":"要先读再动手","quote":"先把该读的读完再动手"}],` +
			`"concepts":[{"title":"知识前置","slug":"knowledge-up-front","why":"两篇都在说同一件事"}]}`
	case strings.Contains(request.System, "排下一轮要写的页"):
		answer = `{"tasks":[{"title":"知识前置","slug":"knowledge-up-front","action":"new","path":"",` +
			`"sources":["sources/alpha.md","sources/beta.md"],"angle":"动手前先读完"}]}`
	case strings.Contains(request.System, "逐条核对下面列出的 6 条结论"):
		answer = `{"checks":[{"verdict":"found","source":"sources/alpha.md","why":"原文有"},` +
			`{"verdict":"found","source":"sources/alpha.md","why":"原文有"},` +
			`{"verdict":"found","source":"sources/alpha.md","why":"原文有"},` +
			`{"verdict":"found","source":"sources/alpha.md","why":"原文有"},` +
			`{"verdict":"found","source":"sources/alpha.md","why":"原文有"},` +
			`{"verdict":"found","source":"sources/alpha.md","why":"原文有"}],"fabricated":false}`
	default:
		answer = roundConceptPage
	}
	events := make(chan llm.Event, 2)
	events <- llm.Event{Kind: llm.EventText, Text: answer}
	events <- llm.Event{Kind: llm.EventDone, Usage: llm.Usage{InputTokens: 12, OutputTokens: 34}}
	close(events)
	return events, nil
}

// roundConceptPage is a page that passes every mechanical gate, so the test can
// assert the success line rather than a list of refusals.
const roundConceptPage = `---
type: Concept
title: 知识前置
sources: [sources/alpha.md, sources/beta.md]
confidence: unverified
---

**一句话**：动手之前先把这个领域该读的东西读完，比做到一半再回头补课省时间。

## 解决什么问题

外行最常犯的错是先动手再理解。等到发现方向错了，已经写下去的代码和已经花掉的时间都收不回来，
而当初真正需要的只是先读两篇入门材料，把术语、边界和已知的坑弄清楚。先读的成本是一次性的，
补课的成本会随着投入增加而一起增加。[素材甲](/sources/alpha.md)

## 怎么做

先列出这个领域里绕不开的几个名字和概念，再花半天把它们的入门材料读掉，读到能自己复述这段
材料在解决什么问题为止。然后把读到的结论写成几条自己的话，标出哪一条来自哪篇材料。之后动手
时遇到分叉，回去看这几条结论，而不是重新搜一遍。[素材乙](/sources/beta.md)

## 代价与边界

先读要花时间，而且读错材料比不读更糟：一篇带货文会让人以为已经懂了。所以要先判断材料是
不是第一手，作者有没有写代价。这条做法对熟悉领域不成立，那时应该直接动手，用反馈代替阅读。

## 已知分歧

暂无。

## 相关

暂无。
`

// roundWorld is a window with two pieces of material in its library and a model
// that answers. It is the setup every round test starts from.
func roundWorld(t *testing.T) (*State, *roundAnswer) {
	t.Helper()
	state := newWikiState(t)
	bundle := state.wiki.bundle
	for _, name := range []string{"alpha", "beta"} {
		_, err := bundle.Write(wiki.Page{
			Path:    "sources/" + name + ".md",
			Kind:    wiki.KindSource,
			Title:   "素材 " + name,
			Origin:  "note",
			Updated: time.Now(),
			Body:    "先把该读的读完再动手。\n",
		})
		if err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}
	state.reloadWiki()
	return state, &roundAnswer{}
}

// A window with no model must say what to do about it. The failure it prevents
// is the one that arrives after the first request: a round that starts, spends
// nothing, and leaves a provider's error on the page instead of an instruction.
func TestARoundWithoutAModelSaysWhereToSetOneUp(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.startWikiRound()
	if state.wiki.round.running {
		t.Fatal("a round started with no model")
	}
	line := state.wikiRoundLine()
	if !strings.Contains(line, "设置") {
		t.Fatalf("the line does not name where to set a model up: %q", line)
	}
	_, texts := paintedTexts(state)
	if !contains(texts, "设置") {
		t.Fatal("the page never shows the line")
	}
}

// The whole point of the button: press it and a round runs to the end, leaves
// its pages in drafts and says what it did.
func TestPressingTheRoundButtonWritesDrafts(t *testing.T) {
	state, model := roundWorld(t)
	db, err := state.aiStore()
	if err != nil {
		t.Fatalf("open the AI store: %v", err)
	}
	if err := db.SaveProvider(store.Provider{
		ID: "fake", Name: "Fake", Kind: store.KindOpenAI,
		BaseURL: "https://example.test/v1", Enabled: true,
	}); err != nil {
		t.Fatalf("save provider: %v", err)
	}
	if err := db.SetDefaultModel("fake", "fake-model"); err != nil {
		t.Fatalf("set the default model: %v", err)
	}
	state.reloadAI()
	state.options.AIProvider = func(store.Provider) llm.Provider { return model }
	state.setActiveSection(sectionWiki)
	before := state.wiki.stats.Concepts

	state.clickWiki(hitWikiRound)
	if !state.wiki.round.running {
		t.Fatalf("the press did not start a round: %q", state.wiki.status)
	}
	paintUntil(t, state, "the round", func() bool { return !state.wiki.round.running })

	if model.calls == 0 {
		t.Fatal("the round finished without asking the model anything")
	}
	draft := filepath.Join(state.wiki.root, wiki.DirDrafts, "knowledge-up-front.md")
	if _, err := os.Stat(draft); err != nil {
		t.Fatalf("no draft was written: %v", err)
	}
	if !state.wiki.round.hasLast {
		t.Fatal("the round left no record behind")
	}
	if got := state.wiki.round.last.Round; got != 1 {
		t.Fatalf("round number = %d, want 1", got)
	}
	if pages, ready := state.wiki.round.last.Wrote(); pages != 1 || ready != 1 {
		t.Fatalf("wrote %d pages, %d ready; want 1 and 1", pages, ready)
	}
	if state.wiki.round.last.Scored() != 1 {
		t.Fatal("the window started a round without a reviewer")
	}
	line := state.wikiRoundLine()
	if !strings.Contains(line, "评审") {
		t.Fatalf("the line does not say the page was reviewed: %q", line)
	}
	if !strings.Contains(line, "第 1 轮") {
		t.Fatalf("the line does not report the round: %q", line)
	}
	// A draft is not in the search results, so the line has to say where it is.
	if !strings.Contains(line, "drafts") {
		t.Fatalf("the line does not say where the drafts are: %q", line)
	}
	// Drafts are not pages of the library: counting them would overstate what
	// the library knows.
	if got := state.wiki.stats.Concepts; got != before {
		t.Fatalf("the library counts %d concepts after a draft was written, it counted %d before", got, before)
	}
}

// While a round runs the control that started it is the control that ends it,
// because a round reads and writes for minutes.
func TestTheRoundButtonStopsWhatItStarted(t *testing.T) {
	state := newWikiState(t)
	if label := state.wikiRoundLabel(); strings.Contains(label, "停止") {
		t.Fatalf("an idle round is labelled %q", label)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state.wiki.round.running = true
	state.wiki.round.cancel = cancel
	if label := state.wikiRoundLabel(); !strings.Contains(label, "停止") {
		t.Fatalf("a running round is labelled %q", label)
	}
	state.startWikiRound()
	if ctx.Err() == nil {
		t.Fatal("the second press did not cancel the running round")
	}
}

// A round that fails says so where the reader is looking, rather than leaving a
// spinner up forever.
func TestAFailedRoundLeavesItsReasonOnThePage(t *testing.T) {
	state, model := roundWorld(t)
	model.failWith = context.Canceled
	db, err := state.aiStore()
	if err != nil {
		t.Fatalf("open the AI store: %v", err)
	}
	if err := db.SaveProvider(store.Provider{
		ID: "fake", Name: "Fake", Kind: store.KindOpenAI,
		BaseURL: "https://example.test/v1", Enabled: true,
	}); err != nil {
		t.Fatalf("save provider: %v", err)
	}
	if err := db.SetDefaultModel("fake", "fake-model"); err != nil {
		t.Fatalf("set the default model: %v", err)
	}
	state.reloadAI()
	state.options.AIProvider = func(store.Provider) llm.Provider { return model }
	state.setActiveSection(sectionWiki)
	state.startWikiRound()
	paintUntil(t, state, "the failed round", func() bool { return !state.wiki.round.running })
	if state.wiki.round.running {
		t.Fatal("a failed round left the button in its running state")
	}
	if state.wikiRoundLine() == "" {
		t.Fatal("a failed round said nothing")
	}
}

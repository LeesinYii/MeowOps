//go:build windows

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"motty/internal/i18n"
	"motty/internal/wiki"
	"motty/internal/wikiloop"
)

// TestWikiPageScreenshots renders the knowledge base page over a small bundle, so
// the layout can be looked at without building one from the archive. It is opt-in
// because it writes PNGs.
//
//	MOTTY_WIKI_SCREENSHOTS=/tmp/wiki go test ./internal/workbench/ -run TestWikiPageScreenshots
func TestWikiPageScreenshots(t *testing.T) {
	shots := os.Getenv("MOTTY_WIKI_SCREENSHOTS")
	if shots == "" {
		t.Skip("set MOTTY_WIKI_SCREENSHOTS to render the knowledge base page")
	}
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	// The fixture opens the hosts page; these pictures are of the knowledge base.
	state.setActiveSection(sectionWiki)

	bundle, err := wiki.Open(state.wikiRootPath())
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}
	// A real bundle can be rendered instead of the seeded one, which is what
	// shows how the page behaves over material the archive actually produced.
	if os.Getenv("MOTTY_WIKI_EMPTY") == "1" {
		// The empty library is a screen of its own: it must say what to do next
		// instead of showing three blank panels.
	} else if from := os.Getenv("MOTTY_WIKI_BUNDLE"); from != "" {
		if err := copyTree(from, bundle.Root()); err != nil {
			t.Fatalf("copy bundle: %v", err)
		}
	} else {
		seedWikiBundle(t, bundle)
	}

	width, height := 1280, 820
	if os.Getenv("MOTTY_WIKI_MIN") == "1" {
		// The page has to survive the smallest window the application allows.
		width, height = 960, 620
	}
	view, err := headless.Open(app.Config{
		Title: "Knowledge base", Width: width, Height: height, Tree: Tree(), Paint: state.Paint,
		OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key,
	}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()

	// The window now opens on the knowledge base, so the landing page is what a
	// first frame shows: the question, the counts, and what changed lately.
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wiki-home.png")); err != nil {
		t.Fatal(err)
	}

	// The round's two states. The progress line is drawn here because a line too
	// long for the width is only visible as a picture.
	if os.Getenv("MOTTY_WIKI_ROUND") == "1" {
		state.wiki.round.running = true
		state.wiki.round.stage = wikiloop.StageWrite
		state.wiki.round.detail = "drafts/llm-wiki.md"
		state.wiki.round.started = time.Now().Add(-12 * time.Second)
		if err := view.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := view.Screenshot(filepath.Join(shots, "wiki-round-running.png")); err != nil {
			t.Fatal(err)
		}
		state.wiki.round.running = false
		state.setWikiStatus(state.wikiRoundFinished(wikiloop.Report{
			Round:   2,
			Sources: []wikiloop.SourceResult{{Path: "sources/a.md"}, {Path: "sources/b.md"}},
			Tasks: []wikiloop.TaskResult{
				{Title: "LLM 维护的个人 Wiki", Draft: "drafts/llm-wiki.md"},
				{Title: "OKF 格式", Draft: "drafts/okf.md",
					Problems: []string{"length: 260 characters; the floor is 300"}},
			},
		}), wikiToneSuccess)
		if err := view.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := view.Screenshot(filepath.Join(shots, "wiki-round-done.png")); err != nil {
			t.Fatal(err)
		}
		state.setWikiStatus("", wikiToneQuiet)
	}

	// The candidates a round wrote and the standard held back. They are not in
	// the index, so this list is the only way to read one, and the picture is
	// how the "draft" pill and the score line are checked to fit beside a title
	// that is long enough to compete with them.
	if _, err := bundle.WriteDraft("llm-wiki", wiki.Page{
		Title: "LLM 维护的个人 Wiki", Confidence: wiki.ConfidenceLikely,
		Round: 2, Score: 62, Updated: time.Now(),
		Body: "# 是什么\n\n把一批 Markdown 文件交给模型维护，让它在读进新素材时同步改写相关页面。\n\n" +
			"# 关键结论\n\n候选人还没过门槛，所以它不进搜索，也不进统计。\n",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.WriteDraft("okf-format-held", wiki.Page{
		Title: "OKF 格式：为什么只强制一个字段", Confidence: wiki.ConfidenceUnverified,
		Round: 2, Score: 71, Updated: time.Now(),
		Body: "# 是什么\n\n格式只管互通的边界，不管内容本身。\n",
	}); err != nil {
		t.Fatal(err)
	}
	state.reloadWiki()
	state.openWikiDrafts()
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wiki-drafts.png")); err != nil {
		t.Fatal(err)
	}
	state.wikiBackToHome()
	state.reloadWiki()

	// The recording state is its own frame: the level bar and the stop mark only
	// exist while the microphone is open, and a picture is the only way to check
	// that they fit beside the box. A command is named first so the press opens
	// the microphone instead of the setup form: this frame is about recording.
	state.wiki.asrCommand = "whisper-cli"
	state.startWikiVoice()
	if state.wiki.voice.active {
		time.Sleep(300 * time.Millisecond)
		state.wiki.voice.meter = 0.55
		if err := view.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := view.Screenshot(filepath.Join(shots, "wiki-voice.png")); err != nil {
			t.Fatal(err)
		}
		if state.wiki.voice.recorder != nil {
			state.wiki.voice.recorder.Abandon()
		}
		state.wiki.voice.recorder = nil
		state.wiki.voice.active = false
	} else {
		t.Logf("skipped the recording frame: %s", state.wiki.voice.err)
	}

	// Asking a question is what the page is for, so the next frame is a
	// search over the same bundle.
	query := os.Getenv("MOTTY_WIKI_QUERY")
	if query == "" {
		query = "知识管理"
	}
	state.wiki.query = *text.NewEditor(query)
	state.wikiRunSearch(false)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wiki-page-open.png")); err != nil {
		t.Fatal(err)
	}

	// The mark pressed once: the filled star is the only sign the reader gets
	// that this article is now in their short list, so it is checked by eye.
	state.Click(hitWikiStar)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wiki-page-starred.png")); err != nil {
		t.Fatal(err)
	}
	state.Click(hitWikiStar)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}

	// A machine with no recogniser says so after a press of the microphone, and
	// the sentence carries the button that fixes it. The setup form itself is a
	// workbench form like the others; it is not drawn here because the headless
	// skin renders the page layer only, so a dialog over it comes out blank.
	state.wiki.voice.err = state.wikiText("No recogniser yet.", "还没有识别服务。")
	state.wiki.voice.errTone = wikiToneWarning
	state.wiki.voice.needSetup = true
	state.wiki.asrCommand, state.wiki.asrArgs = "", nil
	state.wiki.view = wikiViewHome
	for range 2 {
		if err := view.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if err := view.Screenshot(filepath.Join(shots, "wiki-voice-missing.png")); err != nil {
		t.Fatal(err)
	}
}

// seedWikiBundle writes a bundle that exercises every part of the page: two
// concept pages that link to each other, one broken link and a few source pages
// including a starred one.
func seedWikiBundle(t *testing.T, bundle *wiki.Bundle) {
	t.Helper()
	now := time.Now()
	sources := []wiki.Page{
		{
			Kind: wiki.KindSource, Title: "谷歌开源 Agent OKF 新标准",
			Origin: "wechat", URL: "https://mp.weixin.qq.com/s/okf", Author: "阳哥书房",
			Published: now.AddDate(0, 0, -3), Updated: now,
			Body: "谷歌近期发布了一个叫 Open Knowledge Format 的开放规范。\n\n" +
				"它要解决的问题，几乎每一个做 AI agent 的团队都踩过。\n",
		},
		{
			Kind: wiki.KindSource, Title: "Karpathy 实战知识图谱 Graphify",
			Origin: "wechat", URL: "https://mp.weixin.qq.com/s/graphify", Author: "AI炼金社",
			Published: now.AddDate(0, 0, -2), Updated: now, Starred: true,
			Body: "把整个代码库编译成知识图谱，让 AI 助手能够更深入地理解项目结构。\n",
		},
		{
			Kind: wiki.KindSource, Title: "我把 Karpathy 的 AutoResearch 搬到了软件开发领域",
			Origin: "wechat", URL: "https://mp.weixin.qq.com/s/autoresearch", Author: "鸟窝",
			Published: now.AddDate(0, 0, -1), Updated: now, Starred: true,
			Body: "只有 val loss 改善时才 commit，否则 git revert 回滚，然后继续下一轮。\n",
		},
	}
	paths := make([]string, 0, len(sources))
	for _, page := range sources {
		rel, err := bundle.Write(page)
		if err != nil {
			t.Fatalf("write source: %v", err)
		}
		paths = append(paths, filepath.Base(rel[:len(rel)-len(".md")]))
	}

	concepts := []wiki.Page{
		{
			Kind: wiki.KindConcept, Title: "LLM 维护的个人 Wiki",
			Tags: []string{"知识管理", "agent"}, Confidence: wiki.ConfidenceLikely,
			Published: now.AddDate(0, 0, -1), Updated: now,
			Sources: []string{paths[0], paths[1]},
			Body: "# 是什么\n\n" +
				"把一批 Markdown 文件交给模型维护，让它在读进新素材时同步改写相关页面和交叉引用。\n\n" +
				"# 关键结论\n\n" +
				"- 人放弃维护 Wiki，往往败在交叉引用这种琐碎更新上，而这正是模型擅长的。\n" +
				"- 目录结构本身就是知识图，文件路径就是概念的标识。\n\n" +
				"# 证据\n\n" +
				"见 [OKF 格式](/concepts/okf-format.md) 与两篇源文章。\n",
		},
		{
			Kind: wiki.KindConcept, Title: "OKF 格式",
			Tags: []string{"知识管理", "格式"}, Confidence: wiki.ConfidenceVerified,
			Published: now.AddDate(0, 0, -1), Updated: now,
			Sources: []string{paths[0]},
			Body: "# 是什么\n\n" +
				"一个 Markdown 目录加 YAML frontmatter 的开放规范，只强制 `type` 一个字段。\n\n" +
				"# 关键结论\n\n" +
				"- 格式只管互通的边界，不管内容本身。\n\n" +
				"# 争议\n\n" +
				"与 [不存在的页面](/concepts/missing.md) 的关系还没理清。\n",
		},
	}
	for _, page := range concepts {
		if _, err := bundle.Write(page); err != nil {
			t.Fatalf("write concept: %v", err)
		}
	}
	if _, err := bundle.RebuildIndex(); err != nil {
		t.Fatalf("index: %v", err)
	}
}

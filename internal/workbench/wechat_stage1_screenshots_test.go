//go:build windows

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"motty/internal/i18n"
	"motty/internal/wechat"
)

// TestWeChatStageOneScreenshots imports the real export into a throwaway archive
// and renders each tab of the native page. It is opt-in because the import walks
// the full 27k-article JSON and the chat export.
func TestWeChatStageOneScreenshots(t *testing.T) {
	shots := os.Getenv("MOTTY_WECHAT_SCREENSHOTS")
	export := os.Getenv("MOTTY_WECHAT_EXPORT")
	if shots == "" || export == "" {
		t.Skip("set MOTTY_WECHAT_SCREENSHOTS and MOTTY_WECHAT_EXPORT to render the WeChat page")
	}
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)

	archive, err := wechat.Open(state.wechatArchivePath())
	if err != nil {
		t.Fatal(err)
	}
	stats, err := archive.ImportDir(context.Background(), export)
	if err != nil {
		archive.Close()
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if stats.Articles != 27729 || stats.Messages != 8950 || stats.Voices != 715 {
		t.Fatalf("import = %+v", stats)
	}

	state.Click(hitWeChat)
	view, err := headless.Open(app.Config{Title: "WeChat assistant", Width: 1280, Height: 820, Tree: Tree(), Paint: state.Paint, OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	defer func() {
		if state.wechat.archive != nil {
			_ = state.wechat.archive.Close()
		}
	}()

	state.Click(hitWeChatTabOverview)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-overview.png")); err != nil {
		t.Fatal(err)
	}

	state.Click(hitWeChatTabChat)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-chat.png")); err != nil {
		t.Fatal(err)
	}
	state.wechat.sessionQuery.SetText("")
	if len(state.wechat.sessionRows) > 1 {
		state.wechat.sessionList.Select(1)
	}
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-chat-second.png")); err != nil {
		t.Fatal(err)
	}

	state.Click(hitWeChatTabArticles)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-articles.png")); err != nil {
		t.Fatal(err)
	}
	state.Click(hitWeChatArticleSource.At(1))
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-articles-push.png")); err != nil {
		t.Fatal(err)
	}

	state.Click(hitWeChatTabVoice)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-voice.png")); err != nil {
		t.Fatal(err)
	}

	state.Click(hitWeChatTabSearch)
	state.wechat.searchQuery.SetText("的")
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-search.png")); err != nil {
		t.Fatal(err)
	}
}

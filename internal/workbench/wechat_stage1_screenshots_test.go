//go:build wxhelper && windows

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/audio"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"motty/internal/i18n"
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

	state.startWeChatImport(export)
	progressShot := false
	deadline := time.Now().Add(180 * time.Second)
	for state.wechat.importing {
		state.pumpWeChat()
		if !progressShot && state.wechat.progress.Done >= 8000 {
			progressShot = true
			if err := view.Frame(); err != nil {
				t.Fatal(err)
			}
			if err := view.Screenshot(filepath.Join(shots, "wechat-import-progress.png")); err != nil {
				t.Fatal(err)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("import did not finish: %+v", state.wechat.progress)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !progressShot {
		t.Fatal("import finished before a progress frame was captured")
	}
	if overview := state.wechat.overview; overview.Articles != 27729 || overview.Messages != 8950 || overview.Voices != 715 || overview.Sessions != 63 {
		t.Fatalf("overview after import = %+v", overview)
	}

	state.startWeChatImport(export)
	deadline = time.Now().Add(60 * time.Second)
	for state.wechat.importing {
		state.pumpWeChat()
		if time.Now().After(deadline) {
			t.Fatalf("incremental import did not finish: %+v", state.wechat.progress)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(state.wechat.status, "跳过") {
		t.Fatalf("incremental import status = %q", state.wechat.status)
	}

	matchedVoices := 0
	sampleWAV := ""
	for _, rows := range state.wechat.messages {
		for _, message := range rows {
			if message.Kind != "voice" {
				continue
			}
			if voice, ok := state.wechatVoiceForMessage(message); ok {
				matchedVoices++
				if sampleWAV == "" {
					sampleWAV = state.wechatVoicePath(voice.WAVPath)
				}
			}
		}
	}
	if matchedVoices == 0 {
		t.Fatal("no chat voice message resolved to a local clip")
	}
	if sampleWAV != "" {
		format, pcm, err := readWAV(sampleWAV)
		if err != nil {
			t.Fatalf("read %s: %v", sampleWAV, err)
		}
		if format.SampleRate == 0 || format.Channels == 0 || len(pcm) == 0 {
			t.Fatalf("wav %s = %+v, %d bytes", sampleWAV, format, len(pcm))
		}
		output, openErr := audio.Open(format)
		if openErr != nil {
			t.Logf("audio device unavailable for %+v: %v", format, openErr)
		} else {
			_ = output.Close()
		}
	}
	t.Logf("chat voice messages resolved: %d", matchedVoices)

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
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		state.pumpWeChat()
		time.Sleep(40 * time.Millisecond)
		loaded := false
		for _, item := range state.wechat.thumbs {
			if !item.loading {
				loaded = true
			}
		}
		if loaded {
			break
		}
	}
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-chat-second.png")); err != nil {
		t.Fatal(err)
	}

	voiceSession := ""
	voiceRow := -1
	for _, session := range state.wechat.sessions {
		for index, message := range state.wechat.messages[session.ID] {
			if message.Kind != "voice" {
				continue
			}
			if _, ok := state.wechatVoiceForMessage(message); ok {
				voiceSession, voiceRow = session.ID, index
				break
			}
		}
		if voiceSession != "" {
			break
		}
	}
	if voiceSession == "" {
		t.Fatal("no chat with an inline voice message")
	}
	state.wechat.selectedSession = voiceSession
	for index, rowIndex := range state.wechat.sessionRows {
		if state.wechat.sessions[rowIndex].ID == voiceSession {
			state.wechat.sessionList.Select(index)
			break
		}
	}
	state.rebuildWeChatMessageRows()
	state.wechat.messageList.Select(voiceRow)
	state.wechat.messageList.ScrollTo(voiceRow, ui.ListCenter)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "wechat-chat-voice.png")); err != nil {
		t.Fatal(err)
	}
	t.Logf("inline voice chat %s, row %d", voiceSession, voiceRow)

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

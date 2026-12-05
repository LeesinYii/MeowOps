//go:build wxhelper

package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArticleLinkOnlyAcceptsHTTP(t *testing.T) {
	for _, raw := range []string{`javascript:alert(1)`, `file:///C:/Windows/win.ini`, `mailto:a@b.c`} {
		if _, err := weChatArticleURL(raw); err == nil {
			t.Fatalf("%q was accepted as an article link", raw)
		}
	}
	if got, err := weChatArticleURL(" https://mp.weixin.qq.com/s/abc "); err != nil ||
		got != "https://mp.weixin.qq.com/s/abc" {
		t.Fatalf("web link = %q, %v", got, err)
	}
}

func TestWeChatLiveExportNeedsExplicitSetting(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	if state.weChatLiveExportAllowed() {
		t.Fatal("live export is enabled without consent")
	}
	state.wechat.liveExport = true
	if !state.weChatLiveExportAllowed() {
		t.Fatal("the explicit setting was ignored")
	}
}

// The settings dialog is the consent surface. Turning live reading on also
// remembers whether decrypted copies are kept, and turning it off clears that
// consequence instead of leaving a hidden plaintext switch behind.
func TestWeChatSettingsSaveConsentAndCleanup(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.openWeChatSettings()
	form := &state.form
	if form.checkLabel == "" || form.check2Label == "" {
		t.Fatal("the settings dialog has no consent rows")
	}
	canvas, texts := paintedTexts(state)
	if _, ok := canvasHit(canvas.Hits(), hitFormCheckbox); !ok {
		t.Fatalf("the live consent row was not painted: %v", texts)
	}
	if _, ok := canvasHit(canvas.Hits(), hitFormCheckbox2); !ok {
		t.Fatalf("the keep-decrypted row was not painted: %v", texts)
	}
	state.Click(hitFormCheckbox)
	state.Click(hitFormCheckbox2)
	if !state.form.checked || !state.form.checked2 {
		t.Fatal("the two consent boxes did not toggle")
	}
	if msg := state.runSaveWeChatSettings(&state.form); msg != "" {
		t.Fatal(msg)
	}
	if !state.wechat.liveExport || !state.wechat.keepDecrypted {
		t.Fatalf("saved live=%v keep=%v", state.wechat.liveExport, state.wechat.keepDecrypted)
	}

	state.openWeChatSettings()
	state.form.checked, state.form.checked2 = false, true
	state.runSaveWeChatSettings(&state.form)
	if state.wechat.liveExport || state.wechat.keepDecrypted {
		t.Fatalf("off saved live=%v keep=%v", state.wechat.liveExport, state.wechat.keepDecrypted)
	}
}

func TestWeChatSettingsSurviveReopen(t *testing.T) {
	w := newSettingsWorld(t, newLister())
	s := w.state
	s.openWeChatSettings()
	s.form.checked, s.form.checked2 = true, true
	if msg := s.runSaveWeChatSettings(&s.form); msg != "" {
		t.Fatal(msg)
	}
	s.Close()
	reopened := w.open(t)
	if !reopened.wechat.liveExport || !reopened.wechat.keepDecrypted {
		t.Fatalf("settings after reopen: live=%v keep=%v", reopened.wechat.liveExport, reopened.wechat.keepDecrypted)
	}
}

func TestDetectWeChatSourceUsesConfiguredFilesRoot(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "wxid_first", "db_storage")
	second := filepath.Join(root, "wxid_second", "db_storage")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MOTTY_WECHAT_FILES", root)
	source, ok := detectWeChatSource()
	if !ok {
		t.Fatal("expected a detected WeChat source")
	}
	if filepath.Base(source) != "wxid_first" && filepath.Base(source) != "wxid_second" {
		t.Fatalf("unexpected source: %s", source)
	}
	if got := weChatSyncOutput(source); got != filepath.Join(source, "motty-export") {
		t.Fatalf("unexpected sync output: %s", got)
	}
}

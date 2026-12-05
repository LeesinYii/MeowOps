//go:build wxhelper

package wechat

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveExportPathRejectsEscape(t *testing.T) {
	root := t.TempDir()
	wav := filepath.Join(root, "wav")
	for _, raw := range []string{"../secret.txt", filepath.Join(root, "..", "secret.txt"), `C:\Windows\win.ini`} {
		if _, ok := resolveExportPath(wav, wav, raw); ok {
			t.Fatalf("%q escaped the export root", raw)
		}
	}
	if got, ok := resolveExportPath(wav, wav, "clip.wav"); !ok || got != filepath.Join(wav, "clip.wav") {
		t.Fatalf("inside path = %q, %v", got, ok)
	}
}

func TestImportExportDirectory(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "wechat-articles.json"), `[
		{"t":"第一篇","u":"https://mp.weixin.qq.com/s/one","a":"测试号","id":"gh_1","ts":1700000000,"s":"收藏","ct":1700000100,"d":"2023-11-15 06:13","y":"2023-11","pd":""},
		{"t":"第二篇","u":"https://mp.weixin.qq.com/s/two","a":"","id":"","ts":1600000000,"s":"浏览","ct":0,"d":"2020-09-13 20:26","y":"2020-09","pd":""}
	]`)
	writeFile(t, filepath.Join(dir, "chat-export", "测试会话.html"), `<!doctype html><html><body><script>
const D=[{"i":1,"t":1700000001,"k":"text","x":"你好","a":"对方","u":"wxid_other","me":0},
{"i":2,"t":1700000002,"k":"image","x":"[图片]","a":"我","u":"wxid_me","me":1,"e":{"w":"80","h":"60","size":"12 KB"}},
{"i":3,"t":1700000003,"k":"voice","x":"[语音]","a":"我","u":"wxid_me","me":1,"e":{"ms":3000,"asr":"语音转写"}}], M={"name":"测试会话","u":"wxid_other","n":3,"start":"","end":"","group":false,"self":"wxid_me","members":0,"me_name":"我"};
</script></body></html>`)
	writeFile(t, filepath.Join(dir, "voice", "manifest.json"), `{"count":1,"items":[{"rowid":1,"svr_id":42,"chat":"wxid_other","chat_name":"测试会话","sender":"我","self":true,"ts":1700000004,"time":"","bytes":1,"ms":3000,"silk":"a.silk","wav":"a.wav","data_index":"0"}]}`)
	writeFile(t, filepath.Join(dir, "voice", "asr.json"), `[{"svr_id":42,"text":"识别文本","lang":"zh","emotion":"NEUTRAL","event":"Speech"}]`)
	writeFile(t, filepath.Join(dir, "voice", "wav", "a.wav"), "RIFF")

	archive, err := Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	stats, err := archive.ImportDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Articles != 2 || stats.Sessions != 1 || stats.Messages != 3 || stats.Voices != 1 {
		t.Fatalf("unexpected import stats: %+v", stats)
	}
	overview, err := archive.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if overview.Articles != 2 || overview.Messages != 3 || overview.Voices != 1 || overview.Images != 1 || overview.Videos != 0 {
		t.Fatalf("unexpected overview: %+v", overview)
	}
	messages, err := archive.Messages(context.Background(), "wxid_other")
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 || messages[2].Transcript != "语音转写" {
		t.Fatalf("unexpected messages: %+v", messages)
	}
	voices, err := archive.Voices(context.Background(), "识别")
	if err != nil {
		t.Fatal(err)
	}
	if len(voices) != 1 || voices[0].SvrID != 42 || voices[0].WAVPath != "a.wav" || !voices[0].MediaLocal {
		t.Fatalf("unexpected voices: %+v", voices)
	}
	results, err := archive.Search(context.Background(), "你好")
	if err != nil {
		t.Fatal(err)
	}
	if len(results.Messages) != 1 {
		t.Fatalf("unexpected search: %+v", results)
	}
}

func TestImportIncrementalAndSwitchingExport(t *testing.T) {
	dir := t.TempDir()
	articles := filepath.Join(dir, "wechat-articles.json")
	writeFile(t, articles, `[
		{"t":"第一篇","u":"https://mp.weixin.qq.com/s/one","a":"测试号","ts":1700000000,"s":"收藏"},
		{"t":"第二篇","u":"https://mp.weixin.qq.com/s/two","a":"测试号","ts":1600000000,"s":"浏览"}
	]`)
	archive, err := Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	ctx := context.Background()
	if _, err := archive.ImportDir(ctx, dir); err != nil {
		t.Fatal(err)
	}
	again, err := archive.ImportDir(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.Articles != 2 || !hasSkip(again.Skipped, "articles unchanged") {
		t.Fatalf("second import = %+v", again)
	}
	writeFile(t, articles, `[
		{"t":"第一篇","u":"https://mp.weixin.qq.com/s/one","a":"测试号","ts":1700000000,"s":"收藏"},
		{"t":"第二篇","u":"https://mp.weixin.qq.com/s/two","a":"测试号","ts":1600000000,"s":"浏览"},
		{"t":"第三篇","u":"https://mp.weixin.qq.com/s/three","a":"测试号","ts":1500000000,"s":"推送"}
	]`)
	changed, err := archive.ImportDir(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Articles != 3 {
		t.Fatalf("changed import = %+v", changed)
	}

	other := t.TempDir()
	writeFile(t, filepath.Join(other, "wechat-articles.json"), `[
		{"t":"另一个账号","u":"https://mp.weixin.qq.com/s/other","a":"另一个号","ts":1400000000,"s":"推送"}
	]`)
	switched, err := archive.ImportDir(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if switched.Articles != 1 {
		t.Fatalf("switching export should clear old rows: %+v", switched)
	}
}

func hasSkip(skipped []string, want string) bool {
	for _, value := range skipped {
		if value == want {
			return true
		}
	}
	return false
}

func TestImportActualExport(t *testing.T) {
	dir := os.Getenv("MOTTY_WECHAT_EXPORT")
	if dir == "" {
		t.Skip("MOTTY_WECHAT_EXPORT is not set")
	}
	archive, err := Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	stats, err := archive.ImportDir(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Articles != 27729 {
		t.Fatalf("articles = %d, want 27729", stats.Articles)
	}
	if stats.Messages != 8950 || stats.Sessions != 63 {
		t.Fatalf("chat = %d messages in %d sessions", stats.Messages, stats.Sessions)
	}
	if stats.Voices != 715 {
		t.Fatalf("voices = %d, want 715", stats.Voices)
	}
	overview, err := archive.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if overview.Transcribed != 715 || overview.UnknownNames == 0 {
		t.Fatalf("overview = %+v", overview)
	}
}

func TestAnnotationsSurviveSyncDirectorySwitch(t *testing.T) {
	ctx := context.Background()
	first := t.TempDir()
	writeFile(t, filepath.Join(first, "wechat-articles.json"), `[
		{"t":"第一篇","u":"https://mp.weixin.qq.com/s/one","a":"测试号","ts":1700000000,"s":"收藏"}
	]`)
	second := t.TempDir()
	writeFile(t, filepath.Join(second, "wechat-articles.json"), `[
		{"t":"第一篇新标题","u":"https://mp.weixin.qq.com/s/one","a":"测试号","ts":1700000000,"s":"推送"}
	]`)
	archive, err := Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if _, err := archive.ImportDir(ctx, first); err != nil {
		t.Fatal(err)
	}
	articles, _, err := archive.Articles(ctx, "", "all", 10)
	if err != nil || len(articles) != 1 {
		t.Fatalf("articles = %+v, err = %v", articles, err)
	}
	tag, err := archive.CreateTag(ctx, "AI")
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.SetArticleStar(ctx, articles[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := archive.SetArticleTag(ctx, articles[0].ID, tag.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.ImportDir(ctx, second); err != nil {
		t.Fatal(err)
	}
	articles, _, err = archive.Articles(ctx, "", "all", 10)
	if err != nil || len(articles) != 1 {
		t.Fatalf("articles after switch = %+v, err = %v", articles, err)
	}
	if !articles[0].Starred || articles[0].Title != "第一篇新标题" {
		t.Fatalf("annotation or new title lost: %+v", articles[0])
	}
	tagMap, err := archive.ArticleTagMap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := tagMap[articles[0].ID]; len(got) != 1 || got[0] != "AI" {
		t.Fatalf("tags after switch = %v", got)
	}
}

func TestQuoteKeepsRunesWhole(t *testing.T) {
	if got := Quote("一二三四五", 3); got != "一二三…" {
		t.Fatalf("Quote = %q", got)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

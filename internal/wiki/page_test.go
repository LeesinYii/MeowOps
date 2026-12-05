package wiki

import (
	"strings"
	"testing"
	"time"
)

func TestPageRoundTripKeepsEveryField(t *testing.T) {
	published := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	page := Page{
		Kind:        KindConcept,
		Title:       "SILK 语音解码",
		Description: "微信语音消息的编码格式",
		Origin:      "wechat",
		URL:         "https://mp.weixin.qq.com/s/abc",
		Author:      "某人",
		Published:   published,
		Updated:     published.AddDate(0, 0, 3),
		Tags:        []string{"wechat", "audio"},
		Starred:     true,
		Sources:     []string{"wx-20260312-a1b2"},
		Aliases:     []string{"SILK", "语音编码"},
		Confidence:  ConfidenceVerified,
		Body:        "# 是什么\n\n腾讯自研语音编码。\n",
	}
	data, err := page.Format()
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	back, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if back.Kind != page.Kind || back.Title != page.Title || back.Description != page.Description {
		t.Fatalf("identity lost: %+v", back)
	}
	if back.Origin != page.Origin || back.URL != page.URL || back.Author != page.Author {
		t.Fatalf("provenance lost: %+v", back)
	}
	if !back.Published.Equal(published) {
		t.Fatalf("published = %v, want %v", back.Published, published)
	}
	if !back.Starred {
		t.Fatal("starred flag lost")
	}
	if len(back.Tags) != 2 || back.Tags[0] != "wechat" {
		t.Fatalf("tags = %v", back.Tags)
	}
	if len(back.Sources) != 1 || back.Sources[0] != "wx-20260312-a1b2" {
		t.Fatalf("sources = %v", back.Sources)
	}
	if len(back.Aliases) != 2 || back.Aliases[0] != "SILK" || back.Aliases[1] != "语音编码" {
		t.Fatalf("aliases = %v", back.Aliases)
	}
	if back.Confidence != ConfidenceVerified {
		t.Fatalf("confidence = %q", back.Confidence)
	}
	if !strings.HasPrefix(back.Body, "# 是什么") {
		t.Fatalf("body = %q", back.Body)
	}
}

func TestParseAcceptsTheLowercaseKindTheStandardUses(t *testing.T) {
	page, err := Parse([]byte("---\ntype: concept\ntitle: 小写\n---\n\n正文\n"))
	if err != nil {
		t.Fatal(err)
	}
	if page.Kind != KindConcept {
		t.Fatalf("kind = %q, want Concept", page.Kind)
	}
}

func TestFormatIsStableAcrossRuns(t *testing.T) {
	page := Page{
		Kind:  KindConcept,
		Title: "稳定",
		Tags:  []string{"b", "a"},
		Body:  "正文\n",
	}
	first, err := page.Format()
	if err != nil {
		t.Fatal(err)
	}
	second, err := page.Format()
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("format is not deterministic:\n%s\n%s", first, second)
	}
}

func TestParseFillsTitleFromFirstHeading(t *testing.T) {
	page, err := Parse([]byte("---\ntype: Concept\n---\n\n# 一个标题\n\n正文\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if page.Title != "一个标题" {
		t.Fatalf("title = %q", page.Title)
	}
}

func TestParseRejectsFileWithoutFrontmatter(t *testing.T) {
	if _, err := Parse([]byte("# 直接就是正文\n")); err == nil {
		t.Fatal("a file without frontmatter must be reported, not guessed at")
	}
}

func TestParseKeepsBodyDashes(t *testing.T) {
	body := "---\ntype: Concept\n---\n\n第一段\n\n---\n\n第二段\n"
	page, err := Parse([]byte(body))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !strings.Contains(page.Body, "第二段") {
		t.Fatalf("body cut short: %q", page.Body)
	}
}

func TestNormalizeURLMergesTheTwoWeChatForms(t *testing.T) {
	short := NormalizeURL("https://mp.weixin.qq.com/s/AbCdEf")
	long := NormalizeURL("https://mp.weixin.qq.com/s?__biz=MzA5&mid=2247&idx=1&sn=xyz&scene=21&from=timeline")
	if short == "" || long == "" {
		t.Fatalf("short = %q, long = %q", short, long)
	}
	if short == long {
		t.Fatal("the short form and the query form are different posts; they must not merge")
	}
	again := NormalizeURL("https://mp.weixin.qq.com/s?__biz=MzA5&mid=2247&idx=1&sn=xyz&chksm=deadbeef&scene=1")
	if again != long {
		t.Fatalf("tracking parameters changed the key:\n%q\n%q", again, long)
	}
}

func TestNormalizeURLDropsTrackingOnly(t *testing.T) {
	with := NormalizeURL("https://example.com/post?id=7&utm_source=x&spm=y")
	without := NormalizeURL("https://example.com/post?id=7")
	if with != without {
		t.Fatalf("tracking parameters changed the key: %q vs %q", with, without)
	}
	if NormalizeURL("https://example.com/a") == NormalizeURL("https://example.com/b") {
		t.Fatal("different paths must not merge")
	}
}

func TestSlugIsStableAndReadable(t *testing.T) {
	day := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	first := newSlug("WeChat", day, "https://mp.weixin.qq.com/s/abc")
	second := newSlug("wechat", day, "https://mp.weixin.qq.com/s/abc")
	if first != second {
		t.Fatalf("slug depends on letter case: %q vs %q", first, second)
	}
	if !strings.HasPrefix(first, "wechat-20260312-") {
		t.Fatalf("slug = %q", first)
	}
}

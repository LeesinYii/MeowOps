package wiki

import (
	"strings"
	"testing"
)

func TestSearchFindsAPageByItsAlias(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/silk.md",
		"---\ntype: Concept\ntitle: 微信语音编码\naliases: [SILK, 丝路]\n---\n\n腾讯自研的编码。\n")
	hits, err := bundle.Search("SILK", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Page.Title != "微信语音编码" {
		t.Fatalf("alias search = %+v", hits)
	}
	if hits[0].Matched != "alias" {
		t.Fatalf("matched = %q, want alias", hits[0].Matched)
	}
}

func TestSearchRanksATitleMatchAboveABodyMatch(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirSources+"/one.md",
		"---\ntype: Source\ntitle: 讲别的事情\n---\n\n这篇只是顺带提到一次 SILK 编解码，其余都在说别的。\n")
	writeFile(t, bundle, DirConcepts+"/silk.md",
		"---\ntype: Concept\ntitle: SILK 编解码\n---\n\n微信语音用的编码，先把音频压到很低的码率。\n")

	hits, err := bundle.Search("SILK 编解码", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2", len(hits))
	}
	if hits[0].Page.Title != "SILK 编解码" {
		t.Fatalf("first = %q, want the concept page", hits[0].Page.Title)
	}
	if hits[0].Score <= hits[1].Score {
		t.Fatalf("scores = %d <= %d", hits[0].Score, hits[1].Score)
	}
}

// A long Chinese query needs more than one of its pairs to match. Splitting
// into overlapping pairs is what finds text without a dictionary, but it also
// makes every page holding 知识 a candidate for 知识管理; coverage is what keeps
// the list about the question that was asked.
func TestSearchNeedsMoreThanOneWordOfALongQuery(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/planet.md",
		"---\ntype: Concept\ntitle: 知识星球运营\n---\n\n一个付费社群的做法。\n")
	writeFile(t, bundle, DirConcepts+"/second.md",
		"---\ntype: Concept\ntitle: 个人 Wiki 的维护\n---\n\n知识管理靠机器维护交叉引用，人只做裁决。\n")

	hits, err := bundle.Search("知识管理", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %d, want only the page that holds both words: %+v", len(hits), hits)
	}
	if hits[0].Page.Title != "个人 Wiki 的维护" {
		t.Fatalf("first = %q", hits[0].Page.Title)
	}
}

// A page that says the query as one run of words outranks one that says its
// words apart: the first is about it, the second only mentions it.
func TestSearchRanksTheWholeQueryAboveItsSeparateWords(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirSources+"/apart.md",
		"---\ntype: Source\ntitle: 一堆零散的记录\n---\n\n知识这条线先记着。管理那些事以后再说。\n")
	writeFile(t, bundle, DirConcepts+"/together.md",
		"---\ntype: Concept\ntitle: 知识管理的两条路线\n---\n\n机器维护和人工维护的区别。\n")

	hits, err := bundle.Search("知识管理", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d", len(hits))
	}
	if hits[0].Page.Title != "知识管理的两条路线" {
		t.Fatalf("first = %q", hits[0].Page.Title)
	}
}

func TestSearchSnippetShowsTheMatchingSentence(t *testing.T) {
	bundle := newTestBundle(t)
	body := strings.Repeat("这是背景介绍，和查询无关。", 20) + "\n\n真正讲到 ffmpeg 的地方在这里：它把视频转成 gif。\n"
	writeFile(t, bundle, DirSources+"/long.md",
		"---\ntype: Source\ntitle: 一篇长文\n---\n\n"+body)

	hits, err := bundle.Search("ffmpeg", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %d", len(hits))
	}
	if !strings.Contains(hits[0].Snippet, "ffmpeg") {
		t.Fatalf("snippet misses the query: %q", hits[0].Snippet)
	}
	if len(hits[0].Snippet) > 200 {
		t.Fatalf("snippet is %d bytes, too long for one row", len(hits[0].Snippet))
	}
}

func TestSearchReturnsNothingForAnUnrelatedQuery(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/silk.md",
		"---\ntype: Concept\ntitle: SILK 编解码\n---\n\n微信语音用的编码。\n")

	hits, err := bundle.Search("量子计算", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("hits = %v", hits)
	}
}

func TestSearchHonoursTheLimit(t *testing.T) {
	bundle := newTestBundle(t)
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, bundle, DirConcepts+"/"+name+".md",
			"---\ntype: Concept\ntitle: 同名主题 "+name+"\n---\n\n都在讲同一个主题。\n")
	}
	hits, err := bundle.Search("同一个主题", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d, want 2", len(hits))
	}
}

func TestQueryTokensSplitsLatinWordsAndChinesePairs(t *testing.T) {
	got := queryTokens("ffmpeg 转码")
	want := map[string]bool{"ffmpeg": true, "转码": true}
	if len(got) != len(want) {
		t.Fatalf("tokens = %v", got)
	}
	for _, token := range got {
		if !want[token] {
			t.Fatalf("unexpected token %q in %v", token, got)
		}
	}
	// A four-character run yields three overlapping pairs, not shingles or
	// single characters.
	if pairs := queryTokens("语义检索"); len(pairs) != 3 {
		t.Fatalf("pairs = %v, want three overlapping pairs", pairs)
	}
	if single := queryTokens("音"); len(single) != 1 || single[0] != "音" {
		t.Fatalf("single = %v", single)
	}
	if none := queryTokens("   "); len(none) != 0 {
		t.Fatalf("blank query produced %v", none)
	}
}

// Two words of a query sitting at opposite ends of one article are a
// coincidence, not a subject. The page must not be a result.
func TestSearchRejectsWordsScatteredAcrossOneArticle(t *testing.T) {
	bundle := newTestBundle(t)
	filler := strings.Repeat("这是一段与查询无关的铺垫，讲的是别的事情。", 30)
	writeFile(t, bundle, DirSources+"/scattered.md",
		"---\ntype: Source\ntitle: 一篇很长的杂记\n---\n\n"+
			"这里顺带提到知识两个字。"+filler+"\n\n中间隔了大段别的内容。\n\n"+filler+
			"最后又说到了管理岗位的事。\n")

	hits, err := bundle.Search("知识管理", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("scattered words made a result: %+v", hits)
	}
}

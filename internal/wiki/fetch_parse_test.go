package wiki

import (
	"strings"
	"testing"
)

// These are the parsing half of Fetch, tested without a network. The only test
// that used to cover this path needed a live host and was opt-in, so a change to
// the extraction went unnoticed until someone fetched a real page. A page here
// is a string, which is all Fetch itself hands the parser.

// wechatPost is the shape the first candidate exists for: a wrapper with
// navigation and footer around one article container.
const wechatPost = `<html><head>
<title>标题 &amp; 站点</title>
<meta property="og:title" content="一篇测试文章">
<meta name="author" content="作者甲">
<meta property="og:site_name" content="测试站点">
<meta property="article:published_time" content="2024-05-06T07:08:09Z">
</head><body>
<div class="side">侧边栏</div>
<div id="js_content" class="rich_media_content">
<h1>大标题</h1>
<p>第一段，含实体 &amp; &lt;尖括号&gt; 与&nbsp;空格。</p>
<script>var hostile = "不应出现";</script>
<style>.x { color: red }</style>
<h2>小节</h2>
<p>第二段 <a href="https://example.com/other">链接文字</a>。</p>
<ul><li>条目一</li><li>条目二</li></ul>
<img data-src="https://example.com/a.png" src="data:image/gif;base64,AAAA">
<blockquote>引用一句</blockquote>
</div>
<div class="footer">页脚</div>
</body></html>`

// The article's own text survives, the page's furniture does not, and the marks
// a preview cannot draw are gone: this is what a page fetched from a collection
// is supposed to turn into.
func TestArticleBodyKeepsTheArticleAndDropsThePage(t *testing.T) {
	body := articleBody(wechatPost)
	if strings.TrimSpace(body) == "" {
		t.Fatal("an article page produced no body")
	}
	for _, want := range []string{
		"# 大标题",
		"第一段，含实体 & <尖括号> 与 空格。",
		"## 小节",
		"第二段 链接文字。",
		"- 条目一",
		"- 条目二",
		"![](https://example.com/a.png)",
		"> 引用一句",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body is missing %q:\n%s", want, body)
		}
	}
	// Everything below is around the article, not in it, or is a mark a text
	// preview has no way to honour.
	for _, unwanted := range []string{
		"侧边栏", "页脚", "hostile", "不应出现", "color: red",
		"<p>", "<div", "base64",
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("body still carries %q:\n%s", unwanted, body)
		}
	}
}

// Not every host marks its wrapper with an attribute: the plain <article>
// element is the last candidate, and it has to work as well as the others.
func TestArticleBodyFallsBackToAnArticleElement(t *testing.T) {
	page := `<html><body><nav>导航</nav><article><p>正文在这里。</p><p>第二段。</p></article></body></html>`
	body := articleBody(page)
	if !strings.Contains(body, "正文在这里。") || !strings.Contains(body, "第二段。") {
		t.Fatalf("an <article> body was not read: %q", body)
	}
	if strings.Contains(body, "导航") {
		t.Fatalf("the navigation came along: %q", body)
	}
}

// A page with no article container yields nothing rather than the whole
// document: taking everything would file a menu and a cookie banner as material.
func TestArticleBodyIgnoresAPageWithNoArticle(t *testing.T) {
	cases := map[string]string{
		"empty":          "",
		"no container":   `<html><body><p>只是一段话</p></body></html>`,
		"unterminated":   `<html><body><div id="js_content"><p>文字没有结束`,
		"marker only":    `id="js_content"`,
		"nothing at all": "\n\n\n",
	}
	for name, page := range cases {
		if body := articleBody(page); strings.TrimSpace(body) != "" {
			t.Errorf("%s: articleBody returned %q, want nothing", name, body)
		}
	}
}

// A long article is kept whole. The cap that exists is on what Fetch reads off
// the wire, not on what the parser hands back: a body silently cut short would
// look like a page that ends mid-sentence.
func TestArticleBodyKeepsALongBodyWhole(t *testing.T) {
	paragraph := strings.Repeat("长文本", 20000)
	page := `<div id="js_content"><p>` + paragraph + `结尾标记</p></div>`
	body := articleBody(page)
	if !strings.Contains(body, "结尾标记") {
		t.Fatal("the end of a long body was dropped")
	}
	if len(body) < len(paragraph) {
		t.Fatalf("body is %d bytes, shorter than the %d it was given", len(body), len(paragraph))
	}
	if strings.Contains(body, "\n\n\n") {
		t.Fatal("a long body kept runs of blank lines")
	}
}

// A title has three sources, in order: the social card, the <title> element, and
// the first heading of the body. Each has to be read from the tag that carries it.
func TestArticleTitleComesFromTheTagThatCarriesIt(t *testing.T) {
	if title := metaProperty(wechatPost, "og:title"); title != "一篇测试文章" {
		t.Errorf("og:title = %q", title)
	}
	if author := metaContent(wechatPost, "author"); author != "作者甲" {
		t.Errorf("author = %q", author)
	}
	if site := metaProperty(wechatPost, "og:site_name"); site != "测试站点" {
		t.Errorf("og:site_name = %q", site)
	}
	if at := parsePublished(metaProperty(wechatPost, "article:published_time")); at.IsZero() {
		t.Error("the published time was not parsed")
	}
	if title := firstTagText(wechatPost, "title"); title != "标题 & 站点" {
		t.Errorf("<title> = %q", title)
	}
	// A missing tag is an empty answer, not the whole page.
	if title := metaProperty(wechatPost, "og:does_not_exist"); title != "" {
		t.Errorf("a missing meta tag returned %q", title)
	}
	if title := titleFromBody("# 正文里的标题\n\n正文\n"); title != "正文里的标题" {
		t.Errorf("title from body = %q", title)
	}
}

// The entities an article body actually contains are decoded on both paths: in
// the text and in an attribute, which is where an image address carries its
// ampersands.
func TestEntitiesAreDecodedInTextAndAttributes(t *testing.T) {
	page := `<div id="js_content"><p>A &amp; B &lt;C&gt; &quot;D&quot; &#39;E&#39; &mdash; F &hellip;</p>` +
		`<img src="https://example.com/a.png?x=1&amp;y=2"></div>`
	body := articleBody(page)
	for _, want := range []string{`A & B <C> "D" 'E' — F …`, "https://example.com/a.png?x=1&y=2"} {
		if !strings.Contains(body, want) {
			t.Errorf("body is missing %q:\n%s", want, body)
		}
	}
}

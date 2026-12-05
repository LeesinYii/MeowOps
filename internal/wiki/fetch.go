package wiki

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Fetched is what a page fetch recovered.
type Fetched struct {
	URL         string
	Title       string
	Author      string
	Account     string
	PublishedAt time.Time
	// Body is the article as Markdown text, without the navigation, the ad slots
	// or the inline styling the page carried.
	Body string
}

// ErrNoBody says the page was reachable but carried no article text: a consent
// wall, a removed post, or a page whose content is rendered by script.
var ErrNoBody = errors.New("wiki: page has no article body")

// FetchOptions tunes one fetch.
type FetchOptions struct {
	// UserAgent is sent with the request. An empty value uses a desktop browser's,
	// because several article hosts answer a bare Go client with a challenge page.
	UserAgent string
	// Timeout bounds the whole request. The zero value means 20 seconds.
	Timeout time.Duration
	// AllowedHosts limits every hop of the fetch, redirects included, to these
	// hosts. An entry may be a hostname or a host with a port; both are matched
	// without case. Empty means any public host, still refusing loopback and
	// link-local addresses. Callers that fetch a known set of sites can name
	// them here, and tests use it to reach a local server.
	AllowedHosts []string
}

// maxRedirects bounds a redirect chain. Without it a URL from a collection can
// keep returning new addresses and keep the reader's machine busy indefinitely.
const maxRedirects = 5

const defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

// fetchClient builds the client used for one fetch. The URL we start from came
// out of a WeChat collection; following wherever it points with the default
// client would let that URL turn into a request to a service on the reader's
// own machine. Every hop is checked before it is followed, and the dial itself
// refuses a private address a hostname resolved to — checking only the URL's
// text would miss a public-looking hostname that resolves to 192.168.0.1.
//
// The allow-list is the one exemption: callers that named hosts are asking for
// exactly those hosts, and tests use it to reach a local server. Proxy settings
// are not used here because a local proxy would be the very local address this
// check exists to refuse.
func fetchClient(allowed []string) *http.Client {
	dialer := &net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if len(allowed) == 0 {
				if host, _, err := net.SplitHostPort(address); err == nil {
					if ip := net.ParseIP(host); ip != nil && blockedFetchIP(ip) {
						return nil, fmt.Errorf("wiki: fetch: address %q is not allowed", host)
					}
				}
			}
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			if len(allowed) == 0 {
				if remote, ok := conn.RemoteAddr().(*net.TCPAddr); ok && blockedFetchIP(remote.IP) {
					conn.Close()
					return nil, fmt.Errorf("wiki: fetch: address %q is not allowed", remote.IP)
				}
			}
			return conn, nil
		},
		TLSHandshakeTimeout: 15 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("wiki: fetch: too many redirects")
			}
			return checkFetchTarget(req.URL, allowed)
		},
	}
}

// blockedFetchIP is the one definition of an address a public article fetch
// must not reach: loopback, private, link-local and unspecified. It is used on
// the URL's literal host and again on the address the socket actually connected
// to, so DNS rebinding cannot turn a public hostname into a local service.
func blockedFetchIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

// checkFetchTarget refuses a URL that must not be reached: anything but
// HTTP(S), a loopback or link-local address, and — when the caller named a
// set — a host outside that set. The allow-list is matched against both the
// host with its port and the bare hostname, so "example.com" covers the usual
// "https://example.com/..." while "127.0.0.1:8080" can name one local server.
func checkFetchTarget(target *url.URL, allowed []string) error {
	if target == nil {
		return errors.New("wiki: fetch: no target url")
	}
	if scheme := strings.ToLower(target.Scheme); scheme != "http" && scheme != "https" {
		return fmt.Errorf("wiki: fetch: scheme %q is not allowed", target.Scheme)
	}
	host := strings.ToLower(target.Hostname())
	if host == "" {
		return errors.New("wiki: fetch: empty host")
	}
	if len(allowed) > 0 {
		withPort := strings.ToLower(target.Host)
		for _, name := range allowed {
			name = strings.ToLower(strings.TrimSpace(name))
			if name == host || name == withPort {
				return nil
			}
		}
		return fmt.Errorf("wiki: fetch: host %q is not allowed", target.Host)
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("wiki: fetch: host %q is not allowed", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if blockedFetchIP(ip) {
			return fmt.Errorf("wiki: fetch: host %q is not allowed", host)
		}
	}
	return nil
}

// Fetch reads an article's text from its public page.
//
// This is the one place the package reaches the network, and it is optional: a
// bundle is fully usable from pages that arrived by other means. It exists
// because a link alone is not material — a page whose body is just a URL teaches
// nothing — and most of what the bundle takes in arrives as a link.
func Fetch(ctx context.Context, rawURL string, options FetchOptions) (Fetched, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return Fetched{}, errors.New("wiki: empty url")
	}
	timeout := options.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	agent := strings.TrimSpace(options.UserAgent)
	if agent == "" {
		agent = defaultUserAgent
	}
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Fetched{}, fmt.Errorf("wiki: build request: %w", err)
	}
	request.Header.Set("User-Agent", agent)
	request.Header.Set("Accept", "text/html,application/xhtml+xml")
	request.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	// The first address is checked too: a scheme or host the caller will not
	// accept must not be fetched even once.
	if err := checkFetchTarget(request.URL, options.AllowedHosts); err != nil {
		return Fetched{}, err
	}
	response, err := fetchClient(options.AllowedHosts).Do(request)
	if err != nil {
		return Fetched{}, fmt.Errorf("wiki: fetch: %w", err)
	}
	defer response.Body.Close()
	// The address the response came from is the last hop. Check it as well as
	// each redirect, so a final URL that breaks the rule is not read.
	if err := checkFetchTarget(response.Request.URL, options.AllowedHosts); err != nil {
		return Fetched{}, err
	}
	if response.StatusCode != http.StatusOK {
		return Fetched{}, fmt.Errorf("wiki: fetch: status %d", response.StatusCode)
	}
	// Article pages carry megabytes of inline style; the text is a small part of
	// it. The cap keeps one hostile page from exhausting memory.
	raw, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return Fetched{}, fmt.Errorf("wiki: read body: %w", err)
	}
	page := string(raw)

	result := Fetched{URL: rawURL}
	if strings.Contains(page, "环境异常") && !strings.Contains(page, "js_content") {
		return Fetched{}, fmt.Errorf("wiki: fetch: the host returned a challenge page")
	}
	if title := metaContent(page, "og:title"); title != "" {
		result.Title = title
	} else if title := firstTagText(page, "title"); title != "" {
		result.Title = title
	}
	result.Author = metaContent(page, "author")
	result.Account = metaProperty(page, "og:article:author")
	// og:* tags are written with property=, which is what metaProperty reads. A
	// page that names only its site had no fallback while this looked at name=,
	// so the account was lost on exactly the pages that carry nothing else.
	if account := metaProperty(page, "og:site_name"); result.Account == "" && account != "" {
		result.Account = account
	}
	result.PublishedAt = parsePublished(metaProperty(page, "article:published_time"))

	body := articleBody(page)
	if strings.TrimSpace(body) == "" {
		return result, ErrNoBody
	}
	result.Body = body
	if result.Title == "" {
		result.Title = titleFromBody(body)
	}
	return result, nil
}

// articleBody finds the article's own container and converts it.
//
// The candidates are in the order a WeChat post, a generic blog template and a
// news site tend to use them. The first one that yields text wins, so a page
// with several matching wrappers does not end up with its sidebars glued on.
func articleBody(page string) string {
	candidates := []struct{ marker, end string }{
		{`id="js_content"`, "div"},
		{`class="rich_media_content`, "div"},
		{`itemprop="articleBody"`, "div"},
		{`class="article-content`, "div"},
		{`class="post-content`, "div"},
	}
	for _, candidate := range candidates {
		if block := extractContainer(page, candidate.marker, candidate.end); block != "" {
			if text := htmlToMarkdown(block); strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if block := extractContainer(page, "<article", "article"); block != "" {
		if text := htmlToMarkdown(block); strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

// extractContainer returns the element that holds marker, matching nested tags
// of the same name so the outer wrapper is what comes back. A page is not
// guaranteed to be well formed, so an unterminated element yields nothing rather
// than the rest of the document.
func extractContainer(page, marker, tag string) string {
	at := strings.Index(page, marker)
	if at < 0 {
		return ""
	}
	open := strings.LastIndex(page[:at], "<"+tag)
	if open < 0 && strings.HasPrefix(page[at:], "<"+tag) {
		// The marker is the opening tag itself — the candidates list uses an
		// attribute fragment for most hosts and a bare "<article" for the rest —
		// so the search before it cannot find the tag it is looking at.
		open = at
	}
	if open < 0 {
		return ""
	}
	if !tagBoundary(page, open+1+len(tag)) {
		return ""
	}
	openTag := "<" + tag
	closeTag := "</" + tag + ">"
	depth := 0
	cursor := open
	for cursor < len(page) {
		nextOpen := indexTag(page, openTag, cursor)
		nextClose := strings.Index(page[cursor:], closeTag)
		if nextClose < 0 {
			return ""
		}
		nextClose += cursor
		if nextOpen >= 0 && nextOpen < nextClose {
			depth++
			cursor = nextOpen + len(openTag)
			continue
		}
		depth--
		cursor = nextClose + len(closeTag)
		if depth == 0 {
			return page[open:cursor]
		}
	}
	return ""
}

// indexTag finds the next opening tag of this name at or after from, skipping a
// longer name that merely starts the same way ("<div" inside "<divider").
func indexTag(page, tag string, from int) int {
	cursor := from
	for {
		at := strings.Index(page[cursor:], tag)
		if at < 0 {
			return -1
		}
		at += cursor
		if tagBoundary(page, at+len(tag)) {
			return at
		}
		cursor = at + len(tag)
	}
}

func tagBoundary(page string, at int) bool {
	if at >= len(page) {
		return true
	}
	switch page[at] {
	case ' ', '\t', '\n', '\r', '>', '/':
		return true
	}
	return false
}

// blockTags are the elements that start a new line of text.
var blockTags = map[string]bool{
	"p": true, "div": true, "section": true, "article": true, "br": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"li": true, "tr": true, "blockquote": true, "pre": true, "figure": true,
}

// headingTags turn into Markdown headings; the level comes from the tag.
var headingTags = map[string]int{"h1": 1, "h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}

// htmlToMarkdown turns a container of HTML into the plain Markdown the bundle
// keeps. It is deliberately small: the pages this reads are article bodies, so
// the tags that matter are paragraphs, headings, lists, images and line breaks.
// Anything else is unwrapped, which keeps its text and drops its styling.
func htmlToMarkdown(html string) string {
	var out strings.Builder
	out.Grow(len(html) / 4)
	var pending strings.Builder

	flush := func(prefix string) {
		text := strings.TrimSpace(collapseSpaces(unescapeEntities(pending.String())))
		pending.Reset()
		if text == "" || text == " " {
			return
		}
		out.WriteString(prefix)
		out.WriteString(text)
		out.WriteString("\n\n")
	}

	cursor := 0
	for cursor < len(html) {
		open := strings.IndexByte(html[cursor:], '<')
		if open < 0 {
			pending.WriteString(html[cursor:])
			break
		}
		open += cursor
		pending.WriteString(html[cursor:open])
		close := strings.IndexByte(html[open:], '>')
		if close < 0 {
			break
		}
		close += open
		raw := html[open : close+1]
		cursor = close + 1

		name, closing, selfClosing := parseTag(raw)
		if name == "" {
			continue
		}
		if name == "script" || name == "style" {
			if !closing {
				if end := strings.Index(strings.ToLower(html[cursor:]), "</"+name); end >= 0 {
					cursor += end
				}
			}
			continue
		}
		if name == "img" && !closing {
			flush("")
			if src := attrValue(raw, "data-src"); src != "" {
				out.WriteString("![](" + src + ")\n\n")
			} else if src := attrValue(raw, "src"); src != "" && !strings.HasPrefix(src, "data:") {
				out.WriteString("![](" + src + ")\n\n")
			}
			continue
		}
		if name == "br" || selfClosing && blockTags[name] {
			flush("")
			continue
		}
		if level, ok := headingTags[name]; ok {
			if closing {
				flush(strings.Repeat("#", level) + " ")
			} else {
				flush("")
			}
			continue
		}
		switch name {
		case "li":
			if closing {
				flush("- ")
			} else {
				flush("")
			}
		case "blockquote":
			if closing {
				flush("> ")
			} else {
				flush("")
			}
		default:
			if blockTags[name] {
				flush("")
			}
		}
	}
	flush("")

	text := out.String()
	text = blankRuns.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text) + "\n"
}

// parseTag names a tag and says whether it closes and whether it closes itself.
func parseTag(raw string) (name string, closing, selfClosing bool) {
	body := strings.TrimSuffix(strings.TrimPrefix(raw, "<"), ">")
	if strings.HasPrefix(body, "/") {
		closing = true
		body = body[1:]
	}
	if strings.HasSuffix(body, "/") {
		selfClosing = true
		body = strings.TrimSuffix(body, "/")
	}
	end := strings.IndexAny(body, " \t\n\r")
	if end >= 0 {
		body = body[:end]
	}
	name = strings.ToLower(strings.TrimSpace(body))
	if strings.HasPrefix(name, "!") || strings.HasPrefix(name, "?") {
		return "", closing, selfClosing
	}
	return name, closing, selfClosing
}

// attrValue reads one attribute from a raw tag.
func attrValue(raw, name string) string {
	needle := name + "="
	at := strings.Index(strings.ToLower(raw), needle)
	if at < 0 {
		return ""
	}
	rest := raw[at+len(needle):]
	if rest == "" {
		return ""
	}
	quote := rest[0]
	if quote != '"' && quote != '\'' {
		end := strings.IndexAny(rest, " \t\n\r>")
		if end < 0 {
			return strings.TrimSpace(rest)
		}
		return strings.TrimSpace(rest[:end])
	}
	rest = rest[1:]
	if end := strings.IndexByte(rest, quote); end >= 0 {
		return unescapeEntities(rest[:end])
	}
	return ""
}

// metaContent reads a meta tag's content by its name attribute.
func metaContent(page, name string) string {
	return metaBy(page, "name", name)
}

// metaProperty reads a meta tag's content by its property attribute.
func metaProperty(page, property string) string {
	return metaBy(page, "property", property)
}

func metaBy(page, attribute, value string) string {
	lower := strings.ToLower(page)
	needle := attribute + `="` + strings.ToLower(value) + `"`
	at := strings.Index(lower, needle)
	if at < 0 {
		return ""
	}
	start := strings.LastIndex(lower[:at], "<meta")
	if start < 0 {
		return ""
	}
	end := strings.IndexByte(lower[start:], '>')
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(attrValue(page[start:start+end+1], "content"))
}

// firstTagText returns the text of the first element with this name.
func firstTagText(page, tag string) string {
	open := strings.Index(strings.ToLower(page), "<"+tag)
	if open < 0 {
		return ""
	}
	start := strings.IndexByte(page[open:], '>')
	if start < 0 {
		return ""
	}
	start += open + 1
	end := strings.Index(strings.ToLower(page[start:]), "</"+tag)
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(unescapeEntities(page[start : start+end]))
}

var (
	whitespaceRun = regexp.MustCompile(`[ \t\x{00A0}]+`)
	blankRuns     = regexp.MustCompile(`\n{3,}`)
)

func collapseSpaces(text string) string {
	text = whitespaceRun.ReplaceAllString(text, " ")
	return text
}

// unescapeEntities decodes the entities an article body actually contains. A
// full HTML entity table is not worth carrying for five names and a numeric
// form.
func unescapeEntities(text string) string {
	replacer := strings.NewReplacer(
		"&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">",
		"&quot;", `"`, "&#39;", "'", "&apos;", "'", "&mdash;", "—",
		"&ndash;", "–", "&hellip;", "…", "&ldquo;", "“", "&rdquo;", "”",
		"&lsquo;", "‘", "&rsquo;", "’", "&middot;", "·",
	)
	return replacer.Replace(text)
}

func parsePublished(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02", "2006/01/02"} {
		if when, err := time.Parse(layout, value); err == nil {
			return when
		}
	}
	return time.Time{}
}

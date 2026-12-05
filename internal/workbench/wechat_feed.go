//go:build wxhelper

package workbench

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"motty/internal/wechat"
	"motty/internal/wiki"
)

const (
	// wikiPullLimit is how many articles one pass queues. A bundle is built up
	// over several passes rather than in one: fetching tens of thousands of pages
	// in one go takes hours, and the host answers a burst of requests with a
	// challenge page.
	wikiPullLimit = 120
	// wikiPullWorkers is how many pages one pass fetches at once.
	wikiPullWorkers = 3
	// The archive is a WeChat archive, so the only hosts a material fetch should
	// reach are its article hosts. An archived URL can point anywhere; without
	// this list a hostile archive row could turn the fetch into a request to an
	// unrelated service.
	wikiArticleHost = "mp.weixin.qq.com"
	wikiShortHost   = "weixin.qq.com"
)

// wikiCanPull says this build can take material out of the WeChat archive.
func (state *State) wikiCanPull() bool { return true }

// pullWikiSources queues the newest collected articles into the bundle's inbox,
// fetching each article's text.
//
// The pass runs off the window thread and reports over a channel: fetching a
// hundred pages takes minutes, and a paint that waited for it would freeze the
// window.
func (state *State) pullWikiSources() {
	view := &state.wiki
	if view.busy {
		return
	}
	state.ensureWikiLoaded()
	bundle := view.bundle
	if bundle == nil {
		return
	}
	archive := state.wechat.archive
	if archive == nil {
		state.setWikiStatus(state.wikiText(
			"Open the WeChat assistant page once so its archive is loaded.",
			"先打开一次微信助手页，让档案加载起来。"), wikiToneWarning)
		return
	}
	view.busy = true
	state.setWikiStatus(
		state.wikiText("Pulling material from WeChat…", "正在从微信取素材…"), wikiToneInfo)
	results := make(chan wikiPullResult, 1)
	view.pull = results
	invalidate := state.options.Invalidate
	go func() {
		result := deliverWeChatMaterial(archive, bundle, wikiPullLimit)
		if result.err == nil {
			// Finish the pass here, off the window thread: taking deliveries in
			// writes and removes one file each, and rebuilding scans the whole
			// bundle. Both would stall a paint for seconds.
			report, err := bundle.Ingest(wiki.IngestOptions{})
			if err != nil {
				result.err = err
			} else {
				result.taken = len(report.Taken)
				if _, err := bundle.RebuildIndex(); err != nil {
					result.err = err
				}
			}
		}
		results <- result
		// The pass ran off the window thread, so nothing else will paint the
		// result in: ask for the repaint that does.
		if invalidate != nil {
			invalidate()
		}
	}()
	state.wakeWiki()
}

// deliverWeChatMaterial reads the newest collected articles, fetches what it can
// and writes them into the inbox. An article whose page cannot be read is still
// delivered: its title, account and link are worth keeping, and a later pass can
// fill the body in.
func deliverWeChatMaterial(archive *wechat.Archive, bundle *wiki.Bundle, limit int) wikiPullResult {
	var result wikiPullResult
	ctx := context.Background()
	articles, _, err := archive.Articles(ctx, "", "收藏", limit)
	if err != nil {
		result.err = err
		return result
	}
	known, err := bundle.SourceIndex()
	if err != nil {
		result.err = err
		return result
	}

	pending := make([]wechat.Article, 0, len(articles))
	for _, article := range articles {
		key := wiki.NormalizeURL(article.URL)
		if key == "" {
			key = "title:" + strings.ToLower(strings.TrimSpace(article.Title))
		}
		if _, ok := known[key]; ok {
			result.skipped++
			continue
		}
		known[key] = ""
		pending = append(pending, article)
	}

	type fetched struct {
		index int
		page  wiki.Page
		ok    bool
	}
	work := make(chan int)
	done := make(chan fetched, len(pending))
	var group sync.WaitGroup
	for worker := 0; worker < wikiPullWorkers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range work {
				article := pending[index]
				page := wikiPageForArticle(article)
				page.Body = wikiArticlePlaceholder(article)
				// Each fetch is bounded, so one slow page cannot hold the pass.
				fetchCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
				got, fetchErr := wiki.Fetch(fetchCtx, article.URL, wiki.FetchOptions{
					AllowedHosts: []string{wikiArticleHost, wikiShortHost},
				})
				cancel()
				if fetchErr == nil && strings.TrimSpace(got.Body) != "" {
					page.Body = got.Body
					if page.Title == "" {
						page.Title = got.Title
					}
					done <- fetched{index: index, page: page, ok: true}
					continue
				}
				done <- fetched{index: index, page: page}
			}
		}()
	}
	go func() {
		for index := range pending {
			work <- index
		}
		close(work)
		group.Wait()
		close(done)
	}()

	for item := range done {
		if _, err := bundle.Deliver(item.page); err != nil {
			result.failed++
			continue
		}
		result.delivered++
		if item.ok {
			result.fetched++
		}
	}
	return result
}

// wikiPageForArticle turns an archived article into the page the bundle keeps of
// it. The article is material, so the page is a source page whatever it taught.
func wikiPageForArticle(article wechat.Article) wiki.Page {
	page := wiki.Page{
		Kind:    wiki.KindSource,
		Title:   strings.TrimSpace(article.Title),
		Origin:  "wechat",
		URL:     strings.TrimSpace(article.URL),
		Author:  strings.TrimSpace(article.Account),
		Tags:    article.Tags,
		Starred: article.Starred,
	}
	if article.TS > 0 {
		page.Published = time.Unix(article.TS, 0)
	} else if article.CollectedTS > 0 {
		page.Published = time.Unix(article.CollectedTS, 0)
	}
	page.Updated = time.Now()
	return page
}

// wikiArticlePlaceholder is the body of a source page whose text could not be
// fetched. It says so plainly rather than leaving an empty page: an empty page
// looks like a page whose text was lost.
func wikiArticlePlaceholder(article wechat.Article) string {
	var buf strings.Builder
	buf.WriteString("（正文未抓取。可能是页面需要验证，或原文已删除。）\n\n")
	fmt.Fprintf(&buf, "原文：%s\n", article.URL)
	if article.Account != "" {
		fmt.Fprintf(&buf, "公众号：%s\n", article.Account)
	}
	return buf.String()
}

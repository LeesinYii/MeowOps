package wiki

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// serverHost is the host:port of an httptest server. The allow-list takes it as
// a parameter so a test can reach a local server without the fetch code ever
// treating loopback as allowed on its own.
func serverHost(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Host
}

// A redirect is part of the request: a URL from a collection must not be able
// to turn into a fetch of a host the caller did not allow.
func TestFetchRefusesARedirectOutsideTheAllowedHosts(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><body>not reached</body></html>"))
	}))
	defer target.Close()

	start := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/article", http.StatusFound)
	}))
	defer start.Close()

	_, err := Fetch(context.Background(), start.URL+"/start", FetchOptions{
		AllowedHosts: []string{serverHost(t, start.URL)},
	})
	if err == nil {
		t.Fatal("a redirect to a host outside the allow-list was followed")
	}
	if !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// The same hop is followed when the target is on the list. Without this half,
// the test above could pass by refusing every redirect.
func TestFetchFollowsAnAllowedRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><body><div id="js_content"><p>一段足够长的正文内容，用来确认抓取真的读到了目标页面。</p></div></body></html>`))
	}))
	defer target.Close()

	start := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/article", http.StatusFound)
	}))
	defer start.Close()

	got, err := Fetch(context.Background(), start.URL+"/start", FetchOptions{
		AllowedHosts: []string{serverHost(t, start.URL), serverHost(t, target.URL)},
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !strings.Contains(got.Body, "一段足够长的正文内容") {
		t.Fatalf("body = %q", got.Body)
	}
}

func TestFetchRefusesAPrivateAddressByDefault(t *testing.T) {
	target, err := url.Parse("http://192.168.1.10/article")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkFetchTarget(target, nil); err == nil {
		t.Fatal("a private address was accepted with no allow-list")
	}
}

// With no allow-list the default policy still refuses a loopback host: a URL
// from a collection is not a licence to fetch from the reader's own machine.
func TestFetchRefusesALoopbackByDefault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not reached"))
	}))
	defer server.Close()
	if _, err := Fetch(context.Background(), server.URL, FetchOptions{}); err == nil {
		t.Fatal("a loopback host was fetched with no allow-list")
	}
}

// A page whose only attribution is its site name has to yield an account. Open
// Graph tags are written with property=, and reading one of them from name=
// silently found nothing, so the fallback never fired on a real page.
func TestFetchReadsTheSiteNameFromThePropertyAttribute(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head>` +
			`<meta property="og:title" content="只有站点名的文章">` +
			`<meta property="og:site_name" content="测试站点">` +
			`</head><body><div id="js_content"><p>正文，够长到被抓取接受。</p></div></body></html>`))
	}))
	defer server.Close()

	got, err := Fetch(context.Background(), server.URL+"/article", FetchOptions{
		AllowedHosts: []string{serverHost(t, server.URL)},
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if got.Author != "" {
		t.Fatalf("author = %q, want the empty name= answer", got.Author)
	}
	if got.Account != "测试站点" {
		t.Fatalf("account = %q, want the og:site_name fallback", got.Account)
	}
}

package wiki

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestFetchLiveArticle reads a real article. It is skipped unless WIKI_LIVE is
// set, because it reaches the network and the result depends on what the host
// serves today.
//
//	WIKI_LIVE=1 go test ./internal/wiki/ -run TestFetchLiveArticle -v
func TestFetchLiveArticle(t *testing.T) {
	if os.Getenv("WIKI_LIVE") == "" {
		t.Skip("set WIKI_LIVE=1 to fetch a real article")
	}
	target := os.Getenv("WIKI_LIVE_URL")
	if target == "" {
		t.Fatal("set WIKI_LIVE_URL to the article to fetch")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	got, err := Fetch(ctx, target, FetchOptions{})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(got.Body) < 200 {
		t.Fatalf("body is only %d bytes:\n%s", len(got.Body), got.Body)
	}
	if strings.Contains(got.Body, "<div") || strings.Contains(got.Body, "<span") {
		t.Fatalf("markup survived the conversion:\n%s", head(got.Body, 500))
	}
	t.Logf("title: %s", got.Title)
	t.Logf("account: %s", got.Account)
	t.Logf("published: %s", got.PublishedAt.Format(dateLayout))
	t.Logf("body: %d bytes, %d paragraphs", len(got.Body), strings.Count(got.Body, "\n\n"))
	if out := os.Getenv("WIKI_LIVE_OUT"); out != "" {
		text := "# " + got.Title + "\n\n" + got.Body
		if err := os.WriteFile(out, []byte(text), 0o644); err != nil {
			t.Fatalf("write %s: %v", out, err)
		}
		t.Logf("wrote %s", out)
	}
}

func head(text string, n int) string {
	if len(text) <= n {
		return text
	}
	return text[:n] + "…"
}

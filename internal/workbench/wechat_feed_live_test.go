//go:build wxhelper

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"motty/internal/wechat"
	"motty/internal/wiki"
)

// TestDeliverFromRealArchive runs one delivery pass over the archive this machine
// holds and takes the result into a temporary bundle. It is skipped unless
// WIKI_LIVE is set: it reads the user's archive and reaches the network.
//
//	WIKI_LIVE=1 go test -tags wxhelper ./internal/workbench/ -run TestDeliverFromRealArchive -v
func TestDeliverFromRealArchive(t *testing.T) {
	if os.Getenv("WIKI_LIVE") == "" {
		t.Skip("set WIKI_LIVE=1 to deliver from the real archive")
	}
	archivePath := os.Getenv("WIKI_LIVE_ARCHIVE")
	if archivePath == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			t.Fatalf("config dir: %v", err)
		}
		archivePath = filepath.Join(config, "motty", "wechat", "archive.db")
	}
	archive, err := wechat.Open(archivePath)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	defer archive.Close()

	bundle, err := wiki.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}

	count := 5
	if raw := os.Getenv("WIKI_LIVE_COUNT"); raw != "" {
		if parsed, err := parseSmallInt(raw); err == nil && parsed > 0 {
			count = parsed
		}
	}
	result := deliverWeChatMaterial(archive, bundle, count)
	if result.err != nil {
		t.Fatalf("deliver: %v", result.err)
	}
	t.Logf("delivered %d, fetched %d, skipped %d, failed %d",
		result.delivered, result.fetched, result.skipped, result.failed)
	if result.delivered == 0 {
		t.Fatal("nothing was delivered")
	}
	if bundle.InboxCount() != result.delivered {
		t.Fatalf("inbox holds %d, delivered %d", bundle.InboxCount(), result.delivered)
	}

	report, err := bundle.Ingest(wiki.IngestOptions{})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if len(report.Taken) != result.delivered {
		t.Fatalf("taken %d of %d", len(report.Taken), result.delivered)
	}
	if _, err := bundle.RebuildIndex(); err != nil {
		t.Fatalf("index: %v", err)
	}
	stats, err := bundle.Stats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	t.Logf("bundle: %s", stats.Describe())
	t.Logf("root: %s", bundle.Root())

	if out := os.Getenv("WIKI_LIVE_OUT"); out != "" {
		if err := copyTree(bundle.Root(), out); err != nil {
			t.Fatalf("copy out: %v", err)
		}
		t.Logf("copied bundle to %s", out)
	}
}

func parseSmallInt(raw string) (int, error) {
	value := 0
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, os.ErrInvalid
		}
		value = value*10 + int(r-'0')
	}
	return value, nil
}

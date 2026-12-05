package wikiloop

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A round record that cannot be parsed used to look exactly like "no round has
// run": the window said nothing, the file stayed where it was, and the only
// evidence of what went wrong sat in .wiki/rounds waiting to be overwritten.
// It is now moved aside, and the answer is still "no round" — a half-read
// report would be worse than an older one.
func TestACorruptRoundRecordIsKeptAside(t *testing.T) {
	bundle, _ := loopBundle(t, 0)
	dir := roundDir(bundle)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("make the rounds directory: %v", err)
	}
	if err := (Report{Round: 6, Started: time.Now()}).save(bundle); err != nil {
		t.Fatalf("save the good round: %v", err)
	}
	path := filepath.Join(dir, "0007.json")
	if err := os.WriteFile(path, []byte(`{"round": 7, "sources": [`), 0o644); err != nil {
		t.Fatalf("write the broken record: %v", err)
	}

	if _, ok := LastRound(bundle); ok {
		t.Fatal("a record that cannot be parsed was reported as the last round")
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("the unreadable record was not kept aside: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the unreadable record is still in the place a round is read from: %v", err)
	}
	// With the broken file out of the way the record before it is readable
	// again: one corrupt file must not hide every round that came before it.
	last, ok := LastRound(bundle)
	if !ok || last.Round != 6 {
		t.Fatalf("last round after setting the broken one aside = %+v (found %v), want round 6", last, ok)
	}
	// A file kept aside is not a round: the number it named is free again.
	if got := nextRound(bundle); got != 7 {
		t.Fatalf("next round = %d, want the number the broken record freed", got)
	}

	if err := (Report{Round: 7, Started: time.Now()}).save(bundle); err != nil {
		t.Fatalf("save the next round: %v", err)
	}
	if last, ok := LastRound(bundle); !ok || last.Round != 7 {
		t.Fatalf("last round = %+v (found %v), want round 7", last, ok)
	}
	// The report is written through a temporary file, so nothing else is left
	// in the directory a reader would have to explain.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("a temporary file was left behind: %s", entry.Name())
		}
	}
}

// The extraction cache has the same two problems as the round report: a write
// cut in half loses every extraction it held, and a file that cannot be parsed
// was thrown away without a trace. Both are fixed in one place.
func TestACorruptExtractionCacheIsKeptAside(t *testing.T) {
	bundle, _ := loopBundle(t, 0)
	path := cachePath(bundle)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("make the metadata directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"sources/a.md": {"sha256":`), 0o644); err != nil {
		t.Fatalf("write the broken cache: %v", err)
	}

	if cache := loadCache(bundle); len(cache) != 0 {
		t.Fatalf("a cache that cannot be parsed still produced %d entries", len(cache))
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("the unreadable cache was not kept aside: %v", err)
	}

	saveCache(bundle, extractionCache{"sources/a.md": {Hash: "abc123"}})
	if got := loadCache(bundle)["sources/a.md"].Hash; got != "abc123" {
		t.Fatalf("the saved cache read back %q, want abc123", got)
	}
}

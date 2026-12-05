package wiki

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func newTestBundle(t *testing.T) *Bundle {
	t.Helper()
	bundle, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return bundle
}

func writeFile(t *testing.T, bundle *Bundle, rel, content string) {
	t.Helper()
	full := filepath.Join(bundle.Root(), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func TestOpenSeedsTheBundleOnceAndKeepsEdits(t *testing.T) {
	root := t.TempDir()
	bundle, err := Open(root)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, rel := range []string{FileProgram, FileConfig} {
		if !bundle.Exists(rel) {
			t.Fatalf("%s was not written", rel)
		}
	}
	if err := os.WriteFile(filepath.Join(root, FileProgram), []byte("改过的章程\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, FileProgram))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "改过的章程\n" {
		t.Fatal("reopening overwrote an edited program.md")
	}
}

func TestDeliverThenIngestMovesTheMaterialIntoSources(t *testing.T) {
	bundle := newTestBundle(t)
	delivered, err := bundle.Deliver(Page{
		Kind:      KindSource,
		Title:     "一篇文章",
		Origin:    "wechat",
		URL:       "https://mp.weixin.qq.com/s/abc",
		Published: time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC),
		Body:      "正文内容\n",
	})
	if err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if bundle.InboxCount() != 1 {
		t.Fatalf("inbox = %d, want 1", bundle.InboxCount())
	}

	report, err := bundle.Ingest(IngestOptions{Now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if len(report.Taken) != 1 {
		t.Fatalf("taken = %v, skipped = %v, failed = %v", report.Taken, report.Skipped, report.Failed)
	}
	if bundle.InboxCount() != 0 {
		t.Fatalf("inbox still holds %d", bundle.InboxCount())
	}
	if _, err := os.Stat(filepath.Join(bundle.Root(), filepath.FromSlash(report.Taken[0].To))); err != nil {
		t.Fatalf("material not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bundle.Root(), filepath.FromSlash(delivered))); !os.IsNotExist(err) {
		t.Fatalf("inbox copy still there: %v", err)
	}
}

func TestIngestSkipsMaterialTheBundleAlreadyHolds(t *testing.T) {
	bundle := newTestBundle(t)
	page := Page{
		Kind:   KindSource,
		Title:  "同一篇",
		Origin: "wechat",
		URL:    "https://mp.weixin.qq.com/s?__biz=MzA5&mid=1&idx=1&sn=abc",
		Body:   "正文\n",
	}
	if _, err := bundle.Deliver(page); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.Ingest(IngestOptions{}); err != nil {
		t.Fatal(err)
	}
	// The same post arrives again from a share sheet, with tracking noise.
	page.URL = "https://mp.weixin.qq.com/s?__biz=MzA5&mid=1&idx=1&sn=abc&scene=21&chksm=deadbeef"
	if _, err := bundle.Deliver(page); err != nil {
		t.Fatal(err)
	}
	report, err := bundle.Ingest(IngestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Taken) != 0 {
		t.Fatalf("a repeat delivery was taken in: %v", report.Taken)
	}
	if len(report.Skipped) != 1 || report.Skipped[0].Reason != "duplicate" {
		t.Fatalf("skipped = %v", report.Skipped)
	}
}

func TestIngestTakesAPlainMarkdownFileAsANote(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirInbox+"/手写.md", "# 随手记\n\n一个想法。\n")
	report, err := bundle.Ingest(IngestOptions{DefaultOrigin: "note"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Taken) != 1 {
		t.Fatalf("taken = %v, failed = %v", report.Taken, report.Failed)
	}
	pages, err := bundle.PagesOf(KindSource)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("pages = %d", len(pages))
	}
	if pages[0].Title != "随手记" || pages[0].Origin != "note" {
		t.Fatalf("page = %+v", pages[0])
	}
	if pages[0].Kind != KindSource {
		t.Fatalf("kind = %q, a delivery must be recorded as material", pages[0].Kind)
	}
}

func TestIngestDryRunChangesNothing(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirInbox+"/a.md", "# A\n\n正文\n")
	report, err := bundle.Ingest(IngestOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Taken) != 1 {
		t.Fatalf("taken = %v", report.Taken)
	}
	if bundle.InboxCount() != 1 {
		t.Fatal("dry run moved the delivery")
	}
	pages, err := bundle.PagesOf(KindSource)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 0 {
		t.Fatalf("dry run wrote %d pages", len(pages))
	}
}

func TestIngestLeavesAnEmptyDeliveryAlone(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirInbox+"/空.md", "")
	report, err := bundle.Ingest(IngestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Skipped) != 1 || report.Skipped[0].Reason != "empty" {
		t.Fatalf("skipped = %v", report.Skipped)
	}
}

// Scans and writes share one lock so a reader never sees a page half written.
// Under -race this also checks that no field of the bundle is touched outside
// the guard.
func TestConcurrentScansAndWrites(t *testing.T) {
	bundle := newTestBundle(t)
	var group sync.WaitGroup
	for reader := 0; reader < 4; reader++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := 0; i < 10; i++ {
				_, _ = bundle.Pages()
				_, _ = bundle.Search("素材", 10)
				_, _ = bundle.Stats()
				_, _ = bundle.CheckLinks()
			}
		}()
	}
	group.Add(1)
	go func() {
		defer group.Done()
		for i := 0; i < 10; i++ {
			_, _ = bundle.Write(Page{
				Kind: KindSource, Title: "素材" + strconv.Itoa(i),
				Origin: "note", Body: "正文\n",
			})
		}
	}()
	group.Wait()
}

// A page path is an identity inside the bundle. A path with ".." must not be
// readable, or even reported as present: otherwise a model could make the
// bundle read a file outside it and send it to a provider.
func TestReadRefusesAPathOutsideTheBundle(t *testing.T) {
	bundle := newTestBundle(t)
	outside := filepath.Join(filepath.Dir(bundle.Root()), "outside.md")
	secret := "---\ntype: Concept\ntitle: 外部\nconfidence: likely\n---\n\n这是不该被读到的内容。\n"
	if err := os.WriteFile(outside, []byte(secret), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.Read("../outside.md"); err == nil {
		t.Fatal("a path outside the bundle was read")
	}
	if bundle.Exists("../outside.md") {
		t.Fatal("a path outside the bundle was reported as a page")
	}
}

// Promotion must check the boundary, not just the "drafts/" prefix: that
// prefix is also satisfied by a path that climbs out of the bundle.
func TestPromoteRefusesAPathOutsideDrafts(t *testing.T) {
	bundle := newTestBundle(t)
	if _, err := bundle.Promote("drafts/../../../outside.md"); err == nil {
		t.Fatal("a path escaping drafts/ was promoted")
	}
}

func TestDeliverReplacesThePendingCopy(t *testing.T) {
	bundle := newTestBundle(t)
	page := Page{Kind: KindSource, Title: "一篇", Origin: "wechat", URL: "https://e.com/1", Body: "旧\n"}
	if _, err := bundle.Deliver(page); err != nil {
		t.Fatal(err)
	}
	page.Body = "新\n"
	if _, err := bundle.Deliver(page); err != nil {
		t.Fatal(err)
	}
	if bundle.InboxCount() != 1 {
		t.Fatalf("inbox = %d, want the second delivery to replace the first", bundle.InboxCount())
	}
	pages, err := bundle.Inbox()
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Body != "新\n" {
		t.Fatalf("pages = %+v", pages)
	}
}

package wiki

import "testing"

// One visit to the knowledge base reads the pages once and derives everything
// from that slice: the status line, the landing page's short list and the query
// on screen. A single read is only a saving if it is also the same answer, so
// this compares the derived counts, hits and links against the ones that each
// walk the library on their own.
func TestASnapshotAnswersCountingSearchingAndLinksTogether(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirSources+"/silk.md",
		"---\ntype: Source\ntitle: SILK 编解码\npublished: 2024-03-04\n---\n\n微信语音用的编码，先把音频压到很低的码率。\n")
	writeFile(t, bundle, DirConcepts+"/knowledge.md",
		"---\ntype: Concept\ntitle: 知识管理\n---\n\n见 [素材](/sources/silk.md)，以及一个 [不存在的页](/concepts/missing.md)。\n")

	pages, err := bundle.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(pages) != 2 {
		t.Fatalf("snapshot holds %d pages, want 2", len(pages))
	}

	wantStats, err := bundle.Stats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if got := StatsFrom(pages, bundle.InboxCount()); got != wantStats {
		t.Errorf("StatsFrom = %+v, want %+v", got, wantStats)
	}

	wantHits, err := bundle.Search("知识管理", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	gotHits := SearchIn(pages, "知识管理", 10)
	if len(gotHits) != len(wantHits) {
		t.Fatalf("SearchIn found %d pages, want %d", len(gotHits), len(wantHits))
	}
	for index := range gotHits {
		if gotHits[index].Page.Path != wantHits[index].Page.Path || gotHits[index].Score != wantHits[index].Score {
			t.Errorf("hit %d = %s (%d), want %s (%d)", index,
				gotHits[index].Page.Path, gotHits[index].Score,
				wantHits[index].Page.Path, wantHits[index].Score)
		}
	}

	wantReport, err := bundle.CheckLinks()
	if err != nil {
		t.Fatalf("check links: %v", err)
	}
	gotReport := CheckLinksIn(pages, bundle.exists)
	if gotReport.Broken() != wantReport.Broken() || len(gotReport.Orphans) != len(wantReport.Orphans) {
		t.Errorf("CheckLinksIn broke %d links and orphaned %d, want %d and %d",
			gotReport.Broken(), len(gotReport.Orphans), wantReport.Broken(), len(wantReport.Orphans))
	}
	if len(gotReport.Issues) != len(wantReport.Issues) {
		t.Errorf("CheckLinksIn found %d problems, want %d", len(gotReport.Issues), len(wantReport.Issues))
	}
}

// The snapshot is a point in time, not a cache: a page written after it was
// taken must be missing from it, and the next snapshot must have it. A cache
// across passes would show a library that no longer exists, which is why the
// reload takes a new one every time.
func TestASnapshotGoesStaleRatherThanCaching(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/one.md", "---\ntype: Concept\ntitle: 第一页\n---\n\n正文。\n")

	first, err := bundle.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("first snapshot holds %d pages, want 1", len(first))
	}
	writeFile(t, bundle, DirConcepts+"/two.md", "---\ntype: Concept\ntitle: 第二页\n---\n\n正文。\n")
	if len(first) != 1 {
		t.Fatalf("an old snapshot grew to %d pages", len(first))
	}

	second, err := bundle.Snapshot()
	if err != nil {
		t.Fatalf("second snapshot: %v", err)
	}
	if len(second) != 2 {
		t.Fatalf("second snapshot holds %d pages, want 2", len(second))
	}
}

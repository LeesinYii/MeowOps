package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckLinksFindsABrokenRelativeLink(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/a.md", "---\ntype: Concept\ntitle: A\n---\n\n见 [B](../concepts/b.md)。\n")
	writeFile(t, bundle, DirConcepts+"/b.md", "---\ntype: Concept\ntitle: B\n---\n\n见 [A](/concepts/a.md)。\n")

	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("a clean pair reported %v", report.Issues)
	}
	if len(report.Orphans) != 0 {
		t.Fatalf("orphans = %v", report.Orphans)
	}
}

func TestCheckLinksReportsAMissingTarget(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/a.md", "---\ntype: Concept\ntitle: A\n---\n\n见 [不存在](../concepts/void.md)。\n")
	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 1 {
		t.Fatalf("issues = %v", report.Issues)
	}
	issue := report.Issues[0]
	if issue.Problem != "broken" || issue.Target != "../concepts/void.md" {
		t.Fatalf("issue = %+v", issue)
	}
	// The file is ---, type, title, ---, blank, then the body: line 6.
	if issue.Line != 6 {
		t.Fatalf("line = %d, want 6", issue.Line)
	}
}

func TestCheckLinksIgnoresExternalAnchorsAndImages(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/a.md",
		"---\ntype: Concept\ntitle: A\n---\n\n"+
			"[外部](https://example.com/x) [锚点](#一节) ![图](pic.png) [邮件](mailto:a@b.c)\n")
	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("issues = %v", report.Issues)
	}
	if report.External != 1 {
		t.Fatalf("external = %d, want 1", report.External)
	}
}

func TestCheckLinksReportsASelfLink(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/a.md", "---\ntype: Concept\ntitle: A\n---\n\n见 [自己](a.md)。\n")
	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 1 || report.Issues[0].Problem != "self" {
		t.Fatalf("issues = %v", report.Issues)
	}
}

func TestCheckLinksReportsACitedSourceTheBundleLacks(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/a.md",
		"---\ntype: Concept\ntitle: A\nsources: [wx-20260101-abcdef]\n---\n\n正文\n")
	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 1 || report.Issues[0].Problem != "missing-source" {
		t.Fatalf("issues = %v", report.Issues)
	}
}

func TestCheckLinksAcceptsASourceWrittenAsAPath(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirSources+"/wx-20260101-abcdef.md",
		"---\ntype: Source\ntitle: 一篇素材\n---\n\n原文。\n")
	writeFile(t, bundle, DirConcepts+"/a.md",
		"---\ntype: Concept\ntitle: A\nsources: [sources/wx-20260101-abcdef.md]\n---\n\n正文\n")
	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("a path-shaped source was rejected: %v", report.Issues)
	}
}

func TestCheckLinksListensForAConceptNothingLinksTo(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/lonely.md", "---\ntype: Concept\ntitle: 孤页\n---\n\n正文\n")
	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Orphans) != 1 || report.Orphans[0] != DirConcepts+"/lonely.md" {
		t.Fatalf("orphans = %v", report.Orphans)
	}
}

func TestARebuiltIndexListsEveryKindAndIsStable(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/silk.md", "---\ntype: Concept\ntitle: SILK 语音解码\ntags: [wechat]\nsources: [wx-1]\n---\n\n正文\n")
	writeFile(t, bundle, DirSources+"/wx-1.md", "---\ntype: Source\ntitle: 一篇素材\npublished: 2026-03-12\nstarred: true\n---\n\n正文\n")

	target, err := bundle.RebuildIndex()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(bundle.Root(), filepath.FromSlash(target)))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"SILK 语音解码", "概念（1）", "最近素材", "一篇素材", "★"} {
		if !strings.Contains(text, want) {
			t.Fatalf("index is missing %q:\n%s", want, text)
		}
	}

	first := text
	if _, err := bundle.RebuildIndex(); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(bundle.Root(), filepath.FromSlash(target)))
	if err != nil {
		t.Fatal(err)
	}
	if stripGenerated(string(second)) != stripGenerated(first) {
		t.Fatalf("index changed with no page change:\n%s\n---\n%s", first, second)
	}
}

// stripGenerated drops the line that carries the day, which legitimately differs
// between two runs on different days.
func stripGenerated(text string) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "generated:") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func TestStatsCountsKindsAndBrokenLinks(t *testing.T) {
	bundle := newTestBundle(t)
	writeFile(t, bundle, DirConcepts+"/a.md", "---\ntype: Concept\ntitle: A\n---\n\n[断](../concepts/void.md)\n")
	writeFile(t, bundle, DirSources+"/s.md", "---\ntype: Source\ntitle: S\n---\n\n正文\n")
	stats, err := bundle.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Pages != 2 || stats.Concepts != 1 || stats.Sources != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	report, err := bundle.CheckLinks()
	if err != nil {
		t.Fatal(err)
	}
	if report.Broken() != 1 {
		t.Fatalf("broken = %d", report.Broken())
	}
}

package wiki

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"time"
)

// recentInIndex is how many of the newest source pages the index lists. Material
// runs to tens of thousands of pages, and a list that long is not an index: the
// page keeps the newest few and a count, and the rest is reached by search.
const recentInIndex = 50

// kindTitle is a kind's name in the index and the menu.
func kindTitle(kind Kind) string {
	switch kind {
	case KindSource:
		return "素材"
	case KindConcept:
		return "概念"
	case KindProject:
		return "项目"
	case KindClaim:
		return "断言"
	case KindPerson:
		return "人物"
	}
	return string(kind)
}

// RebuildIndex regenerates index.md from the pages on disk and returns the
// bundle-relative path it wrote.
//
// The index is derived: it is never edited by hand, and every run produces the
// same bytes for the same pages, so a maintenance pass that changed nothing
// leaves git clean.
func (bundle *Bundle) RebuildIndex() (string, error) {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	return bundle.rebuildIndex()
}

// rebuildIndex is the unlocked half of RebuildIndex.
func (bundle *Bundle) rebuildIndex() (string, error) {
	pages, err := bundle.pagesLocked()
	if err != nil {
		return "", err
	}
	grouped := make(map[Kind][]Page, len(allKinds))
	for _, page := range pages {
		grouped[page.Kind] = append(grouped[page.Kind], page)
	}

	var buf bytes.Buffer
	now := time.Now().Format(dateLayout)
	buf.WriteString("---\n")
	buf.WriteString("type: Index\n")
	buf.WriteString("title: 知识库索引\n")
	fmt.Fprintf(&buf, "generated: %s\n", now)
	buf.WriteString("---\n\n")
	buf.WriteString("# 知识库索引\n\n")
	buf.WriteString(indexSummary(pages, bundle.inboxCount()))
	buf.WriteString("\n")

	for _, kind := range allKinds {
		group := grouped[kind]
		if len(group) == 0 {
			continue
		}
		if kind == KindSource {
			writeRecentSources(&buf, group)
			continue
		}
		writeKindSection(&buf, kind, group)
	}

	target := FileIndex
	file, err := bundle.abs(target)
	if err != nil {
		return "", err
	}
	if err := WriteFileAtomic(file, buf.Bytes(), 0o644); err != nil {
		return "", fmt.Errorf("wiki: write index: %w", err)
	}
	return target, nil
}

// indexSummary is the one line under the title.
func indexSummary(pages []Page, inbox int) string {
	counts := make(map[Kind]int, len(allKinds))
	for _, page := range pages {
		counts[page.Kind]++
	}
	parts := []string{fmt.Sprintf("%d 页", len(pages))}
	for _, kind := range allKinds {
		if counts[kind] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", kindTitle(kind), counts[kind]))
		}
	}
	line := strings.Join(parts, " · ")
	if inbox > 0 {
		line += fmt.Sprintf(" · 投递箱待处理 %d", inbox)
	}
	return line
}

// writeKindSection lists one kind of page as a table, because a concept page is
// identified by more than its title: what it is tagged with and how much
// material stands behind it decide whether it is worth opening.
func writeKindSection(buf *bytes.Buffer, kind Kind, pages []Page) {
	sort.SliceStable(pages, func(i, j int) bool {
		return strings.ToLower(pages[i].Title) < strings.ToLower(pages[j].Title)
	})
	fmt.Fprintf(buf, "\n## %s（%d）\n\n", kindTitle(kind), len(pages))
	buf.WriteString("| 页面 | 标签 | 出处 | 状态 |\n")
	buf.WriteString("|---|---|---|---|\n")
	for _, page := range pages {
		tags := strings.Join(page.Tags, ", ")
		if tags == "" {
			tags = "—"
		}
		origin := "—"
		if len(page.Sources) > 0 {
			origin = fmt.Sprintf("%d 篇", len(page.Sources))
		}
		state := string(page.Confidence)
		if state == "" {
			state = "—"
		}
		fmt.Fprintf(buf, "| [%s](/%s) | %s | %s | %s |\n",
			escapeCell(page.Title), page.Path, escapeCell(tags), origin, state)
	}
}

// writeRecentSources lists the newest material and a count of the rest.
func writeRecentSources(buf *bytes.Buffer, pages []Page) {
	sort.SliceStable(pages, func(i, j int) bool {
		if !pages[i].Published.Equal(pages[j].Published) {
			return pages[i].Published.After(pages[j].Published)
		}
		return pages[i].Path < pages[j].Path
	})
	shown := pages
	if len(shown) > recentInIndex {
		shown = shown[:recentInIndex]
	}
	fmt.Fprintf(buf, "\n## 最近素材（%d / %d）\n\n", len(shown), len(pages))
	for _, page := range shown {
		day := page.Published.Format(dateLayout)
		if page.Published.IsZero() {
			day = "—"
		}
		star := ""
		if page.Starred {
			star = " ★"
		}
		fmt.Fprintf(buf, "- [%s](/%s)%s · %s\n", escapeInline(page.Title), page.Path, star, day)
	}
	if len(pages) > len(shown) {
		fmt.Fprintf(buf, "\n其余 %d 篇素材按日期与关键词检索。\n", len(pages)-len(shown))
	}
}

// escapeCell keeps a title from breaking the table it sits in.
func escapeCell(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	return strings.TrimSpace(value)
}

// escapeInline keeps a title from breaking a list item.
func escapeInline(value string) string {
	value = strings.ReplaceAll(value, "\n", " ")
	return strings.TrimSpace(value)
}

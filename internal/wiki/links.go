package wiki

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// markdownLink finds an inline link or image. The leading ! is captured so an
// image can be told from a page link and skipped: an image that is missing is a
// rendering problem, not a broken relation between pages.
var markdownLink = regexp.MustCompile(`(!?)\[([^\]\n]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

// LinkIssue is one link that points at nothing, or at the page it is written on.
type LinkIssue struct {
	Page   string
	Target string
	// Problem is "broken" for a target with no file, "self" for a page linking
	// to itself, and "missing-source" for a source slug the page cites but the
	// bundle does not hold.
	Problem string
	Line    int
}

// LinkReport is the health of a bundle's links.
type LinkReport struct {
	Pages int
	// Links counts the internal links checked; External counts the ones left
	// alone because they point off the bundle.
	Links    int
	External int
	Issues   []LinkIssue
	// Orphans are pages nothing but the index links to. They are not errors —
	// a fresh bundle is all orphans — but a page nothing reaches is a page a
	// reader will not find.
	Orphans []string
}

// Broken reports whether any link points at nothing.
func (report LinkReport) Broken() int {
	count := 0
	for _, issue := range report.Issues {
		if issue.Problem == "broken" || issue.Problem == "missing-source" {
			count++
		}
	}
	return count
}

// CheckLinks walks every page and resolves every internal link against the
// bundle. This is the mechanical half of the quality score the maintenance loop
// applies: a model cannot be trusted to notice that a page it just rewrote
// points at a file it renamed, and this check can.
func (bundle *Bundle) CheckLinks() (LinkReport, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.checkLinks()
}

// checkLinks is the unlocked half of CheckLinks.
func (bundle *Bundle) checkLinks() (LinkReport, error) {
	pages, err := bundle.pagesLocked()
	if err != nil {
		return LinkReport{}, err
	}
	return CheckLinksIn(pages, bundle.exists), nil
}

// CheckLinksIn is CheckLinks over a slice of pages that was already read, with
// exists answering whether a bundle-relative path is a file.
//
// The walk itself only needs the pages and a way to ask about one path, so a
// caller holding a snapshot can check links without opening the library a
// second time. exists is passed in rather than a bundle so the walk stays a
// pure function of what it was given.
func CheckLinksIn(pages []Page, exists func(string) bool) LinkReport {
	report := LinkReport{Pages: len(pages)}
	bySlug := make(map[string]string, len(pages))
	for _, page := range pages {
		bySlug[page.Slug()] = page.Path
	}
	linked := make(map[string]bool, len(pages))
	for _, page := range pages {
		lines := strings.Split(page.Body, "\n")
		for index, line := range lines {
			for _, match := range markdownLink.FindAllStringSubmatch(line, -1) {
				if match[1] == "!" {
					continue
				}
				raw := match[3]
				target, internal := resolveLink(page.Path, raw)
				if !internal {
					if strings.Contains(raw, "://") {
						report.External++
					}
					continue
				}
				report.Links++
				if target == page.Path {
					report.Issues = append(report.Issues, LinkIssue{
						Page: page.Path, Target: raw, Problem: "self", Line: page.BodyLine + index,
					})
					continue
				}
				if !exists(target) {
					report.Issues = append(report.Issues, LinkIssue{
						Page: page.Path, Target: raw, Problem: "broken", Line: page.BodyLine + index,
					})
					continue
				}
				linked[target] = true
			}
		}
		for _, ref := range page.Sources {
			at, ok := bySlug[ref]
			if !ok {
				report.Issues = append(report.Issues, LinkIssue{
					Page: page.Path, Target: ref, Problem: "missing-source",
				})
				continue
			}
			linked[at] = true
		}
	}
	for _, page := range pages {
		if page.Kind == KindSource {
			// Material is reached through the pages that cite it; a source no
			// concept has drawn on yet is normal, not an orphan.
			continue
		}
		if !linked[page.Path] {
			report.Orphans = append(report.Orphans, page.Path)
		}
	}
	sort.SliceStable(report.Issues, func(i, j int) bool {
		if report.Issues[i].Page != report.Issues[j].Page {
			return report.Issues[i].Page < report.Issues[j].Page
		}
		return report.Issues[i].Line < report.Issues[j].Line
	})
	sort.Strings(report.Orphans)
	return report
}

// resolveLink turns a link as written into a bundle-relative path. It reports
// false for anything that is not an internal page link: an anchor, an external
// address, or a mail link.
func resolveLink(fromPath, raw string) (string, bool) {
	target := strings.TrimSpace(raw)
	if target == "" || strings.HasPrefix(target, "#") {
		return "", false
	}
	if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") ||
		strings.HasPrefix(target, "tel:") {
		return "", false
	}
	if cut := strings.IndexByte(target, '#'); cut >= 0 {
		target = target[:cut]
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return "", false
	}
	if strings.HasPrefix(target, "/") {
		return path.Clean(strings.TrimPrefix(target, "/")), true
	}
	return path.Clean(path.Join(path.Dir(fromPath), target)), true
}

// Stats is what a bundle holds, for a status line.
type Stats struct {
	Pages      int
	Sources    int
	Concepts   int
	Projects   int
	Claims     int
	People     int
	Inbox      int
	Broken     int
	LastUpdate string
}

// Stats counts the bundle. It reads every page, so it is meant for a page
// display or a report rather than for every repaint. Broken is left for the
// caller to fill from CheckLinks: walking the links costs a second pass over the
// same files, and a status line does not always need it.
func (bundle *Bundle) Stats() (Stats, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.stats()
}

// stats is the unlocked half of Stats.
func (bundle *Bundle) stats() (Stats, error) {
	pages, err := bundle.pagesLocked()
	if err != nil {
		return Stats{}, err
	}
	return StatsFrom(pages, bundle.inboxCount()), nil
}

// StatsFrom counts pages that were already read. inbox is the one number that
// is not in the slice: a delivery waiting in the inbox is not a page yet, so the
// caller passes the count it took from InboxCount. Splitting the count from the
// scan is what lets one reload number and list the same read.
func StatsFrom(pages []Page, inbox int) Stats {
	stats := Stats{Pages: len(pages), Inbox: inbox}
	newest := time.Time{}
	for _, page := range pages {
		switch page.Kind {
		case KindSource:
			stats.Sources++
		case KindConcept:
			stats.Concepts++
		case KindProject:
			stats.Projects++
		case KindClaim:
			stats.Claims++
		case KindPerson:
			stats.People++
		}
		if page.Updated.After(newest) {
			newest = page.Updated
		}
	}
	if !newest.IsZero() {
		stats.LastUpdate = newest.Format(dateLayout)
	}
	return stats
}

// Describe is a one-line summary for a status bar.
func (stats Stats) Describe() string {
	parts := []string{fmt.Sprintf("%d 页", stats.Pages)}
	if stats.Concepts > 0 {
		parts = append(parts, fmt.Sprintf("%d 概念", stats.Concepts))
	}
	if stats.Sources > 0 {
		parts = append(parts, fmt.Sprintf("%d 素材", stats.Sources))
	}
	if stats.Inbox > 0 {
		parts = append(parts, fmt.Sprintf("待处理 %d", stats.Inbox))
	}
	if stats.Broken > 0 {
		parts = append(parts, fmt.Sprintf("断链 %d", stats.Broken))
	}
	return strings.Join(parts, " · ")
}

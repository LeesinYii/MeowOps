package wiki

import (
	"fmt"
	"path"
	"strings"
	"unicode/utf8"
)

// The standard is only a standard if a program can apply it. Everything in
// docs/wiki-standard.md that can be counted is counted here; what needs reading
// the source material — traceability, information gain — belongs to the review
// agent, and is deliberately not pretended at in this file.

// Problem is one reason a draft cannot be promoted.
type Problem struct {
	// Rule names the gate that failed, so a report can group them.
	Rule   string
	Detail string
}

func (problem Problem) String() string { return problem.Rule + ": " + problem.Detail }

// The gates, named as the standard names them.
const (
	RuleShape     = "shape"
	RuleSources   = "sources"
	RuleCitations = "citations"
	RuleLinks     = "links"
	RuleLength    = "length"
)

// A page's length bounds. Below the minimum there is nothing to know; above the
// maximum nobody digested the material, they copied it.
const (
	BodyMinRunes = 300
	BodyMaxRunes = 1200
)

// conceptHeadings is the skeleton every concept page carries. It is fixed on
// purpose: a page whose sections are invented per page cannot be skimmed, and
// skimming is how a library of hundreds of pages is read.
var conceptHeadings = []string{"解决什么问题", "怎么做", "代价与边界", "已知分歧", "相关"}

// CheckDraft reports every mechanical reason this page is not ready to be
// promoted. An empty result means the mechanical gates pass; it says nothing
// about whether the page is any good, which is the reviewer's job.
func (bundle *Bundle) CheckDraft(page Page) []Problem {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.checkDraft(page)
}

// checkDraft is the unlocked half of CheckDraft.
func (bundle *Bundle) checkDraft(page Page) []Problem {
	var problems []Problem
	problems = append(problems, checkShape(page)...)

	missing, uncited := bundle.checkSources(page)
	for _, detail := range missing {
		problems = append(problems, Problem{Rule: RuleSources, Detail: detail})
	}
	if len(page.Sources) < 2 {
		problems = append(problems, Problem{Rule: RuleSources,
			Detail: fmt.Sprintf("cites %d sources; a page with one is a summary, not a concept", len(page.Sources))})
	}
	for _, detail := range uncited {
		problems = append(problems, Problem{Rule: RuleCitations, Detail: detail})
	}

	problems = append(problems, bundle.checkDraftLinks(page)...)

	if length := utf8.RuneCountInString(strings.TrimSpace(page.Body)); length < BodyMinRunes {
		problems = append(problems, Problem{Rule: RuleLength,
			Detail: fmt.Sprintf("%d characters; the floor is %d", length, BodyMinRunes)})
	} else if length > BodyMaxRunes {
		problems = append(problems, Problem{Rule: RuleLength,
			Detail: fmt.Sprintf("%d characters; the ceiling is %d", length, BodyMaxRunes)})
	}
	return problems
}

// checkShape is what can be judged from the page alone.
func checkShape(page Page) []Problem {
	var problems []Problem
	if page.Kind != KindConcept {
		problems = append(problems, Problem{Rule: RuleShape,
			Detail: "type is " + string(page.Kind) + ", want Concept"})
	}
	if strings.TrimSpace(page.Title) == "" {
		problems = append(problems, Problem{Rule: RuleShape, Detail: "no title"})
	}
	if !page.Confidence.known() {
		problems = append(problems, Problem{Rule: RuleShape,
			Detail: "confidence is " + string(page.Confidence) + ", want one of the four values"})
	}
	for _, heading := range conceptHeadings {
		if !hasHeading(page.Body, heading) {
			problems = append(problems, Problem{Rule: RuleShape, Detail: "missing section " + heading})
		}
	}
	if !strings.Contains(page.Body, "一句话") {
		problems = append(problems, Problem{Rule: RuleShape, Detail: "missing the one-line statement"})
	}
	return problems
}

// hasHeading reports whether the body carries this section, as a Markdown
// heading. A phrase that merely appears in a sentence is not a section.
func hasHeading(body, heading string) bool {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(trimmed, heading) {
			return true
		}
	}
	return false
}

// checkSources asks two questions the file system can answer: does every cited
// source exist, and does the body actually point at it.
func (bundle *Bundle) checkSources(page Page) (missing, uncited []string) {
	linked := linkedPaths(page)
	for _, source := range page.Sources {
		rel := SourcePath(source)
		if rel == "" {
			missing = append(missing, "empty source entry")
			continue
		}
		if !bundle.exists(rel) {
			missing = append(missing, "source does not exist: "+rel)
			continue
		}
		if !linked[rel] {
			uncited = append(uncited, "body never links "+rel)
		}
	}
	return missing, uncited
}

// SourcePath turns a frontmatter source entry into the page it names. Both the
// slug and the full path are accepted, because a person writing frontmatter by
// hand writes the slug and a program writes the path.
func SourcePath(entry string) string {
	entry = strings.TrimSpace(strings.TrimSuffix(entry, ".md"))
	if entry == "" {
		return ""
	}
	if strings.Contains(entry, "/") {
		return path.Clean(entry + ".md")
	}
	return path.Join(DirSources, entry+".md")
}

// linkedPaths is every bundle page the body links to, resolved the way the link
// checker resolves them.
func linkedPaths(page Page) map[string]bool {
	paths := make(map[string]bool)
	for _, match := range markdownLink.FindAllStringSubmatch(page.Body, -1) {
		if match[1] == "!" {
			continue
		}
		if target, ok := resolveLink(page.Path, match[3]); ok {
			paths[target] = true
		}
	}
	return paths
}

// checkDraftLinks is the same walk CheckLinks does, for one page that is not yet
// in the bundle's page list.
func (bundle *Bundle) checkDraftLinks(page Page) []Problem {
	var problems []Problem
	for _, match := range markdownLink.FindAllStringSubmatch(page.Body, -1) {
		if match[1] == "!" {
			continue
		}
		target, ok := resolveLink(page.Path, match[3])
		if !ok {
			continue
		}
		if target == page.Path {
			problems = append(problems, Problem{Rule: RuleLinks, Detail: "links to itself"})
			continue
		}
		if !bundle.exists(target) {
			problems = append(problems, Problem{Rule: RuleLinks, Detail: "broken link: " + match[3]})
		}
	}
	return problems
}

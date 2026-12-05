package wiki

import (
	"fmt"
	"math"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// What the standard leaves to a program is scored here, and what it leaves to
// a second reader is passed in as ClaimChecks. Nothing in this file guesses at
// whether a sentence is true: the reviewer saw the source, this code did not.
//
// Every dimension is brought to a hundred-point scale before the weights are
// applied, so the weights in wiki.yaml are percentages and the total is a
// percentage. Keeping that invariant here is what makes the threshold in the
// standard mean the same thing as the number on the page.

// ClaimCheck is the reviewer's verdict on one statement in a draft.
type ClaimCheck struct {
	Section string `json:"section"`
	Claim   string `json:"claim"`
	// Verdict is "found", "paraphrased", "missing" or "invented". A paraphrase
	// counts as found, but is kept so a run can tell "the words differ" from
	// "the fact is not there" when calibrating the prompt.
	Verdict string `json:"verdict"`
	Source  string `json:"source"`
	Why     string `json:"why"`
}

// Review is what the second reader came back with. The verdicts are the only
// part that cannot be counted from the files alone.
type Review struct {
	Checks     []ClaimCheck `json:"checks"`
	Fabricated bool         `json:"fabricated"`
	Reviewer   string       `json:"reviewer,omitempty"`
}

// Dimension is one weighted part of a page's score.
type Dimension struct {
	Name    string `json:"name"`
	Score   int    `json:"score"`   // hundred-point scale
	Points  int    `json:"points"`  // what this dimension can contribute
	Awarded int    `json:"awarded"` // contribution to the total
	Explain string `json:"explain,omitempty"`
}

// Score is a page's review, with the arithmetic left visible: a reader should
// be able to see which sentence cost five points without re-running a model.
type Score struct {
	Total      int         `json:"total"`
	Threshold  int         `json:"threshold"`
	Pass       bool        `json:"pass"`
	Fabricated bool        `json:"fabricated"`
	Merge      bool        `json:"merge,omitempty"`
	Dimensions []Dimension `json:"dimensions"`
}

// Scoring is the weights and threshold the round answers to.
type Scoring struct {
	Threshold int
	Weights   map[string]int
}

// scoringShape is the part of wiki.yaml this package reads. The file also holds
// settings for ingest and the index; those belong to their own code.
type scoringShape struct {
	Loop struct {
		Threshold int            `yaml:"threshold"`
		Weights   map[string]int `yaml:"weights"`
	} `yaml:"loop"`
}

// shipScoring is used when wiki.yaml is missing a value or cannot be read. A
// broken setting must not silently turn the gate off; it falls back to the
// numbers the standard documents.
func shipScoring() Scoring {
	return Scoring{
		Threshold: 80,
		Weights: map[string]int{
			"traceability": 30, "references": 25, "gain": 20,
			"distinctness": 15, "format": 10,
		},
	}
}

// LoadScoring reads the threshold and weights from wiki.yaml. A value that is
// present but nonsensical (zero weight, threshold outside 1..100) is replaced
// by the shipped one, not used to wave a page through.
func (bundle *Bundle) LoadScoring() Scoring {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.loadScoring()
}

// loadScoring is the unlocked half of LoadScoring.
func (bundle *Bundle) loadScoring() Scoring {
	scoring := shipScoring()
	data, err := readBundleFile(bundle, FileConfig)
	if err != nil {
		return scoring
	}
	var shape scoringShape
	if err := yaml.Unmarshal(data, &shape); err != nil {
		return scoring
	}
	if shape.Loop.Threshold >= 1 && shape.Loop.Threshold <= 100 {
		scoring.Threshold = shape.Loop.Threshold
	}
	for name, weight := range shape.Loop.Weights {
		if weight <= 0 {
			continue
		}
		if _, known := scoring.Weights[name]; !known {
			continue
		}
		scoring.Weights[name] = weight
	}
	// Weights are percentages in the standard. Sum the whole map, not just the
	// entries the config mentioned: a file that raises one weight and leaves
	// the others alone must still produce a score out of a hundred.
	total := 0
	for _, weight := range scoring.Weights {
		total += weight
	}
	if total != 100 && total > 0 {
		for name, weight := range scoring.Weights {
			scoring.Weights[name] = int(math.Round(float64(weight) * 100 / float64(total)))
		}
	}
	return scoring
}

// ScoreDraft applies all five dimensions. existing is the library as it stood
// before this page: distinctness is meaningless against a page that is itself
// still in drafts/.
func (bundle *Bundle) ScoreDraft(page Page, review Review, existing []Page) Score {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.scoreDraft(page, review, existing)
}

// scoreDraft is the unlocked half of ScoreDraft.
func (bundle *Bundle) scoreDraft(page Page, review Review, existing []Page) Score {
	scoring := bundle.loadScoring()
	score := Score{
		Threshold:  scoring.Threshold,
		Fabricated: review.Fabricated,
	}
	trace := traceability(review)
	references, referenceWhy := bundle.referenceScore(page, existing)
	gain, gainWhy := gainScore(page)
	distinct, merge, distinctWhy := distinctness(page, existing)
	format, formatWhy := formatScore(page)

	parts := []struct {
		name  string
		score int
		why   string
	}{
		{"traceability", trace.percent, trace.why},
		{"references", references, referenceWhy},
		{"gain", gain, gainWhy},
		{"distinctness", distinct, distinctWhy},
		{"format", format, formatWhy},
	}
	for _, part := range parts {
		weight := scoring.Weights[part.name]
		awarded := int(math.Round(float64(part.score) * float64(weight) / 100))
		score.Total += awarded
		score.Dimensions = append(score.Dimensions, Dimension{
			Name: part.name, Score: part.score, Points: weight,
			Awarded: awarded, Explain: part.why,
		})
	}
	score.Merge = merge
	// A fabricated claim is a verdict, not a low score: no total can buy it
	// back, and the round's report has to say why the page was held.
	score.Pass = score.Total >= scoring.Threshold && !review.Fabricated && !trace.invented
	if review.Fabricated || trace.invented {
		score.Fabricated = true
	}
	return score
}

// traceabilityResult carries both the number and the specific verdict that
// vetoes the page even if the other dimensions are perfect.
type traceabilityResult struct {
	percent  int
	invented bool
	why      string
}

// traceability scores the reviewer's six checks. Six is the standard's number:
// the one-line statement and one claim from each of the five sections. A check
// the reviewer did not return is missing evidence, not a free pass.
func traceability(review Review) traceabilityResult {
	checks := 6
	found := 0
	paraphrased := 0
	for index, check := range review.Checks {
		if index >= checks {
			break
		}
		switch strings.ToLower(strings.TrimSpace(check.Verdict)) {
		case "found":
			found++
		case "paraphrased":
			paraphrased++
		case "invented":
			return traceabilityResult{0, true, "评审指出捏造：" + check.Claim}
		}
	}
	// A verdict the reviewer did not return is missing evidence, not a free
	// pass. In particular "ok", "yes" or a model's own wording must not count as
	// found: only the four verdicts the standard names have meaning here.
	percent := int(math.Round(float64(found+paraphrased) * 100 / float64(checks)))
	why := fmt.Sprintf("%d/%d 条结论在原文找到（%d 条是改写，%d 条找不到）",
		found+paraphrased, checks, paraphrased, checks-found-paraphrased)
	if review.Fabricated {
		return traceabilityResult{0, true, why}
	}
	return traceabilityResult{percent, false, why}
}

// referenceScore is the standard's first sub-dimension: no broken links earns
// fifteen, and two links into the library earn ten. On the first batch there
// are no concept pages to link to, so links into sources count instead.
func (bundle *Bundle) referenceScore(page Page, existing []Page) (int, string) {
	score := 0
	broken := 0
	linked := map[string]bool{}
	for _, match := range markdownLink.FindAllStringSubmatch(page.Body, -1) {
		if match[1] == "!" {
			continue
		}
		target, ok := resolveLink(page.Path, match[3])
		if !ok || target == page.Path {
			broken++
			continue
		}
		linked[target] = true
		if !bundle.exists(target) {
			broken++
		}
	}
	if broken == 0 {
		score += 15
	}
	ready := 0
	for target := range linked {
		if strings.HasPrefix(target, DirSources+"/") {
			continue
		}
		if bundle.exists(target) {
			ready++
		}
	}
	// The first batch has no pages to link to. A source link is the only
	// honest target available then, so count those until the library exists.
	if len(existing) == 0 {
		for target := range linked {
			if strings.HasPrefix(target, DirSources+"/") && bundle.exists(target) {
				ready++
			}
		}
	}
	if ready >= 2 {
		score += 10
	}
	return int(math.Round(float64(score) * 100 / 25)),
		fmt.Sprintf("断链 %d 处，有效库内链接 %d 个", broken, ready)
}

// sentenceSplit cuts prose into sentences. The gain dimension must count
// claims, not characters: a long page padded with single-source sentences used
// to score well under a word-count ratio, which is exactly the cheat the
// standard warns about.
var sentenceSplit = regexp.MustCompile(`[。！？!?；;\n]+`)

func gainScore(page Page) (int, string) {
	total, multi := 0, 0
	for _, line := range sentenceSplit.Split(page.Body, -1) {
		sentence := strings.TrimSpace(line)
		if sentence == "" || strings.HasPrefix(sentence, "#") || strings.HasPrefix(sentence, "---") {
			continue
		}
		if strings.HasPrefix(sentence, "**一句话**") {
			// The one-line statement is a claim with no room for two sources;
			// counting it would penalise every page equally for its own title.
			continue
		}
		total++
		sources := map[string]bool{}
		for _, match := range markdownLink.FindAllStringSubmatch(sentence, -1) {
			if target, ok := matchPath(match[3]); ok && strings.HasPrefix(target, DirSources+"/") {
				sources[target] = true
			}
		}
		if len(sources) >= 2 {
			multi++
		}
	}
	if total == 0 {
		return 0, "没有可核的句子"
	}
	ratio := float64(multi) / float64(total)
	percent := 0
	switch {
	case ratio >= 0.4:
		percent = 100
	case ratio >= 0.2:
		percent = 60
	}
	return percent, fmt.Sprintf("%d/%d 句同时引了两篇以上素材（%.0f%%）", multi, total, ratio*100)
}

// matchPath is the link target of a markdown link, independent of the page it
// sits in. Source links are absolute in the pages this loop writes.
func matchPath(target string) (string, bool) {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return "", false
	}
	target = strings.TrimPrefix(target, "/")
	if !strings.HasSuffix(target, ".md") {
		return "", false
	}
	return path.Clean(target), true
}

// distinctness compares a draft with the pages already in the library. Two
// ways to be a duplicate are enough: the same title, or the same opening
// sentence in different words. Both use overlapping two-character windows,
// the same CJK-friendly measure the search box uses.
func distinctness(page Page, existing []Page) (percent int, merge bool, why string) {
	title := bigrams(page.Title)
	opening := bigrams(firstParagraph(page.Body))
	for _, other := range existing {
		if other.Path == page.Path {
			continue
		}
		titleOverlap := overlap(title, bigrams(other.Title))
		openingOverlap := overlap(opening, bigrams(firstParagraph(other.Body)))
		if titleOverlap > 0.8 || openingOverlap > 0.8 {
			return 0, true, fmt.Sprintf("与 %s 重复（标题 %.2f，首段 %.2f）",
				other.Title, titleOverlap, openingOverlap)
		}
	}
	return 100, false, fmt.Sprintf("与 %d 篇已有页无重复", len(existing))
}

func firstParagraph(body string) string {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "---") {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "**一句话**：")
		return trimmed
	}
	return ""
}

func bigrams(text string) map[string]bool {
	runes := []rune(strings.ToLower(strings.TrimSpace(text)))
	grams := map[string]bool{}
	for index := 0; index+1 < len(runes); index++ {
		grams[string(runes[index:index+2])] = true
	}
	return grams
}

func overlap(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	shared := 0
	for gram := range a {
		if b[gram] {
			shared++
		}
	}
	return float64(shared) / float64(max(len(a), len(b)))
}

// formatScore is the standard's five-by-two format check, computed from the
// file rather than from a模型's good opinion of it.
func formatScore(page Page) (int, string) {
	points := 0
	if strings.TrimSpace(page.Title) != "" && page.Kind == KindConcept &&
		page.Confidence.known() && len(page.Sources) >= 2 && !page.Updated.IsZero() &&
		hasOneLineStatement(page.Body) {
		points++
	}
	sections := 0
	for _, heading := range conceptHeadings {
		if hasHeading(page.Body, heading) {
			sections++
		}
	}
	if sections == len(conceptHeadings) {
		points++
	}
	length := utf8.RuneCountInString(strings.TrimSpace(page.Body))
	if length >= BodyMinRunes && length <= BodyMaxRunes {
		points++
	}
	// Every section but "相关" is expected to point back at the material.
	cited := 0
	for _, heading := range conceptHeadings {
		if !hasHeading(page.Body, heading) {
			continue
		}
		section := sectionBody(page.Body, heading)
		if heading == "相关" || strings.Contains(section, "/sources/") {
			cited++
		}
	}
	if cited == len(conceptHeadings) {
		points++
	}
	if !orphanImage(page.Body) {
		points++
	}
	return points * 20, fmt.Sprintf("五项格式检查过了 %d 项", points)
}

// hasOneLineStatement reports whether the page carries the bold sentence the
// standard treats as its thesis. It is part of format rather than review: a
// missing thesis is a malformed page, not a claim the reviewer can rescue.
func hasOneLineStatement(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "**一句话**") {
			continue
		}
		claim := strings.TrimSpace(strings.TrimPrefix(trimmed, "**一句话**"))
		claim = strings.TrimSpace(strings.TrimPrefix(claim, "："))
		claim = strings.TrimSpace(strings.TrimPrefix(claim, ":"))
		return claim != "" && claim != "（一句话为空）"
	}
	return false
}

// sectionBody is the text under one heading, up to the next heading.
func sectionBody(body, heading string) string {
	var out strings.Builder
	inside := false
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			if inside {
				break
			}
			if strings.Contains(trimmed, heading) {
				inside = true
			}
			continue
		}
		if inside {
			out.WriteString(line)
			out.WriteString("\n")
		}
	}
	return out.String()
}

var imageLink = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]*)\)`)

// orphanImage is an image with no target, or no description: neither can be
// traced back to a source, and a page full of them is decoration, not knowledge.
func orphanImage(body string) bool {
	for _, match := range imageLink.FindAllStringSubmatch(body, -1) {
		if strings.TrimSpace(match[1]) == "" || strings.TrimSpace(match[2]) == "" {
			return true
		}
	}
	return false
}

func readBundleFile(bundle *Bundle, rel string) ([]byte, error) {
	file, err := bundle.abs(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

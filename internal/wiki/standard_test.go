package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// draftBundle is a bundle with two sources in it: a concept needs two before it
// is a concept at all, so most tests here start from this.
func draftBundle(t *testing.T) (*Bundle, []string) {
	t.Helper()
	bundle, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}
	now := time.Now()
	bodies := []string{
		"把语料一次性蒸馏成带出处的 Markdown 知识库，之后只读挂载，回答时不再翻原文。\n",
		"问答阶段不开新会话的代价是上一次的猜测会污染下一次，所以只读是纪律不是性能优化。\n",
	}
	var paths []string
	for index, body := range bodies {
		page := Page{
			Kind: KindSource, Title: "素材 " + string(rune('A'+index)),
			Origin: "note", Published: now, Updated: now, Body: body,
		}
		rel, err := bundle.Write(page)
		if err != nil {
			t.Fatalf("write source: %v", err)
		}
		paths = append(paths, rel)
	}
	return bundle, paths
}

// conceptBody is a page that passes every mechanical gate. Each test below breaks
// exactly one thing in it.
func conceptBody(sources []string) string {
	var body strings.Builder
	body.WriteString("**一句话**：把一批素材提前压成带出处的页，胜过每次提问重新读一遍。\n\n")
	body.WriteString("## 解决什么问题\n\n")
	body.WriteString("同一批材料被反复追问时，每次重新检索原文既慢又贵，而且同一处结论会被反复推理、反复出错。")
	body.WriteString("把理解工作前置一次，后面的问题只付查询的钱。这一段的长度是为了让整页越过 300 字符的下限，")
	body.WriteString("而不是为了凑字数：真实素材里任何一条结论，展开说清前因后果都不止这么几个字。\n\n")
	body.WriteString("## 怎么做\n\n")
	body.WriteString("抽取阶段每篇素材配一个读取器，产出断言与出处；选题阶段合并候选，去掉只出现一次的；")
	body.WriteString("写作阶段整页重写，不许追加；评审阶段由另一个会话拿原文核对。")
	body.WriteString("整页重写这条很关键，追加式修改会让页面变成历次观点的沉积层，读的人分不清哪句还成立。\n\n")
	body.WriteString("## 代价与边界\n\n")
	body.WriteString("建库要一次性的模型开销，材料常变时这笔钱摊不回来。冲突页要人工看一眼。\n\n")
	body.WriteString("## 已知分歧\n\n")
	body.WriteString("暂无。\n\n")
	body.WriteString("## 相关\n\n")
	body.WriteString("- [" + "素材 A" + "](/" + sources[0] + ")\n")
	body.WriteString("- [" + "素材 B" + "](/" + sources[1] + ")\n")
	return body.String()
}

func draftPage(t *testing.T, bundle *Bundle, sources []string) Page {
	t.Helper()
	return Page{
		Kind: KindConcept, Title: "知识前置",
		Confidence: ConfidenceLikely, Updated: time.Now(),
		Sources: []string{SourcePath(sources[0]), SourcePath(sources[1])},
		Body:    conceptBody(sources),
		Path:    bundle.DraftPath("knowledge-up-front"),
	}
}

// The page every other test breaks has to pass, or the tests below prove
// nothing about the gate.
func TestAGoodConceptPassesTheMechanicalGates(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	if problems := bundle.CheckDraft(page); len(problems) != 0 {
		t.Fatalf("a page that follows the standard was rejected: %v", problems)
	}
}

func TestOneSourceIsASummaryNotAConcept(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Sources = page.Sources[:1]
	rules := rulesOf(bundle.CheckDraft(page))
	if !rules[RuleSources] {
		t.Fatalf("a single-source page passed: %v", rules)
	}
}

func TestASourceThatDoesNotExistIsRejected(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Sources = []string{SourcePath(sources[0]), "sources/no-such-material.md"}
	rules := rulesOf(bundle.CheckDraft(page))
	if !rules[RuleSources] {
		t.Fatalf("a page citing a missing source passed: %v", rules)
	}
}

// The sources field alone is not a citation: the body has to point at the page,
// or the claim and its evidence are only adjacent.
func TestASourceThatIsNeverLinkedIsRejected(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Body = strings.ReplaceAll(page.Body, "- ["+"素材 B"+"]", "- 素材 B (没有链接)")
	rules := rulesOf(bundle.CheckDraft(page))
	if !rules[RuleCitations] {
		t.Fatalf("an uncited source passed: %v", rules)
	}
}

func TestABrokenLinkIsRejected(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Body += "\n参见 [不存在的页](/concepts/no-such-page.md)。\n"
	rules := rulesOf(bundle.CheckDraft(page))
	if !rules[RuleLinks] {
		t.Fatalf("a broken link passed: %v", rules)
	}
}

func TestAMissingSectionIsRejected(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Body = strings.Replace(page.Body, "## 代价与边界", "## 代价", 1)
	rules := rulesOf(bundle.CheckDraft(page))
	if !rules[RuleShape] {
		t.Fatalf("a page without the fixed skeleton passed: %v", rules)
	}
}

func TestAPageOutsideTheLengthBoundsIsRejected(t *testing.T) {
	bundle, sources := draftBundle(t)
	short := draftPage(t, bundle, sources)
	short.Body = "**一句话**：太短。\n\n## 解决什么问题\n\n## 怎么做\n\n## 代价与边界\n\n## 已知分歧\n\n## 相关\n"
	if rules := rulesOf(bundle.CheckDraft(short)); !rules[RuleLength] {
		t.Fatalf("a page under the floor passed: %v", rules)
	}
	long := draftPage(t, bundle, sources)
	long.Body = long.Body + "\n" + strings.Repeat("这一段是凑长度用的废话。", 200) + "\n"
	if rules := rulesOf(bundle.CheckDraft(long)); !rules[RuleLength] {
		t.Fatalf("a page over the ceiling passed: %v", rules)
	}
}

func TestAnUnknownConfidenceIsRejected(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	// The standard document says single-source; the bundle's vocabulary has no
	// such value. The gate has to refuse it rather than pass it through.
	page.Confidence = "single-source"
	if rules := rulesOf(bundle.CheckDraft(page)); !rules[RuleShape] {
		t.Fatalf("an unknown confidence value passed: %v", rules)
	}
}

func rulesOf(problems []Problem) map[string]bool {
	rules := make(map[string]bool, len(problems))
	for _, problem := range problems {
		rules[problem.Rule] = true
	}
	return rules
}

// A draft is written, read back as a concept, and moved into concepts/ without
// losing anything but its directory.
func TestADraftCanBeWrittenAndPromoted(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	rel, err := bundle.WriteDraft("knowledge-up-front", page)
	if err != nil {
		t.Fatalf("write draft: %v", err)
	}
	if rel != "drafts/knowledge-up-front.md" {
		t.Fatalf("draft path = %q", rel)
	}
	written, err := bundle.Read(rel)
	if err != nil {
		t.Fatalf("read draft: %v", err)
	}
	if written.Kind != KindConcept {
		t.Fatalf("draft kind = %q", written.Kind)
	}
	// Drafts are not part of the library yet: the page list and the status line
	// must not count them.
	if pages, err := bundle.Pages(); err != nil || len(pages) != 2 {
		t.Fatalf("pages = %d (%v), want the two sources only", len(pages), err)
	}

	promoted, err := bundle.Promote(rel)
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if promoted != "concepts/knowledge-up-front.md" {
		t.Fatalf("promoted to %q", promoted)
	}
	if bundle.Exists(rel) {
		t.Fatal("the draft survived promotion")
	}
	if problems := bundle.CheckDraft(page); len(problems) != 0 {
		t.Fatalf("the promoted page no longer passes: %v", problems)
	}
}

// Two concepts with the same title are two pages, not one overwritten twice.
func TestASecondDraftWithTheSameSlugGetsItsOwnFile(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	first, err := bundle.WriteDraft("knowledge-up-front", page)
	if err != nil {
		t.Fatalf("write first: %v", err)
	}
	second, err := bundle.WriteDraft("knowledge-up-front", page)
	if err != nil {
		t.Fatalf("write second: %v", err)
	}
	if first == second {
		t.Fatalf("the second draft overwrote the first: %q", first)
	}
}

// A Chinese title has no ASCII to keep, so the slug comes from the model's own
// suggestion; a suggestion that is unusable falls back instead of losing the page.
func TestSlugForKeepsWhatIsReadable(t *testing.T) {
	cases := map[string]string{
		"Local LLM / Inference": "local-llm-inference",
		"  agent memory  ":      "agent-memory",
		"知识前置":                  "",
		"a__b--c":               "a-b-c",
	}
	for input, want := range cases {
		if got := SlugFor(input); got != want {
			t.Errorf("SlugFor(%q) = %q, want %q", input, got, want)
		}
	}
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Title = "知识前置"
	rel, err := bundle.WriteDraft("知识前置", page)
	if err != nil {
		t.Fatalf("write draft with an unusable slug: %v", err)
	}
	if !strings.HasPrefix(rel, "drafts/draft-") {
		t.Fatalf("fallback path = %q", rel)
	}
}

// Opening a bundle makes the drafts directory, because the loop assumes it can
// write there without creating it first.
func TestOpenCreatesTheDraftsDirectory(t *testing.T) {
	bundle, _ := draftBundle(t)
	if !bundle.Exists(DirDrafts) {
		t.Fatal("the drafts directory was not created")
	}
}

// The threshold and the dimension weights live in config_template.yaml, and the
// page standard describes the same numbers in prose. They drifted once already
// (8.5 out of ten against 80 out of a hundred), which makes every later
// argument about a page's score ambiguous. This test pins the two together.
func TestTheShippedThresholdIsTheOneTheStandardDescribes(t *testing.T) {
	var config struct {
		Loop struct {
			Threshold int `yaml:"threshold"`
			Weights   map[string]int
			Scale     map[string]int
		} `yaml:"loop"`
	}
	if err := yaml.Unmarshal([]byte(defaultConfig), &config); err != nil {
		t.Fatalf("parse config_template.yaml: %v", err)
	}
	if config.Loop.Threshold != 80 {
		t.Fatalf("threshold = %d, want 80 (the standard's hundred-point scale)", config.Loop.Threshold)
	}
	total := 0
	for dimension, weight := range config.Loop.Weights {
		if weight <= 0 {
			t.Fatalf("weight for %s = %d", dimension, weight)
		}
		total += weight
	}
	if len(config.Loop.Weights) != 5 {
		t.Fatalf("%d dimensions, want five", len(config.Loop.Weights))
	}
	if total != 100 {
		t.Fatalf("weights add up to %d, want 100 so a total score is a percentage", total)
	}
	if len(config.Loop.Scale) != 5 {
		t.Fatalf("%d bands, want five", len(config.Loop.Scale))
	}
	for band, score := range config.Loop.Scale {
		if score < 0 || score > 100 {
			t.Fatalf("band %s scores %d, outside the hundred-point scale", band, score)
		}
	}
	if config.Loop.Scale["clean"] != 100 || config.Loop.Scale["fatal"] != 0 {
		t.Fatalf("clean/fatal = %d/%d, want 100/0", config.Loop.Scale["clean"], config.Loop.Scale["fatal"])
	}
}

// The standard is the document a person reads before arguing with the gate, so
// a value in it that the code rejects sends them down a dead end.
func TestTheStandardNamesOnlyConfidencesTheBundleKnows(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "wiki-standard.md"))
	if err != nil {
		t.Skip("the standard is not in this checkout")
	}
	known := []Confidence{ConfidenceUnverified, ConfidenceLikely, ConfidenceVerified, ConfidenceDisputed}
	for _, line := range strings.Split(string(text), "\n") {
		if !strings.HasPrefix(line, "confidence:") {
			continue
		}
		values := strings.Split(strings.TrimPrefix(line, "confidence:"), "|")
		for _, value := range values {
			candidate := Confidence(strings.TrimSpace(value))
			found := false
			for _, allowed := range known {
				if candidate == allowed {
					found = true
				}
			}
			if !found {
				t.Fatalf("the standard offers confidence %q, which CheckDraft rejects", candidate)
			}
		}
	}
}

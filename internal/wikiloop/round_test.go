package wikiloop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motty/internal/wiki"
)

// scriptedModel answers by looking at which question was asked. That is enough
// to drive the whole loop without a provider: the loop's contract is "one
// prompt in, one answer out", and this is the smallest thing that satisfies it.
type scriptedModel struct {
	extract func(source string) (string, error)
	selectT func(candidates string) (string, error)
	write   func(page string) (string, error)
	review  func(prompt string) (string, error)

	prompts []string
	calls   int
	// cost is what every answer claims to have used.
	cost int
	// stage is the last question asked, and repairing says the current one is
	// the same question asked again.
	stage     string
	repairing bool
}

func (model *scriptedModel) Complete(_ context.Context, prompt Prompt) (Answer, error) {
	model.calls++
	model.prompts = append(model.prompts, prompt.System+"\n---\n"+prompt.User)
	// A repair prompt is the same question asked again, so it goes back to the
	// stage that asked it rather than being mistaken for a new kind of question.
	if strings.Contains(prompt.System, "你上一次的输出不是合法的 JSON") {
		model.repairing = true
		defer func() { model.repairing = false }()
	}
	stage := model.stage
	if !model.repairing {
		switch {
		case strings.Contains(prompt.System, "这一步只做抽取"):
			stage = "extract"
		case strings.Contains(prompt.System, "排下一轮要写的页"):
			stage = "select"
		case strings.Contains(prompt.System, "逐条核对下面列出的 6 条结论"):
			stage = "review"
		default:
			stage = "write"
		}
		model.stage = stage
	}
	var (
		text string
		err  error
	)
	switch stage {
	case "extract":
		text, err = model.extract(prompt.User)
	case "select":
		text, err = model.selectT(prompt.User)
	case "review":
		if model.review == nil {
			text = `{"checks":[{"verdict":"found","source":"sources/a.md","why":"原文有"},` +
				`{"verdict":"found","source":"sources/a.md","why":"原文有"},` +
				`{"verdict":"found","source":"sources/a.md","why":"原文有"},` +
				`{"verdict":"found","source":"sources/a.md","why":"原文有"},` +
				`{"verdict":"found","source":"sources/a.md","why":"原文有"},` +
				`{"verdict":"found","source":"sources/a.md","why":"原文有"}],"fabricated":false}`
		} else {
			text, err = model.review(prompt.User)
		}
	default:
		text, err = model.write(prompt.User)
	}
	if err != nil {
		return Answer{}, err
	}
	return Answer{Text: text, Input: model.cost, Output: model.cost}, nil
}

func loopBundle(t *testing.T, count int) (*wiki.Bundle, []string) {
	t.Helper()
	bundle, err := wiki.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}
	now := time.Now()
	paths := make([]string, 0, count)
	for index := 0; index < count; index++ {
		page := wiki.Page{
			Kind: wiki.KindSource, Title: "素材" + string(rune('A'+index)),
			Origin: "note", Published: now, Updated: now,
			Body: "这一段素材讲的是把语料提前蒸馏成带出处的知识库，问答时只读挂载。" +
				"每一处结论都要指回原文，冲突的两边都保留。\n",
		}
		rel, err := bundle.Write(page)
		if err != nil {
			t.Fatalf("write source: %v", err)
		}
		paths = append(paths, rel)
	}
	return bundle, paths
}

func extractionJSON(concept string) string {
	return `{"claims":[{"text":"知识前置比反复检索便宜","quote":"把语料提前蒸馏"}],` +
		`"concepts":[{"title":"` + concept + `","slug":"knowledge-up-front","why":"多篇素材都在讲它"}]}`
}

func tasksJSON(sources ...string) string {
	quoted := make([]string, 0, len(sources))
	for _, source := range sources {
		quoted = append(quoted, `"`+source+`"`)
	}
	return `{"tasks":[{"title":"知识前置","slug":"knowledge-up-front","action":"new","path":"",` +
		`"sources":[` + strings.Join(quoted, ",") + `],"angle":"为什么先蒸馏再提问"}]}`
}

// conceptMarkdown is a page that passes every mechanical gate.
func conceptMarkdown(sources []string) string {
	var body strings.Builder
	body.WriteString("---\ntype: Concept\ntitle: 知识前置\n")
	body.WriteString("sources:\n")
	for _, source := range sources {
		body.WriteString("  - " + source + "\n")
	}
	body.WriteString("tags: [知识管理]\nconfidence: likely\n---\n\n")
	body.WriteString("**一句话**：把素材提前压成带出处的页，胜过每次提问重新读一遍原文。\n\n")
	body.WriteString("## 解决什么问题\n\n同一批材料被反复追问时，每次重新检索原文既慢又贵，同一处结论还会被反复推理、")
	body.WriteString("反复出错。把理解工作前置一次，后面的问题只付查询的钱，而且答案能指回原文。")
	body.WriteString("这一段的长度是为了让整页越过标准的 300 字下限，不是为了凑字数：任何一条结论，")
	body.WriteString("展开说清前因后果都不止这么几个字。\n\n")
	body.WriteString("## 怎么做\n\n抽取、选题、写作、评审四段分开，每段只回答一个问题。")
	body.WriteString("写作是整页重写，不许追加，因为追加会让页面变成历次观点的沉积层。\n\n")
	body.WriteString("## 代价与边界\n\n建库要一次性的模型开销，材料常变时这笔钱摊不回来。冲突页要人工看。\n\n")
	body.WriteString("## 已知分歧\n\n暂无。\n\n")
	body.WriteString("## 相关\n\n")
	for _, source := range sources {
		body.WriteString("- [" + source + "](/" + source + ")\n")
	}
	return body.String()
}

// The happy path: two sources become one task, one page, one draft.
func TestARoundWritesThePageItFoundMissing(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := &scriptedModel{
		cost:    100,
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Sources) != 2 {
		t.Fatalf("read %d sources, want 2", len(report.Sources))
	}
	if len(report.Tasks) != 1 {
		t.Fatalf("wrote %d pages, want 1: %+v", len(report.Tasks), report.Tasks)
	}
	task := report.Tasks[0]
	if task.Draft != "drafts/knowledge-up-front.md" {
		t.Fatalf("draft = %q", task.Draft)
	}
	if len(task.Problems) != 0 {
		t.Fatalf("a page that follows the standard was refused: %v", task.Problems)
	}
	if !report.Ready() {
		t.Fatal("the report says the round is not ready although nothing failed")
	}
	if report.Promoted != 0 {
		t.Fatal("a page was promoted without a review score")
	}
	if report.Input == 0 || report.Output == 0 {
		t.Fatal("the round recorded no token usage")
	}
	// The page is on disk and not in the library: that is the whole point of a
	// draft, and it is what makes the review step meaningful.
	if !bundle.Exists(task.Draft) {
		t.Fatal("the draft was not written")
	}
	if pages, _ := bundle.PagesOf(wiki.KindConcept); len(pages) != 0 {
		t.Fatalf("%d concepts appeared without promotion", len(pages))
	}
}

// A task citing one source is not a concept, whoever proposed it.
func TestASingleSourceTaskIsNotWritten(t *testing.T) {
	bundle, sources := loopBundle(t, 1)
	model := &scriptedModel{
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Tasks) != 0 {
		t.Fatalf("a single-source task was written: %+v", report.Tasks)
	}
	if report.Stopped == "" {
		t.Fatal("the round stopped silently instead of saying why")
	}
}

// A page can be structurally fine to look at and still be refused by the gates;
// it stays a draft, and the report says which gate refused it.
func TestAPageWithoutTheSkeletonStaysADraftWithProblems(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := &scriptedModel{
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write: func(string) (string, error) {
			return "---\ntype: Concept\ntitle: 知识前置\nconfidence: likely\n---\n\n太短了。\n", nil
		},
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Tasks) != 1 {
		t.Fatalf("tasks = %+v", report.Tasks)
	}
	task := report.Tasks[0]
	if len(task.Problems) == 0 {
		t.Fatal("a page with no sections and no sources passed the gates")
	}
	if task.Draft == "" || !bundle.Exists(task.Draft) {
		t.Fatal("the refused page was not kept as a draft")
	}
	if report.Ready() {
		t.Fatal("the report calls a refused page ready")
	}
}

// The budget stops the round instead of letting it run up a bill nobody agreed
// to, and the sources it did not read say so.
func TestTheBudgetStopsTheRound(t *testing.T) {
	bundle, sources := loopBundle(t, 3)
	model := &scriptedModel{
		cost:    100,
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model, Budget: 250})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if model.calls > 3 {
		t.Fatalf("%d calls were made past a 250-token budget", model.calls)
	}
	skipped := 0
	for _, source := range report.Sources {
		if source.Skipped != "" {
			skipped++
		}
	}
	if skipped == 0 {
		t.Fatalf("nothing was marked as skipped: %+v", report.Sources)
	}
}

// A review is a paid call. Once the budget is gone, no further model call may
// happen, and the draft must say why it was not reviewed.
func TestTheBudgetStopsReviewToo(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := &scriptedModel{
		cost:    100,
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	// Each call books Input+Output = 200. Two extractions, one selection and
	// one write spend exactly 800; the budget stops the review at that point.
	report, err := Run(context.Background(), Config{
		Bundle: bundle, Model: model, Budget: 800, Review: true,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if model.calls != 4 {
		t.Fatalf("%d model calls were made; expected 2 extractions, 1 selection, 1 write", model.calls)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Score != nil {
		t.Fatalf("a review happened after the budget was spent: %+v", report.Tasks)
	}
	if report.Tasks[0].Held == "" {
		t.Fatal("the unreviewed draft does not say why it was held")
	}
	if report.Promoted != 0 {
		t.Fatal("a page was promoted without a review")
	}
}

// A model that answers in prose gets one chance to answer in JSON. The mistake
// is worth a retry, not a lost source.
func TestAnAnswerThatIsNotJSONIsRetriedOnce(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	attempts := 0
	model := &scriptedModel{
		extract: func(string) (string, error) {
			attempts++
			if attempts == 1 {
				return "好的，这篇素材讲了知识前置。", nil
			}
			return extractionJSON("知识前置"), nil
		},
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, source := range report.Sources {
		if source.Error != "" {
			t.Fatalf("a retried source was reported as failed: %+v", source)
		}
	}
	if len(report.Tasks) != 1 {
		t.Fatalf("the round produced %d pages after a retry", len(report.Tasks))
	}
	if _, err := os.Stat(filepath.Join(bundle.Root(), wiki.DirMeta, "rejected")); !os.IsNotExist(err) {
		t.Fatal("a repaired answer was still filed as rejected")
	}
}

// An answer that stays unreadable loses the source and keeps the evidence of why.
func TestAnUnreadableAnswerIsKeptForInspection(t *testing.T) {
	bundle, _ := loopBundle(t, 1)
	model := &scriptedModel{
		extract: func(string) (string, error) { return "始终是散文。", nil },
		selectT: func(string) (string, error) { return `{"tasks":[]}`, nil },
		write:   func(string) (string, error) { return "", nil },
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Sources) != 1 || report.Sources[0].Error == "" {
		t.Fatalf("the failure was not reported: %+v", report.Sources)
	}
	entries, err := os.ReadDir(filepath.Join(bundle.Root(), wiki.DirMeta, "rejected"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("the unusable answer was not kept: %v", err)
	}
}

// A source already read is not read (or paid for) again.
func TestAnUnchangedSourceIsNotReadTwice(t *testing.T) {
	bundle, sources := loopBundle(t, 1)
	model := &scriptedModel{
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	if _, err := Run(context.Background(), Config{Bundle: bundle, Model: model}); err != nil {
		t.Fatalf("first round: %v", err)
	}
	second, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("second round: %v", err)
	}
	if len(second.Sources) != 0 {
		t.Fatalf("the same source was read again: %+v", second.Sources)
	}
	if second.Stopped == "" {
		t.Fatal("an empty round did not say it was empty")
	}
	if second.Round != 2 {
		t.Fatalf("second round numbered %d", second.Round)
	}
}

// With promotion switched on, a page that passes the gates leaves drafts/ and
// becomes part of the library.
func TestPromotionMovesACleanPageIntoTheLibrary(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := &scriptedModel{
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(context.Background(), Config{
		Bundle: bundle, Model: model, PromoteOnMechanical: true,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.Promoted != 1 {
		t.Fatalf("promoted %d pages: %+v", report.Promoted, report.Tasks)
	}
	if !bundle.Exists("concepts/knowledge-up-front.md") {
		t.Fatal("the promoted page is not in concepts/")
	}
	if report.Tasks[0].Draft != "" && bundle.Exists(report.Tasks[0].Draft) {
		t.Fatal("the draft survived promotion")
	}
}

// A model cannot use "update" to point at a file outside the bundle: the
// task is dropped, and the outside file is never read into a prompt.
func TestAnUpdatePathOutsideTheBundleIsDropped(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	secret := filepath.Join(filepath.Dir(bundle.Root()), "secret.md")
	marker := "这段是绝不该被读进提示词的机密内容"
	if err := os.WriteFile(secret, []byte("---\ntype: Concept\ntitle: 外部\nconfidence: likely\n---\n\n"+marker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	quoted := make([]string, 0, len(sources))
	for _, source := range sources {
		quoted = append(quoted, `"`+source+`"`)
	}
	answer := `{"tasks":[{"title":"知识前置","slug":"knowledge-up-front","action":"update",` +
		`"path":"../secret.md","sources":[` + strings.Join(quoted, ",") + `],"angle":"更新"}]}`
	model := &scriptedModel{
		cost:    100,
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return answer, nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Tasks) != 0 {
		t.Fatalf("an update outside the bundle was written: %+v", report.Tasks)
	}
	if report.Stopped == "" {
		t.Fatal("the round stopped silently instead of saying why")
	}
	for _, prompt := range model.prompts {
		if strings.Contains(prompt, marker) {
			t.Fatal("a file outside the bundle was read into a prompt")
		}
	}
}

// usableSources must not let a citation walk out of the bundle: SourcePath
// only cleans the path, so the bundle's own boundary check is what rejects it.
func TestUsableSourcesRejectsAnEscapingPath(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	kept := usableSources(bundle, []string{"sources/../../../xxx", sources[0], sources[1]})
	if len(kept) != 2 {
		t.Fatalf("kept = %v, want only the two real sources", kept)
	}
	for _, path := range kept {
		if strings.Contains(path, "..") {
			t.Fatalf("an escaping source survived: %q", path)
		}
	}
}

// A reader who stops a round gets an account that says so, and no commit:
// stopping is not a request to publish what was written so far.
func TestAStoppedRoundSaysSoAndDoesNotCommit(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	ctx, cancel := context.WithCancel(context.Background())
	model := &scriptedModel{
		cost: 100,
		extract: func(string) (string, error) {
			cancel()
			return extractionJSON("知识前置"), nil
		},
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(ctx, Config{Bundle: bundle, Model: model, Commit: true})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(report.Stopped, "用户停止") {
		t.Fatalf("Stopped = %q, want the reader's stop", report.Stopped)
	}
	if report.Commit.Hash != "" || report.Commit.Skipped != "用户停止，未提交" {
		t.Fatalf("commit = %+v, want no commit and an explicit skip", report.Commit)
	}
	if report.Ready() {
		t.Fatal("a round the reader stopped is reported as ready")
	}
}

// The report is written where a person can read it, under the round's number.
func TestTheRoundLeavesAReport(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := &scriptedModel{
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return conceptMarkdown(sources), nil },
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	path := filepath.Join(bundle.Root(), wiki.DirMeta, "rounds", "0001.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no report at %s: %v", path, err)
	}
	if report.Summary() == "" {
		t.Fatal("the report has no summary")
	}
}

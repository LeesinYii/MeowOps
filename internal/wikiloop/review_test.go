package wikiloop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motty/internal/wiki"
)

// reviewedConceptMarkdown is a page that can actually clear the score gate:
// every section points back at both sources, so information gain and references
// are earned rather than assumed.
func reviewedConceptMarkdown(sources []string) string {
	link := "[" + filepath.Base(sources[0]) + "](/" + sources[0] + ") 与 [" +
		filepath.Base(sources[1]) + "](/" + sources[1] + ")"
	var body strings.Builder
	body.WriteString("---\ntype: Concept\ntitle: 知识前置\nsources:\n")
	for _, source := range sources {
		body.WriteString("  - " + source + "\n")
	}
	body.WriteString("tags: [知识管理]\nconfidence: likely\n---\n\n")
	body.WriteString("**一句话**：把素材提前压成带出处的页，胜过每次提问重新读一遍原文。\n\n")
	body.WriteString("## 解决什么问题\n\n")
	fmt.Fprintf(&body, "同一批材料被反复追问时，重新检索原文既慢又贵，%s 都指出这一点。", link)
	body.WriteString("把理解工作前置一次，后面的问题只付查询的钱，而且答案能指回原文。反复推理会在同一处反复出错，")
	body.WriteString("而预先核对过的页只要维护一次。这一段的长度是为了让整页越过标准的 300 字下限。\n\n")
	body.WriteString("## 怎么做\n\n")
	fmt.Fprintf(&body, "抽取、选题、写作、评审四段分开，%s 都要求每段只回答一个问题。", link)
	body.WriteString("写作是整页重写，不许追加，因为追加会让页面变成历次观点的沉积层。评审要另开一个上下文，")
	body.WriteString("只看页面和被引的原文，不看写手的推理，否则自审的盲区会稳定地给错处打高分。\n\n")
	body.WriteString("## 代价与边界\n\n")
	fmt.Fprintf(&body, "建库要一次性的模型开销，材料常变时这笔钱摊不回来；%s 都写明了这个边界。", link)
	body.WriteString("冲突页要人工看，检索式提问仍然要保留。评分阈值和权重是我们自己拍的，没有独立基准，")
	body.WriteString("要靠两批对比才能校准，别指望一次调准。\n\n")
	body.WriteString("## 已知分歧\n\n")
	fmt.Fprintf(&body, "一种做法是每次都读原文，另一种是先蒸馏成页；%s 各执一词。", link)
	body.WriteString("这里按后一种实现，但保留前一种的开销数字，方便日后重算。若材料变化频繁，")
	body.WriteString("蒸馏的优势就不成立，这一点在原文里也没有争议。\n\n")
	body.WriteString("## 相关\n\n")
	for _, source := range sources {
		body.WriteString("- [" + source + "](/" + source + ")\n")
	}
	return body.String()
}

func reviewingModel(sources []string, answer func(string) (string, error)) *scriptedModel {
	return &scriptedModel{
		cost:    100,
		extract: func(string) (string, error) { return extractionJSON("知识前置"), nil },
		selectT: func(string) (string, error) { return tasksJSON(sources...), nil },
		write:   func(string) (string, error) { return reviewedConceptMarkdown(sources), nil },
		review:  answer,
	}
}

// A score is not a decoration: only a page that passed both the mechanical
// gates and the review leaves drafts/. The frontmatter says who checked it.
func TestAnUnknownVerdictIsMissingNotFound(t *testing.T) {
	for _, value := range []string{"ok", "yes", "found-ish", ""} {
		if got := normalizeReviewVerdict(value); got != "missing" {
			t.Fatalf("normalizeReviewVerdict(%q) = %q, want missing", value, got)
		}
	}
	if got := normalizeReviewVerdict("Paraphrased"); got != "paraphrased" {
		t.Fatalf("normalizeReviewVerdict(Paraphrased) = %q", got)
	}
}

func TestAReviewedRoundPromotesOnlyThePagesThatPass(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := reviewingModel(sources, nil)
	report, err := Run(context.Background(), Config{
		Bundle: bundle, Model: model, Review: true, Reviewer: "test-reviewer",
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Score == nil {
		t.Fatalf("the page was not reviewed: %+v", report.Tasks)
	}
	score := report.Tasks[0].Score
	if !score.Pass {
		t.Fatalf("a page citing both sources in every section scored %d: %+v", score.Total, score.Dimensions)
	}
	if report.Promoted != 1 || report.Tasks[0].Promoted != "concepts/knowledge-up-front.md" {
		t.Fatalf("the passing page was not promoted: %+v", report.Tasks)
	}
	page, err := bundle.Read("concepts/knowledge-up-front.md")
	if err != nil {
		t.Fatalf("read promoted page: %v", err)
	}
	if page.Score != score.Total || page.Round != 1 || page.ReviewedBy != "test-reviewer" {
		t.Fatalf("frontmatter does not record the review: %+v", page)
	}
	if bundle.Exists("drafts/knowledge-up-front.md") {
		t.Fatal("the promoted draft survived")
	}
	if report.Commit.Hash != "" {
		t.Fatalf("a round that was not asked to commit did: %+v", report.Commit)
	}
}

// The reviewer only sees the page and the material it cites. If the writer's
// prompt were in there, the second reader would be grading the instructions.
func TestTheReviewerNeverSeesTheWritersPrompt(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := reviewingModel(sources, nil)
	if _, err := Run(context.Background(), Config{Bundle: bundle, Model: model, Review: true}); err != nil {
		t.Fatalf("run: %v", err)
	}
	var review string
	for _, prompt := range model.prompts {
		if strings.Contains(prompt, "逐条核对下面列出的 6 条结论") {
			review = prompt
		}
	}
	if review == "" {
		t.Fatal("no review question was asked")
	}
	for _, forbidden := range []string{"你在写一个知识库的概念页", "这一步只做抽取", "排下一轮要写的页"} {
		if strings.Contains(review, forbidden) {
			t.Fatalf("the reviewer saw another stage's instruction: %s", forbidden)
		}
	}
	if !strings.Contains(review, sources[0]) || !strings.Contains(review, sources[1]) {
		t.Fatal("the reviewer did not get the cited material")
	}
}

// Fabrication is a verdict, not a deduction: a page with a perfect score on
// the other four dimensions still stays a draft.
func TestFabricationHoldsThePageAndRaisesARedFlag(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	model := reviewingModel(sources, func(string) (string, error) {
		return `{"checks":[{"verdict":"found","source":"sources/a.md","why":"有"},` +
			`{"verdict":"found","source":"sources/a.md","why":"有"},` +
			`{"verdict":"found","source":"sources/a.md","why":"有"},` +
			`{"verdict":"found","source":"sources/a.md","why":"有"},` +
			`{"verdict":"found","source":"sources/a.md","why":"有"},` +
			`{"verdict":"invented","source":"sources/a.md","why":"原文没有"}],"fabricated":true}`, nil
	})
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model, Review: true})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.Promoted != 0 || report.Tasks[0].Promoted != "" {
		t.Fatalf("a fabricated page was promoted: %+v", report.Tasks)
	}
	if !report.Tasks[0].Score.Fabricated || report.Tasks[0].Score.Pass {
		t.Fatalf("fabrication was not recorded: %+v", report.Tasks[0].Score)
	}
	if len(report.RedFlags) == 0 || !strings.Contains(report.RedFlags[0], "人工看一眼") {
		t.Fatalf("no red flag for fabrication: %v", report.RedFlags)
	}
	if !bundle.Exists("drafts/knowledge-up-front.md") {
		t.Fatal("the refused page was not kept for inspection")
	}
}

// A batch that lost more than a third of its work cannot promote the pages
// that survived: the library would silently be presented as complete.
func TestABrokenBatchPromotesNothing(t *testing.T) {
	bundle, sources := loopBundle(t, 4)
	model := reviewingModel(sources, nil)
	model.extract = func(prompt string) (string, error) {
		if strings.Contains(prompt, sources[2]) || strings.Contains(prompt, sources[3]) {
			return "", fmt.Errorf("读不出来")
		}
		return extractionJSON("知识前置"), nil
	}
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model, Review: true})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.Promoted != 0 {
		t.Fatalf("a batch with half its sources missing promoted %d pages", report.Promoted)
	}
	if report.Tasks[0].Score != nil && report.Tasks[0].Score.Pass && report.Tasks[0].Held == "" {
		t.Fatal("the page was held, but the report does not say why")
	}
	if !strings.Contains(report.Stopped, "三分之一") {
		t.Fatalf("the report does not explain the hold: %q", report.Stopped)
	}
}

// Two rounds of the same failure is not a page problem; it is a signal to
// look at the standard or the material.
func TestAConceptFailingTwiceIsFlaggedForAHuman(t *testing.T) {
	bundle, sources := loopBundle(t, 2)
	previous := Report{Round: 1, Tasks: []TaskResult{{Title: "知识前置", Slug: "knowledge-up-front", Held: "上次没过"}}}
	data, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(bundle.Root(), wiki.DirMeta, "rounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0001.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	model := reviewingModel(sources, func(string) (string, error) {
		return `{"checks":[],"fabricated":true}`, nil
	})
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model, Review: true})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	found := false
	for _, flag := range report.RedFlags {
		if strings.Contains(flag, "连续两轮") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no flag for a concept failing twice: %v", report.RedFlags)
	}
}

// When a library lives in git, one round is one commit, and the commit names
// only the files the round wrote.
func TestARoundCommitsItselfOnce(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	bundle, err := wiki.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var sources []string
	for index := 0; index < 2; index++ {
		page := wiki.Page{Kind: wiki.KindSource, Title: fmt.Sprintf("素材%d", index),
			Origin: "note", Updated: now, Body: "把语料提前蒸馏成带出处的知识库，答案能指回原文。\n"}
		rel, err := bundle.Write(page)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, rel)
	}
	model := reviewingModel(sources, nil)
	report, err := Run(context.Background(), Config{Bundle: bundle, Model: model, Review: true, Commit: true})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.Commit.Error != "" || report.Commit.Hash == "" {
		t.Fatalf("no commit: %+v", report.Commit)
	}
	out, err := exec.Command("git", "-C", root, "show", "--pretty=format:%s", "--name-only", report.Commit.Hash).Output()
	if err != nil {
		t.Fatalf("git show: %v", err)
	}
	if !strings.Contains(string(out), "concepts/knowledge-up-front.md") {
		t.Fatalf("the commit did not include the promoted page:\n%s", out)
	}
	// The report on disk names the same commit that the log shows.
	saved, err := os.ReadFile(filepath.Join(root, wiki.DirMeta, "rounds", "0001.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), report.Commit.Hash) {
		t.Fatal("the saved report does not name the commit")
	}
}

package wiki

import (
	"os"
	"strings"
	"testing"
)

func goodReview() Review {
	checks := make([]ClaimCheck, 6)
	for index := range checks {
		checks[index] = ClaimCheck{Verdict: "found", Source: "sources/a.md"}
	}
	return Review{Checks: checks, Reviewer: "review-model"}
}

// A page that passes every gate but has no cross-source sentences has no
// information gain: it is six paragraphs of one source at a time. The score
// must say so rather than reward its length.
func TestGainCountsClaimsNotCharacters(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	score := bundle.ScoreDraft(page, goodReview(), nil)

	gain := findDimension(score, "gain")
	if gain == nil {
		t.Fatal("no gain dimension")
	}
	if gain.Score != 0 {
		t.Fatalf("gain = %d for a page whose sentences each cite one source", gain.Score)
	}
	if !strings.Contains(gain.Explain, "0/") {
		t.Fatalf("the explanation hides the count: %s", gain.Explain)
	}
	if score.Pass {
		t.Fatalf("a page with no information gain scored %d and passed", score.Total)
	}
}

func TestACrossSourceSentenceEarnsGain(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Body = strings.Replace(page.Body, "两次追问", "两次追问", 1) // keep the fixture honest
	// Two of the body's sentences now cite both sources in the same sentence.
	page.Body = strings.Replace(page.Body, "每次重新检索原文既慢又贵，而且同一处结论会被反复推理、反复出错。",
		"每次重新检索原文既慢又贵，["+sources[0]+"](/"+sources[0]+") 与 ["+sources[1]+"](/"+sources[1]+") 都指出同一处结论会被反复推理、反复出错。", 1)
	page.Body = strings.Replace(page.Body, "抽取阶段每篇素材配一个读取器，产出断言与出处；选题阶段合并候选，去掉只出现一次的；",
		"抽取阶段每篇素材配一个读取器，["+sources[0]+"](/"+sources[0]+") 与 ["+sources[1]+"](/"+sources[1]+") 都要求产出断言与出处；选题阶段合并候选，去掉只出现一次的；", 1)
	page.Body = strings.Replace(page.Body, "建库要一次性的模型开销，材料常变时这笔钱摊不回来。冲突页要人工看一眼。",
		"建库要一次性的模型开销，["+sources[0]+"](/"+sources[0]+") 与 ["+sources[1]+"](/"+sources[1]+") 都写明材料常变时这笔钱摊不回来。冲突页要人工看一眼。", 1)
	score := bundle.ScoreDraft(page, goodReview(), nil)
	gain := findDimension(score, "gain")
	if gain == nil || gain.Score == 0 {
		t.Fatalf("cross-source sentences earned no gain: %+v", gain)
	}
}

// A paraphrase is not a fabrication. The reviewer's reason is kept so a later
// calibration can tell "the words differ" from "the fact is missing".
func TestParaphrasesCountAsTraceableButMissingIsDeducted(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)

	paraphrased := goodReview()
	paraphrased.Checks[0].Verdict = "paraphrased"
	trace := findDimension(bundle.ScoreDraft(page, paraphrased, nil), "traceability")
	if trace == nil || trace.Score != 100 {
		t.Fatalf("a paraphrase lost full traceability: %+v", trace)
	}

	missing := goodReview()
	missing.Checks[0].Verdict = "missing"
	missing.Checks[1].Verdict = "missing"
	trace = findDimension(bundle.ScoreDraft(page, missing, nil), "traceability")
	if trace == nil || trace.Score >= 100 {
		t.Fatalf("two missing claims were not deducted: %+v", trace)
	}
}

// An invented claim vetoes the whole page even if every other dimension is
// perfect, and the report says so in the score itself.
func TestFabricationVetoesTheScore(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	review := Review{Fabricated: true, Checks: goodReview().Checks}
	review.Checks[0].Verdict = "invented"
	score := bundle.ScoreDraft(page, review, nil)
	if score.Pass || !score.Fabricated {
		t.Fatalf("a fabricated page passed: %+v", score)
	}
	if findDimension(score, "traceability").Score != 0 {
		t.Fatal("fabrication did not zero traceability")
	}
}

// A page that restates an existing one is marked for merging, and the score
// says which page it looks like.
func TestADuplicateIsMarkedForMerging(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	other := page
	other.Path = "concepts/knowledge-up-front.md"
	score := bundle.ScoreDraft(page, goodReview(), []Page{other})
	if !score.Merge || score.Pass {
		t.Fatalf("a duplicate was not marked for merging: %+v", score)
	}
	distinct := findDimension(score, "distinctness")
	if distinct == nil || !strings.Contains(distinct.Explain, other.Title) {
		t.Fatalf("the score does not name what it looks like: %+v", distinct)
	}
}

// The frontmatter fields a reviewer writes must survive being saved and read.
func TestScoreFieldsRoundTrip(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	page.Score = 87
	page.Round = 4
	page.ReviewedBy = "model-a"
	rel, err := bundle.WriteDraft("knowledge-up-front", page)
	if err != nil {
		t.Fatal(err)
	}
	read, err := bundle.Read(rel)
	if err != nil {
		t.Fatal(err)
	}
	if read.Score != 87 || read.Round != 4 || read.ReviewedBy != "model-a" {
		t.Fatalf("review metadata was lost: %+v", read)
	}
}

// The gate reads the same threshold the standard prints. If someone edits the
// config to a different scale, the score must follow it rather than quietly
// keeping the old number.
func TestTheConfiguredThresholdIsTheOneTheGateUses(t *testing.T) {
	bundle, sources := draftBundle(t)
	if err := writeConfig(bundle, "loop:\n  threshold: 95\n  weights:\n    traceability: 30\n    references: 25\n    gain: 20\n    distinctness: 15\n    format: 10\n"); err != nil {
		t.Fatal(err)
	}
	page := draftPage(t, bundle, sources)
	page.Body = strings.Replace(page.Body, "每次重新检索原文既慢又贵，而且同一处结论会被反复推理、反复出错。",
		"每次重新检索原文既慢又贵，["+sources[0]+"](/"+sources[0]+") 与 ["+sources[1]+"](/"+sources[1]+") 都指出同一处结论会被反复推理、反复出错。", 1)
	score := bundle.ScoreDraft(page, goodReview(), nil)
	if score.Threshold != 95 {
		t.Fatalf("threshold = %d, want the configured 95", score.Threshold)
	}
	if score.Pass {
		t.Fatalf("a page scoring %d passed a threshold of 95", score.Total)
	}
}

// The score's five weights are the standard's five dimensions. A changed
// weight has to move the total, or the config file is decoration again.
func TestWeightsAreUsedNotJustPrinted(t *testing.T) {
	bundle, sources := draftBundle(t)
	page := draftPage(t, bundle, sources)
	base := bundle.ScoreDraft(page, goodReview(), nil)
	if err := writeConfig(bundle, "loop:\n  threshold: 80\n  weights:\n    traceability: 100\n    references: 0\n    gain: 0\n    distinctness: 0\n    format: 0\n"); err != nil {
		t.Fatal(err)
	}
	changed := bundle.ScoreDraft(page, goodReview(), nil)
	if changed.Total == base.Total || changed.Total > 100 {
		t.Fatalf("changing the weights did not change the total sensibly: %d -> %d", base.Total, changed.Total)
	}
}

// A config that reparses into a nonsense scale falls back to the shipped one:
// a broken setting must not open the gate.
func TestABrokenConfigFallsBackToTheStandard(t *testing.T) {
	bundle, _ := draftBundle(t)
	if err := writeConfig(bundle, "loop:\n  threshold: 0\n  weights: {}\n"); err != nil {
		t.Fatal(err)
	}
	scoring := bundle.LoadScoring()
	if scoring.Threshold != 80 || scoring.Weights["traceability"] != 30 {
		t.Fatalf("a broken config changed the gate: %+v", scoring)
	}
}

func findDimension(score Score, name string) *Dimension {
	for index := range score.Dimensions {
		if score.Dimensions[index].Name == name {
			return &score.Dimensions[index]
		}
	}
	return nil
}

func writeConfig(bundle *Bundle, text string) error {
	file, err := bundle.abs(FileConfig)
	if err != nil {
		return err
	}
	return os.WriteFile(file, []byte(text), 0o644)
}

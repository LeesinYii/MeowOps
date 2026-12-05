package wikiloop

import (
	"context"
	"fmt"
	"strings"

	"motty/internal/wiki"
)

// The reviewer is a second reader, not a second writer. It sees the page as it
// was written and the material the page claims to cite. It never sees the
// writer's prompt or the candidate claims the writer was working from: a
// reviewer that knows what the writer meant will forgive what the page does not
// say, which is the self-review blind spot the standard calls out.

const reviewSystem = `你在核对一篇知识库的概念页。你只拿到这一页和它引用的素材原文，没有写这页的人的推理过程。

逐条核对下面列出的 6 条结论，每条回原文找对应句：
- found：原文有这个意思，措辞可能不同。
- paraphrased：原文有相近意思但被改写过。
- missing：原文找不到这个意思。
- invented：原文完全没有这个意思，是编造的。只要有一条 invented，整页都不能晋升。

规则：
- 只看给你的素材，不凭常识判断。
- 每条给出它来自哪一篇素材的路径。
- 只输出 JSON，不要解释，不要代码块围栏。

输出格式：
{"checks":[{"verdict":"found","source":"sources/x.md","why":"原文说……"}],"fabricated":false}`

// reviewItem is one claim the reviewer is asked to check. The claims come from
// the page itself, not from the model, so a reviewer cannot quietly switch to
// easier statements and score those instead.
type reviewItem struct {
	Section string `json:"section"`
	Claim   string `json:"claim"`
}

type reviewAnswer struct {
	Checks []struct {
		Verdict string `json:"verdict"`
		Source  string `json:"source"`
		Why     string `json:"why"`
	} `json:"checks"`
	Fabricated bool `json:"fabricated"`
}

// reviewItems pulls the six statements the standard asks for: the one-line
// statement and one from each of the five fixed sections. Frontmatter and image
// captions are not claims.
func reviewItems(page wiki.Page) []reviewItem {
	items := []reviewItem{{Section: "一句话", Claim: firstClaimLine(page.Body)}}
	for _, heading := range []string{"解决什么问题", "怎么做", "代价与边界", "已知分歧", "相关"} {
		body := sectionClaim(page.Body, heading)
		if body == "" {
			body = "（本节没有内容）"
		}
		items = append(items, reviewItem{Section: heading, Claim: body})
	}
	return items
}

// firstClaimLine is the sentence after the bold "一句话" label.
func firstClaimLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "**一句话**") {
			continue
		}
		claim := strings.TrimSpace(strings.TrimPrefix(trimmed, "**一句话**："))
		if claim == "" {
			return "（一句话为空）"
		}
		return claim
	}
	return "（没有一句话）"
}

// sectionClaim takes the first prose sentence of a section, skipping headings
// and bare link bullets. A list of related links is not a claim to verify.
func sectionClaim(body, heading string) string {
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
		if !inside || trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "- [") || strings.HasPrefix(trimmed, "* [") {
			continue
		}
		return trimmed
	}
	return ""
}

// normalizeReviewVerdict is the only place a reviewer's word becomes a verdict.
// Models occasionally answer "ok" or "yes" instead of the four named values; an
// unrecognized word must not be scored as found, because that would let a
// format slip turn into a passed page.
func normalizeReviewVerdict(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "found":
		return "found"
	case "paraphrased":
		return "paraphrased"
	case "missing":
		return "missing"
	case "invented":
		return "invented"
	}
	return "missing"
}

// reviewPrompt carries the page and exactly the sources it cites. Anything
// else in the library would only invite the reviewer to judge the page by
// pages that are not its evidence.
func reviewPrompt(page wiki.Page, sources []wiki.Page, items []reviewItem) Prompt {
	var user strings.Builder
	user.WriteString("待核对的页：\n\n")
	user.WriteString(page.Body)
	user.WriteString("\n\n=== 要核对的 6 条结论 ===\n")
	for index, item := range items {
		fmt.Fprintf(&user, "%d. [%s] %s\n", index+1, item.Section, item.Claim)
	}
	user.WriteString("\n=== 这一页引用的素材原文 ===\n")
	for _, source := range sources {
		fmt.Fprintf(&user, "\n--- %s ---\n", source.Path)
		user.WriteString(truncateRunes(source.Body, maxSourceRunes))
	}
	return Prompt{System: reviewSystem, User: user.String(), MaxTokens: 2000}
}

// reviewOne asks once, retries once if the answer is not JSON, and turns the
// verdicts into a score. The claims themselves are filled in from the page, so
// the model can only change the verdicts, not the questions.
func (current *round) reviewOne(ctx context.Context, page wiki.Page, draft string) (wiki.Score, wiki.Review, error) {
	items := reviewItems(page)
	sources := current.sourcePages(page.Sources)
	answer, err := current.ask(ctx, reviewPrompt(page, sources, items))
	if err != nil {
		return wiki.Score{}, wiki.Review{}, err
	}
	var reply reviewAnswer
	if err := decodeJSON(answer.Text, &reply); err != nil {
		answer, retryErr := current.ask(ctx, repairPrompt(answer.Text))
		if retryErr == nil {
			retryErr = decodeJSON(answer.Text, &reply)
		}
		if retryErr != nil {
			current.reject("review-"+draft, answer.Text)
			return wiki.Score{}, wiki.Review{}, retryErr
		}
	}
	review := wiki.Review{Fabricated: reply.Fabricated, Reviewer: current.cfg.Reviewer}
	for index, item := range items {
		check := wiki.ClaimCheck{Section: item.Section, Claim: item.Claim}
		if index < len(reply.Checks) {
			check.Verdict = normalizeReviewVerdict(reply.Checks[index].Verdict)
			check.Source = reply.Checks[index].Source
			check.Why = reply.Checks[index].Why
		} else {
			// An answer that skipped a claim does not get the point. Silence
			// from a reviewer is not a verdict of "found".
			check.Verdict = "missing"
		}
		review.Checks = append(review.Checks, check)
	}
	existing, err := current.cfg.Bundle.PagesOf(wiki.KindConcept)
	if err != nil {
		return wiki.Score{}, wiki.Review{}, err
	}
	score := current.cfg.Bundle.ScoreDraft(page, review, existing)
	return score, review, nil
}

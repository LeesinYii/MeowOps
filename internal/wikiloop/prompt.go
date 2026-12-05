package wikiloop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"motty/internal/wiki"
)

// The three questions a round asks. They are written as instructions to a
// careful editor rather than to a summariser: the library's standard says a page
// that only restates one article has no reason to exist, and a prompt that asks
// for a summary gets exactly that.

// claim is one assertion a source makes, with the sentence it came from.
type claim struct {
	Text  string `json:"text"`
	Quote string `json:"quote"`
}

// conceptCandidate is a topic a source is evidence about.
type conceptCandidate struct {
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Why   string `json:"why"`
}

// extraction is one source, read.
type extraction struct {
	Claims   []claim            `json:"claims"`
	Concepts []conceptCandidate `json:"concepts"`
}

// writeTask is one page the select stage decided the round should produce.
type writeTask struct {
	Title string `json:"title"`
	Slug  string `json:"slug"`
	// Action is "new" or "update".
	Action string `json:"action"`
	// Path is the existing page for an update, empty for a new page.
	Path    string   `json:"path"`
	Sources []string `json:"sources"`
	Angle   string   `json:"angle"`
}

// taskList is what the select stage returns.
type taskList struct {
	Tasks []writeTask `json:"tasks"`
}

// limits on what is sent to a model. A round is per-source work, and a source
// that is a whole book would otherwise cost more than the library is worth.
const (
	maxCharterRunes  = 4000
	maxSourceRunes   = 6000
	maxExistingRunes = 4000
	maxCandidates    = 60
)

const extractSystem = `你在维护一个个人知识库。库里的素材（sources/）是证据，概念页（concepts/）是把多篇素材的说法压成结论的地方。

这一步只做抽取，不写页面。给你一篇素材，你要指出：
1. 它断言了什么：3 到 8 条可以被别的素材印证或反驳的结论。
2. 它是什么主题的证据：1 到 4 个候选概念。

规则：
- 每条断言的 quote 必须逐字来自原文的一段连续文字，不许改写、不许拼接。
- 候选概念必须能填进「关于 X，我知道什么」并读起来通顺；「又一神级工具」这种是标题，不是概念。
- slug 用小写英文连字符，描述这个概念而不是这篇素材，例如 local-llm-inference。
- 不许出现评价词（强大、神级、革命性）。
- 只输出 JSON，不要解释，不要代码块围栏。

输出格式：
{"claims":[{"text":"...","quote":"..."}],"concepts":[{"title":"...","slug":"...","why":"..."}]}`

const selectSystem = `你在为一个知识库排下一轮要写的页。已有概念页的清单会给你，候选概念来自这一轮读过的素材。

规则：
- 一个任务至少要由 2 篇素材支撑。只有 1 篇的候选直接丢掉，不要勉强凑。
- 已有页讲的是同一件事时用 update，并把 path 填成那一页的路径；不要用新页覆盖旧页。
- 一次最多给出任务上限数量的任务，优先选被多篇素材提到、且与已有页不重复的。
- sources 里写素材页的库内路径，例如 sources/wechat-20261120-9f3a1c.md，必须来自给你的候选。
- 只输出 JSON，不要解释，不要代码块围栏。

输出格式：
{"tasks":[{"title":"...","slug":"...","action":"new","path":"","sources":["sources/x.md","sources/y.md"],"angle":"这一页要回答什么"}]}`

const writeSystem = `你在写一个知识库的概念页。标准是固定的，照它写：

---
type: Concept
title: <名词短语，2-20 字>
aliases: [<同义写法>]
sources: [<本页引用的素材路径，至少 2 个>]
tags: [...]
updated: <YYYY-MM-DD>
confidence: verified | likely | unverified | disputed
---
**一句话**：<20-60 字，说清它是什么，不含评价词>

## 解决什么问题
## 怎么做
## 代价与边界
## 已知分歧
## 相关

规则：
- 整页 300 到 1200 字。低于 300 说明没内容，高于 1200 说明没消化。
- 每条结论后面用 Markdown 链接指回素材页，写库内绝对路径：[素材标题](/sources/xxx.md)。正文里必须出现每一个 sources 里列出的素材。
- 「代价与边界」不许写「无」。软文不写代价，你必须回原文找；找不到就在「已知分歧」里写清缺什么证据，并把 confidence 降为 unverified。
- 两种说法冲突时在「已知分歧」里两说并列表述，各自注明出处，不许用「一般认为」糊过去。
- 「相关」至少 1 个指向已有页的链接，路径用库内绝对路径。
- 不许出现评价词。不许编造原文没有的事实。
- 只输出这一页 Markdown，从 --- 开始，不要解释，不要代码块围栏。`

// extractPrompt asks one source what it says.
func extractPrompt(charterText string, source wiki.Page) Prompt {
	var user strings.Builder
	fmt.Fprintf(&user, "素材路径：%s\n标题：%s\n", source.Path, source.Title)
	if source.URL != "" {
		fmt.Fprintf(&user, "来源：%s\n", source.URL)
	}
	user.WriteString("\n正文：\n\n")
	user.WriteString(truncateRunes(source.Body, maxSourceRunes))
	system := extractSystem
	if charterText != "" {
		system += "\n\n库的章程（要服从它）：\n\n" + charterText
	}
	return Prompt{System: system, User: user.String(), MaxTokens: 2000}
}

// selectPrompt asks which pages this round should write.
func selectPrompt(charterText string, candidates []conceptCandidate, existing []wiki.Page, limit int) Prompt {
	var user strings.Builder
	user.WriteString("候选概念：\n")
	if len(candidates) > maxCandidates {
		candidates = candidates[:maxCandidates]
	}
	for _, candidate := range candidates {
		fmt.Fprintf(&user, "- %s（slug: %s）%s\n", candidate.Title, candidate.Slug, candidate.Why)
	}
	user.WriteString("\n已有概念页：\n")
	if len(existing) == 0 {
		user.WriteString("（还没有）\n")
	}
	for _, page := range existing {
		fmt.Fprintf(&user, "- %s  path: %s  %s\n", page.Title, page.Path, page.Description)
	}
	fmt.Fprintf(&user, "\n这一轮最多写 %d 页。\n", limit)
	system := selectSystem
	if charterText != "" {
		system += "\n\n库的章程（要服从它）：\n\n" + charterText
	}
	return Prompt{System: system, User: user.String(), MaxTokens: 1500}
}

// writePrompt asks for one whole page.
func writePrompt(charterText string, task writeTask, sources []wiki.Page, existing *wiki.Page) Prompt {
	var user strings.Builder
	fmt.Fprintf(&user, "要写的页：%s（slug: %s，%s）\n", task.Title, task.Slug, task.Action)
	if task.Angle != "" {
		fmt.Fprintf(&user, "角度：%s\n", task.Angle)
	}
	fmt.Fprintf(&user, "必须引用的素材：%s\n", strings.Join(task.Sources, "、"))
	if existing != nil {
		user.WriteString("\n这一页已经存在，以下是它现在的样子。整页重写，不要追加：\n\n")
		user.WriteString(truncateRunes(existing.Body, maxExistingRunes))
	}
	for _, source := range sources {
		fmt.Fprintf(&user, "\n\n=== 素材 %s（%s）===\n\n", source.Path, source.Title)
		user.WriteString(truncateRunes(source.Body, maxSourceRunes))
	}
	system := writeSystem
	if charterText != "" {
		system += "\n\n库的章程（要服从它）：\n\n" + charterText
	}
	return Prompt{System: system, User: user.String(), MaxTokens: 3000}
}

// decodeJSON reads a JSON object out of a model's answer. Models wrap answers in
// code fences and add a sentence before them often enough that refusing those
// answers would fail rounds for the wrong reason.
func decodeJSON(text string, target any) error {
	body := strings.TrimSpace(text)
	if fence := strings.Index(body, "```"); fence >= 0 {
		body = body[fence+3:]
		body = strings.TrimPrefix(body, "json")
		body = strings.TrimPrefix(body, "JSON")
		if end := strings.Index(body, "```"); end >= 0 {
			body = body[:end]
		}
	}
	start := strings.Index(body, "{")
	end := strings.LastIndex(body, "}")
	if start < 0 || end <= start {
		return errors.New("wikiloop: the answer held no JSON object")
	}
	if err := json.Unmarshal([]byte(body[start:end+1]), target); err != nil {
		return fmt.Errorf("wikiloop: read the answer: %w", err)
	}
	return nil
}

// truncateRunes cuts by characters, not bytes, so a Chinese source is not cut in
// the middle of a character.
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "\n…（后文省略）"
}

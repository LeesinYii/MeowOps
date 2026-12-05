package wikiloop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"motty/internal/wiki"
)

// Stage names one step of a round, for a progress line.
type Stage string

const (
	StageExtract Stage = "extract"
	StageSelect  Stage = "select"
	StageWrite   Stage = "write"
	StageReview  Stage = "review"
)

// Defaults chosen to keep one round small: twenty sources read, six pages
// written. A round that is too big cannot be reviewed, and its bill cannot be
// explained.
const (
	DefaultBatch    = 20
	DefaultMaxTasks = 6
)

// Config is one round.
type Config struct {
	Bundle *wiki.Bundle
	Model  Model

	// Batch is the most sources one round reads. Zero uses DefaultBatch.
	Batch int
	// Budget is the most tokens one round may spend, input and output added.
	// Zero means no limit; a round that hits it stops and says so.
	Budget int
	// MaxTasks is the most pages one round writes. Zero uses DefaultMaxTasks.
	MaxTasks int

	// PromoteOnMechanical moves a page into concepts/ without a review score,
	// on the strength of the mechanical gates alone. It is off by default
	// because structure is not quality: a page can have every section and say
	// nothing. Kept for callers that have their own reviewer; the window turns
	// on Review instead.
	PromoteOnMechanical bool

	// Review asks a second reader to score each clean draft against the
	// material it cites. A page is promoted only when both the mechanical gates
	// and the score pass. Off by default so a round driven by a caller without
	// a second reader still leaves its pages in drafts/.
	Review bool
	// Reviewer names who scored the page, written into frontmatter. It is a
	// label, not a promise of independence: the workbench names the model used.
	Reviewer string

	// Commit stages the paths this round touched and makes one git commit when
	// the bundle is inside a work tree. A bundle that is not in git is not an
	// error; the round says so in its report and carries on.
	Commit bool

	Now      func() time.Time
	Progress func(stage Stage, detail string)
}

// Run reads the next batch of sources, writes the pages it is missing, and files
// them as drafts. It returns the round's account even when part of it failed.
func Run(ctx context.Context, cfg Config) (Report, error) {
	if cfg.Bundle == nil {
		return Report{}, errors.New("wikiloop: no bundle")
	}
	if cfg.Model == nil {
		return Report{}, errors.New("wikiloop: no model")
	}
	if cfg.Batch <= 0 {
		cfg.Batch = DefaultBatch
	}
	if cfg.MaxTasks <= 0 {
		cfg.MaxTasks = DefaultMaxTasks
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	current := &round{cfg: cfg, ctx: ctx}
	return current.run(ctx)
}

type round struct {
	cfg Config
	// ctx is kept so the closing steps can tell a completed round from one the
	// reader stopped, and skip the commit in the latter case.
	ctx     context.Context
	spent   int
	report  Report
	cache   extractionCache
	charter string
}

func (current *round) run(ctx context.Context) (Report, error) {
	bundle := current.cfg.Bundle
	current.report = Report{Round: nextRound(bundle), Started: current.cfg.Now()}
	current.cache = loadCache(bundle)
	current.charter = readCharter(bundle)

	sources, err := current.nextSources()
	if err != nil {
		return current.report, err
	}
	if len(sources) == 0 {
		current.report.Stopped = "投递箱里没有新素材"
		current.end()
		return current.report, nil
	}

	candidates, read := current.extract(ctx, sources)
	current.report.Sources = read
	if len(candidates) == 0 {
		current.report.Stopped = "这一批素材没有长出可以写的概念"
		current.end()
		return current.report, nil
	}

	tasks := current.selectTasks(ctx, candidates)
	if len(tasks) == 0 {
		current.report.Stopped = "没有够格写成一页的选题（每个都要至少 2 篇素材）"
		current.end()
		return current.report, nil
	}

	current.write(ctx, tasks)
	if current.cfg.Review {
		current.review(ctx)
	}
	current.end()
	return current.report, nil
}

// nextSources is the batch: the oldest sources this loop has not read yet.
func (current *round) nextSources() ([]wiki.Page, error) {
	pages, err := current.cfg.Bundle.PagesOf(wiki.KindSource)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Path < pages[j].Path })
	fresh := make([]wiki.Page, 0, current.cfg.Batch)
	for _, page := range pages {
		if len(fresh) >= current.cfg.Batch {
			break
		}
		if entry, ok := current.cache[page.Path]; ok && entry.Hash == bodyHash(page.Body) {
			continue
		}
		fresh = append(fresh, page)
	}
	return fresh, nil
}

// extract reads every source in the batch, one call each. A source that will not
// parse is retried once: a model that answered in prose usually answers in JSON
// when told what it did wrong.
func (current *round) extract(ctx context.Context, sources []wiki.Page) ([]conceptCandidate, []SourceResult) {
	var (
		candidates []conceptCandidate
		results    []SourceResult
	)
	for _, source := range sources {
		if stopped := current.outOfBudget(); stopped != "" {
			results = append(results, SourceResult{Path: source.Path, Skipped: stopped})
			continue
		}
		current.progress(StageExtract, source.Path)
		answer, err := current.ask(ctx, extractPrompt(current.charter, source))
		if err != nil {
			results = append(results, SourceResult{Path: source.Path, Error: err.Error()})
			continue
		}
		var read extraction
		if err := decodeJSON(answer.Text, &read); err != nil {
			answer, err = current.ask(ctx, repairPrompt(answer.Text))
			if err == nil {
				err = decodeJSON(answer.Text, &read)
			}
			if err != nil {
				current.reject(source.Path, answer.Text)
				results = append(results, SourceResult{Path: source.Path, Error: err.Error()})
				continue
			}
		}
		current.cache[source.Path] = cacheEntry{
			Hash: bodyHash(source.Body), Claims: read.Claims, Concepts: read.Concepts,
		}
		titles := make([]string, 0, len(read.Concepts))
		for _, concept := range read.Concepts {
			concept.Title = strings.TrimSpace(concept.Title)
			if concept.Title == "" {
				continue
			}
			candidates = append(candidates, concept)
			titles = append(titles, concept.Title)
		}
		results = append(results, SourceResult{
			Path: source.Path, Claims: len(read.Claims), Concepts: titles,
			Input: answer.Input, Out: answer.Output,
		})
	}
	saveCache(current.cfg.Bundle, current.cache)
	return candidates, results
}

// selectTasks asks which pages this round writes, then removes the answers that
// cannot be acted on. The model's job is the choice; the filtering is ours,
// because a task citing one source is not a concept by the library's own
// standard, whoever proposed it.
func (current *round) selectTasks(ctx context.Context, candidates []conceptCandidate) []writeTask {
	if stopped := current.outOfBudget(); stopped != "" {
		current.report.Stopped = stopped
		return nil
	}
	existing, err := current.cfg.Bundle.PagesOf(wiki.KindConcept)
	if err != nil {
		current.report.Stopped = "读不出已有概念页：" + err.Error()
		return nil
	}
	// Only a page the bundle really holds may be updated. A path the model
	// invented could point outside the library and be read into its prompt,
	// so an update has to name one of the paths just read from disk.
	conceptPaths := make(map[string]bool, len(existing))
	for _, page := range existing {
		conceptPaths[page.Path] = true
	}
	drafted := current.draftedTitles()
	candidates = dedupeCandidates(candidates)
	current.progress(StageSelect, fmt.Sprintf("%d 个候选", len(candidates)))
	answer, err := current.ask(ctx, selectPrompt(current.charter, candidates, existing, current.cfg.MaxTasks))
	if err != nil {
		current.report.Stopped = "选题失败：" + err.Error()
		return nil
	}
	var list taskList
	if err := decodeJSON(answer.Text, &list); err != nil {
		answer, err = current.ask(ctx, repairPrompt(answer.Text))
		if err == nil {
			err = decodeJSON(answer.Text, &list)
		}
		if err != nil {
			current.reject("select", answer.Text)
			current.report.Stopped = "选题的回答读不懂：" + err.Error()
			return nil
		}
	}
	kept := make([]writeTask, 0, len(list.Tasks))
	seen := map[string]bool{}
	for _, task := range list.Tasks {
		if len(kept) >= current.cfg.MaxTasks {
			break
		}
		task.Title = strings.TrimSpace(task.Title)
		task.Sources = usableSources(current.cfg.Bundle, task.Sources)
		if task.Title == "" || seen[task.Title] {
			continue
		}
		if len(task.Sources) < 2 {
			continue
		}
		if drafted[task.Title] {
			continue
		}
		if task.Action == "update" {
			// An update that names anything else is dropped, not followed:
			// Bundle.Read in write() would otherwise open whatever the model named.
			if !conceptPaths[task.Path] {
				continue
			}
		} else {
			task.Action, task.Path = "new", ""
		}
		seen[task.Title] = true
		kept = append(kept, task)
	}
	return kept
}

// write produces one page per task. Pages are written one at a time: two writers
// on the same library is how a page loses the paragraph the other one added.
func (current *round) write(ctx context.Context, tasks []writeTask) {
	for _, task := range tasks {
		result := TaskResult{Title: task.Title, Slug: task.Slug, Action: task.Action}
		if stopped := current.outOfBudget(); stopped != "" {
			result.Error = stopped
			current.report.Tasks = append(current.report.Tasks, result)
			continue
		}
		sources := current.sourcePages(task.Sources)
		var existing *wiki.Page
		if task.Action == "update" && task.Path != "" {
			if page, err := current.cfg.Bundle.Read(task.Path); err == nil {
				existing = &page
			}
		}
		current.progress(StageWrite, task.Title)
		answer, err := current.ask(ctx, writePrompt(current.charter, task, sources, existing))
		result.Input, result.Out = answer.Input, answer.Output
		if err != nil {
			result.Error = err.Error()
			current.report.Tasks = append(current.report.Tasks, result)
			continue
		}
		page, err := wiki.Parse([]byte(answer.Text))
		if err != nil {
			current.reject("page-"+task.Title, answer.Text)
			result.Error = "模型没有给出一个页面：" + err.Error()
			current.report.Tasks = append(current.report.Tasks, result)
			continue
		}
		page.Kind = wiki.KindConcept
		page.Updated = current.cfg.Now()
		if len(page.Sources) == 0 {
			page.Sources = task.Sources
		}
		page.Path = current.cfg.Bundle.DraftPath(task.Slug)
		for _, problem := range current.cfg.Bundle.CheckDraft(page) {
			result.Problems = append(result.Problems, problem.String())
		}
		draft, err := current.cfg.Bundle.WriteDraft(task.Slug, page)
		if err != nil {
			result.Error = err.Error()
			current.report.Tasks = append(current.report.Tasks, result)
			continue
		}
		result.Draft = draft
		// With a reviewer in the loop, promotion waits for its score. Promoting
		// here would make the review a decoration on a decision already made.
		if !current.cfg.Review && current.cfg.PromoteOnMechanical && len(result.Problems) == 0 {
			if promoted, err := current.cfg.Bundle.Promote(draft); err == nil {
				result.Promoted = promoted
				current.report.Promoted++
			} else {
				result.Error = "没晋升：" + err.Error()
			}
		}
		current.report.Tasks = append(current.report.Tasks, result)
	}
}

// review scores every clean draft, then decides once for the whole batch. The
// order matters: a batch that lost a third of its work must not promote a page
// simply because that page was reviewed first.
func (current *round) review(ctx context.Context) {
	clean := 0
	for index := range current.report.Tasks {
		task := &current.report.Tasks[index]
		if task.Draft == "" || task.Error != "" || len(task.Problems) > 0 {
			continue
		}
		clean++
		// A review is a paid model call too. Stop when the budget is gone and
		// say so on the page, instead of spending past the agreed limit.
		if stopped := current.outOfBudget(); stopped != "" {
			task.Held = stopped + "，没能评审"
			continue
		}
		current.progress(StageReview, task.Title)
		page, err := current.cfg.Bundle.Read(task.Draft)
		if err != nil {
			task.Held = "读不回草稿：" + err.Error()
			continue
		}
		score, findings, err := current.reviewOne(ctx, page, task.Draft)
		if err != nil {
			task.Held = "评审没做成：" + err.Error()
			continue
		}
		task.Score = &score
		task.Review = &findings
		// The score lives on the page as well, so a reader opening the file
		// sees who checked it instead of trusting a report they never read.
		page.Score = score.Total
		page.Round = current.report.Round
		page.ReviewedBy = current.cfg.Reviewer
		if _, err := current.cfg.Bundle.Write(page); err != nil {
			task.Held = "分数没能写回草稿：" + err.Error()
		}
		if score.Fabricated {
			current.report.RedFlags = append(current.report.RedFlags,
				fmt.Sprintf("%s：评审指出捏造，人工看一眼", task.Title))
		}
		if consecutiveFailure(current.cfg.Bundle, current.report.Round, task.Slug) {
			current.report.RedFlags = append(current.report.RedFlags,
				fmt.Sprintf("%s：连续两轮没过，人工看一眼", task.Title))
		}
	}

	// A library with a third of its batch missing is not a library anyone
	// should trust as complete. Keep every page as a draft and say why.
	failed := 0
	for _, source := range current.report.Sources {
		if source.Error != "" {
			failed++
		}
	}
	for _, task := range current.report.Tasks {
		if task.Error != "" || len(task.Problems) > 0 || task.Held != "" ||
			(task.Score != nil && !task.Score.Pass) {
			failed++
		}
	}
	total := len(current.report.Sources) + len(current.report.Tasks)
	if total > 0 && failed*3 > total {
		reason := fmt.Sprintf("本批 %d/%d 处失败，超过三分之一，停整轮不晋升", failed, total)
		current.report.Stopped = strings.TrimSpace(current.report.Stopped + "；" + reason)
		for index := range current.report.Tasks {
			task := &current.report.Tasks[index]
			if task.Draft != "" && task.Promoted == "" && task.Held == "" {
				task.Held = reason
			}
		}
		return
	}
	for index := range current.report.Tasks {
		task := &current.report.Tasks[index]
		if task.Draft == "" || task.Score == nil || !task.Score.Pass || task.Held != "" {
			continue
		}
		promoted, err := current.cfg.Bundle.Promote(task.Draft)
		if err != nil {
			task.Held = "没晋升：" + err.Error()
			continue
		}
		task.Promoted = promoted
		current.report.Promoted++
	}
}

// consecutiveFailure asks whether the previous round held the same concept.
// Two rounds of the same failure is a signal about the standard or the source
// material, not about this particular page, and belongs in front of a person.
func consecutiveFailure(bundle *wiki.Bundle, round int, slug string) bool {
	if round <= 1 || slug == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(roundDir(bundle), fmt.Sprintf("%04d.json", round-1)))
	if err != nil {
		return false
	}
	var previous Report
	if err := json.Unmarshal(data, &previous); err != nil {
		return false
	}
	for _, task := range previous.Tasks {
		if task.Slug != slug {
			continue
		}
		if task.Error != "" || len(task.Problems) > 0 || task.Held != "" ||
			(task.Score != nil && !task.Score.Pass) {
			return true
		}
	}
	return false
}

// ask sends one prompt and books what it cost.
func (current *round) ask(ctx context.Context, prompt Prompt) (Answer, error) {
	answer, err := current.cfg.Model.Complete(ctx, prompt)
	current.spent += answer.Input + answer.Output
	current.report.Input += answer.Input
	current.report.Output += answer.Output
	return answer, err
}

// markStopped records the reader's stop in the report. A round cut short must
// say so even when it also found another reason to end: both belong in the
// account the next round reads.
func (current *round) markStopped(ctx context.Context) {
	if ctx == nil || ctx.Err() == nil {
		return
	}
	const reason = "用户停止"
	if current.report.Stopped == "" {
		current.report.Stopped = reason
		return
	}
	current.report.Stopped = strings.TrimSpace(current.report.Stopped + "；" + reason)
}

// outOfBudget says, in the reader's words, why the round stops here.
func (current *round) outOfBudget() string {
	if current.cfg.Budget <= 0 || current.spent < current.cfg.Budget {
		return ""
	}
	return fmt.Sprintf("这一轮用完了 %d token 的预算", current.cfg.Budget)
}

func (current *round) progress(stage Stage, detail string) {
	if current.cfg.Progress != nil {
		current.cfg.Progress(stage, detail)
	}
}

// finish stamps the report and writes it beside the bundle.
func (current *round) finish() {
	current.report.Finished = current.cfg.Now()
	if err := current.report.save(current.cfg.Bundle); err != nil {
		// A report that cannot be written is worth a sentence, not a failure:
		// the pages are already on disk and the round did happen.
		current.report.Stopped = strings.TrimSpace(
			current.report.Stopped + "；轮次记录没写成：" + err.Error())
	}
}

// reject keeps an answer that could not be used, so the next round can be fixed
// from evidence instead of from memory.
func (current *round) reject(name, text string) {
	dir := filepath.Join(current.cfg.Bundle.Root(), wiki.DirMeta, "rejected")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	safe := strings.NewReplacer("/", "-", "\\", "-", ":", "-", " ", "-").Replace(name)
	_ = os.WriteFile(filepath.Join(dir, safe+".txt"), []byte(text), 0o644)
}

// sourcePages reads the material a task cites, in the order the task named it.
func (current *round) sourcePages(paths []string) []wiki.Page {
	pages := make([]wiki.Page, 0, len(paths))
	for _, path := range paths {
		page, err := current.cfg.Bundle.Read(path)
		if err == nil {
			pages = append(pages, page)
		}
	}
	return pages
}

// draftedTitles is what the library already has in the making. A second round
// must not write the same page again just because the model cannot see drafts.
func (current *round) draftedTitles() map[string]bool {
	titles := map[string]bool{}
	drafts, err := current.cfg.Bundle.Drafts()
	if err != nil {
		return titles
	}
	for _, draft := range drafts {
		titles[draft.Title] = true
	}
	return titles
}

// usableSources keeps the citations that point at material the bundle holds. A
// path the model invented is dropped rather than followed into an empty page.
func usableSources(bundle *wiki.Bundle, sources []string) []string {
	kept := make([]string, 0, len(sources))
	seen := map[string]bool{}
	for _, source := range sources {
		rel := wiki.SourcePath(source)
		if rel == "" || seen[rel] || !bundle.Exists(rel) {
			continue
		}
		seen[rel] = true
		kept = append(kept, rel)
	}
	return kept
}

// dedupeCandidates folds the same topic proposed by several sources into one
// candidate, keeping the longest reason: it usually mentions the most sources.
func dedupeCandidates(candidates []conceptCandidate) []conceptCandidate {
	byTitle := map[string]int{}
	kept := make([]conceptCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		key := strings.ToLower(strings.TrimSpace(candidate.Title))
		if key == "" {
			continue
		}
		if index, ok := byTitle[key]; ok {
			if len(candidate.Why) > len(kept[index].Why) {
				kept[index].Why = candidate.Why
			}
			if kept[index].Slug == "" {
				kept[index].Slug = candidate.Slug
			}
			continue
		}
		byTitle[key] = len(kept)
		kept = append(kept, candidate)
	}
	return kept
}

// repairPrompt is the second chance: the answer was not JSON, here it is again.
func repairPrompt(broken string) Prompt {
	return Prompt{
		System: "你上一次的输出不是合法的 JSON。只输出 JSON 对象，不要解释，不要代码块围栏。",
		User:   "上一次的输出：\n\n" + truncateRunes(broken, 4000) + "\n\n请只输出修正后的 JSON。",
		// The answer has to fit in the budget like any other.
		MaxTokens: 2000,
	}
}

func bodyHash(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:8])
}

// readCharter reads program.md: the document the whole loop answers to.
func readCharter(bundle *wiki.Bundle) string {
	data, err := os.ReadFile(filepath.Join(bundle.Root(), wiki.FileProgram))
	if err != nil {
		return ""
	}
	return truncateRunes(string(data), maxCharterRunes)
}

// nextRound is one more than the highest round already recorded.
func nextRound(bundle *wiki.Bundle) int {
	entries, err := os.ReadDir(roundDir(bundle))
	if err != nil {
		return 1
	}
	highest := 0
	for _, entry := range entries {
		if number, ok := roundNumber(entry.Name()); ok && number > highest {
			highest = number
		}
	}
	return highest + 1
}

// roundNumber reads a round file's number. A record kept aside as
// "0007.json.corrupt" is not a round: Sscanf alone accepts the prefix and would
// count it, so a corrupt file would make the next round skip a number and make
// LastRound look for a file that is no longer there.
func roundNumber(name string) (int, bool) {
	if !strings.HasSuffix(name, ".json") {
		return 0, false
	}
	var number int
	if _, err := fmt.Sscanf(name, "%d.json", &number); err != nil {
		return 0, false
	}
	return number, true
}

func roundDir(bundle *wiki.Bundle) string {
	return filepath.Join(bundle.Root(), wiki.DirMeta, "rounds")
}

// save writes the report as the round's own file. The name is the round number
// so the order on disk is the order it happened.
//
// The write goes through a temporary file: a round saved while the window was
// closing used to leave a truncated JSON file behind, and the next window reads
// that file to answer "what did the last round do".
func (report Report) save(bundle *wiki.Bundle) error {
	dir := roundDir(bundle)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return wiki.WriteFileAtomic(filepath.Join(dir, fmt.Sprintf("%04d.json", report.Round)), append(data, '\n'), 0o644)
}

// cacheEntry is one source's extraction, kept so that an unchanged source is not
// read (and paid for) twice.
type cacheEntry struct {
	Hash     string             `json:"sha256"`
	Claims   []claim            `json:"claims"`
	Concepts []conceptCandidate `json:"concepts"`
}

type extractionCache map[string]cacheEntry

func cachePath(bundle *wiki.Bundle) string {
	return filepath.Join(bundle.Root(), wiki.DirMeta, "extraction.json")
}

func loadCache(bundle *wiki.Bundle) extractionCache {
	cache := extractionCache{}
	data, err := os.ReadFile(cachePath(bundle))
	if err != nil {
		return cache
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		// A cache that cannot be parsed is thrown away, but not silently: the
		// file is kept beside it, so a person can still see what was dropped
		// and the next round starts from a name nothing else will overwrite.
		_ = os.Rename(cachePath(bundle), cachePath(bundle)+".corrupt")
		return extractionCache{}
	}
	return cache
}

func saveCache(bundle *wiki.Bundle, cache extractionCache) {
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return
	}
	// Same reason as the round report: a cache cut in half would fail to parse
	// next round and lose every extraction it held.
	_ = wiki.WriteFileAtomic(cachePath(bundle), append(data, '\n'), 0o644)
}

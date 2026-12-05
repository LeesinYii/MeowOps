package wikiloop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"motty/internal/wiki"
)

// A round is only trustworthy if it can be read back. The report is that record:
// what was read, what was asked for, what came back, what it cost and what was
// refused. It is written next to the bundle, not inside a database, so a person
// can answer "why did this page appear" with an editor.

// Report is one round's account.
type Report struct {
	Round    int       `json:"round"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`
	// Stopped says why the round ended before its batch was done. Empty means
	// it read everything it planned to.
	Stopped  string         `json:"stopped,omitempty"`
	Sources  []SourceResult `json:"sources"`
	Tasks    []TaskResult   `json:"tasks"`
	Input    int            `json:"input_tokens"`
	Output   int            `json:"output_tokens"`
	Promoted int            `json:"promoted"`
	// RedFlags are the things a person has to look at: a fabricated claim, or
	// the same concept failing two rounds running. They are never hidden behind
	// a passing score.
	RedFlags []string `json:"red_flags,omitempty"`
	Commit   Commit   `json:"commit,omitempty"`
}

// SourceResult is one piece of material, read or refused.
type SourceResult struct {
	Path string `json:"path"`
	// Skipped says why the source was not read this round.
	Skipped  string   `json:"skipped,omitempty"`
	Claims   int      `json:"claims,omitempty"`
	Concepts []string `json:"concepts,omitempty"`
	// Error is a failure that is the model's or the network's fault, kept
	// because a round that quietly loses material is worse than one that fails.
	Error string `json:"error,omitempty"`
	Input int    `json:"input_tokens,omitempty"`
	Out   int    `json:"output_tokens,omitempty"`
}

// TaskResult is one page the round tried to write.
type TaskResult struct {
	Title string `json:"title"`
	Slug  string `json:"slug"`
	// Action is "new" or "update".
	Action string `json:"action"`
	// Draft is where the page was written, relative to the bundle root.
	Draft string `json:"draft,omitempty"`
	// Promoted is the concept path when the page passed every gate and the
	// round was allowed to promote it.
	Promoted string `json:"promoted,omitempty"`
	// Problems are the mechanical gates the page failed.
	Problems []string `json:"problems,omitempty"`
	// Score and Review are what the second reader found. A nil Score means no
	// review was asked for, not that the page passed one.
	Score  *wiki.Score  `json:"score,omitempty"`
	Review *wiki.Review `json:"review,omitempty"`
	// Held is why a page that was otherwise clean did not go into concepts/.
	Held string `json:"held,omitempty"`
	// Error is why no page was written at all.
	Error string `json:"error,omitempty"`
	Input int    `json:"input_tokens,omitempty"`
	Out   int    `json:"output_tokens,omitempty"`
}

// Ready reports whether the round finished its batch and every written page
// passed the mechanical gates. A round the reader stopped is not ready even if
// every page it managed to write was clean.
func (report Report) Ready() bool {
	if report.Stopped != "" {
		return false
	}
	for _, task := range report.Tasks {
		if len(task.Problems) > 0 || task.Error != "" || task.Held != "" {
			return false
		}
		if task.Score != nil && !task.Score.Pass {
			return false
		}
	}
	return true
}

// Wrote counts the pages a round left as drafts, and how many of those passed
// every mechanical gate. A page that failed a gate is still counted as written:
// it is on disk, and the next round has to know the library has it.
func (report Report) Wrote() (pages, ready int) {
	for _, task := range report.Tasks {
		if task.Draft == "" {
			continue
		}
		pages++
		if task.Error == "" && len(task.Problems) == 0 {
			ready++
		}
	}
	return pages, ready
}

// Summary is one line for a status bar: what the round did, in the order a
// reader cares about it.
func (report Report) Summary() string {
	pages, ready := report.Wrote()
	line := fmt.Sprintf("第 %d 轮：读 %d 篇，写 %d 页，%d 页过机械门槛",
		report.Round, len(report.Sources), pages, ready)
	if scored := report.Scored(); scored > 0 {
		line += fmt.Sprintf("，%d 页评审", scored)
	}
	if report.Promoted > 0 {
		line += fmt.Sprintf("，晋升 %d 页", report.Promoted)
	}
	if pages > report.Promoted {
		line += fmt.Sprintf("，%d 页留 drafts", pages-report.Promoted)
	}
	if len(report.RedFlags) > 0 {
		line += fmt.Sprintf("，%d 处红旗", len(report.RedFlags))
	}
	if report.Stopped != "" {
		line += "（" + report.Stopped + "）"
	}
	return line
}

// Scored counts the pages that got a review, whatever the verdict was.
func (report Report) Scored() int {
	count := 0
	for _, task := range report.Tasks {
		if task.Score != nil {
			count++
		}
	}
	return count
}

// LastRound reads the newest round record the library has. The window shows it
// so that opening the knowledge base answers "what did the last round do"
// without the reader having to look in .wiki/rounds.
//
// A record that cannot be parsed is moved aside rather than ignored: leaving it
// in place would hide every older round behind it, and overwriting it would
// throw away the only evidence of what went wrong. The answer stays the same —
// no last round — because a half-read report is worse than none.
func LastRound(bundle *wiki.Bundle) (Report, bool) {
	if bundle == nil {
		return Report{}, false
	}
	entries, err := os.ReadDir(roundDir(bundle))
	if err != nil {
		return Report{}, false
	}
	highest := 0
	for _, entry := range entries {
		if number, ok := roundNumber(entry.Name()); ok && number > highest {
			highest = number
		}
	}
	if highest == 0 {
		return Report{}, false
	}
	path := filepath.Join(roundDir(bundle), fmt.Sprintf("%04d.json", highest))
	data, err := os.ReadFile(path)
	if err != nil {
		return Report{}, false
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		_ = os.Rename(path, path+".corrupt")
		return Report{}, false
	}
	return report, true
}

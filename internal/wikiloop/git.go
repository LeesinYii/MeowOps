package wikiloop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"motty/internal/wiki"
)

// A round ends with one commit, so a person can undo it with one command. Only
// the files this round touched are staged: the knowledge bundle is often a
// directory inside somebody else's repository, and committing their unrelated
// work would be a much bigger change than the round asked for.
//
// A bundle that is not in git is not an error. Plenty of people keep their
// library in AppData and back it up some other way; the round still writes its
// pages and its report, and says it had nowhere to commit.

// Commit records what the one commit did, or why there was none.
type Commit struct {
	Hash    string `json:"hash,omitempty"`
	Subject string `json:"subject,omitempty"`
	Skipped string `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
}

// end closes the report first, so the commit includes this round's record.
func (current *round) end() {
	current.markStopped(current.ctx)
	current.finish()
	if !current.cfg.Commit {
		return
	}
	if current.ctx != nil && current.ctx.Err() != nil {
		// A reader who pressed stop did not ask for a commit. Say so in the
		// report and write it again so the file agrees with what happened.
		current.report.Commit = Commit{Skipped: "用户停止，未提交"}
		_ = current.report.save(current.cfg.Bundle)
		return
	}
	current.report.Commit = commitRound(current.cfg.Bundle, current.report)
	// The commit changes the report itself. Write it again so the file on disk
	// says what happened, including the hash.
	if current.report.Commit.Error == "" && current.report.Commit.Hash != "" {
		_ = current.report.save(current.cfg.Bundle)
	}
}

func gitAt(bundle *wiki.Bundle, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", bundle.Root()}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", errors.New(strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func commitRound(bundle *wiki.Bundle, report Report) Commit {
	if !gitAvailable() {
		return Commit{Skipped: "这台机器没有 git"}
	}
	if _, err := gitAt(bundle, "rev-parse", "--is-inside-work-tree"); err != nil {
		return Commit{Skipped: "这个知识库不在 git 仓库里"}
	}

	paths := roundPaths(bundle, report)
	if len(paths) == 0 {
		return Commit{Skipped: "这一轮没有改动文件"}
	}
	args := append([]string{"add", "--"}, paths...)
	if _, err := gitAt(bundle, args...); err != nil {
		return Commit{Error: "没法暂存这一轮的改动：" + err.Error()}
	}
	// Only this round's paths matter. A repository the reader had already
	// staged for something else must not be mistaken for work we did.
	staged := append([]string{"diff", "--cached", "--quiet", "--"}, paths...)
	if _, err := gitAt(bundle, staged...); err == nil {
		return Commit{Skipped: "这一轮的改动已经在版本库里"}
	}
	message := "知识库第 " + itoa(report.Round) + " 轮"
	if report.Promoted > 0 {
		message += "：晋升 " + itoa(report.Promoted) + " 页"
	}
	// Commit with a pathspec. A bare "git commit" would sweep in whatever the
	// reader had already staged for their own work; naming the paths commits
	// only this round and leaves their index untouched.
	commitArgs := append([]string{"commit", "-m", message, "--"}, paths...)
	if _, err := gitAt(bundle, commitArgs...); err != nil {
		return Commit{Error: "提交失败：" + err.Error()}
	}
	hash, err := gitAt(bundle, "rev-parse", "HEAD")
	if err != nil {
		hash = ""
	}
	return Commit{Hash: hash, Subject: message}
}

func gitAvailable() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// roundPaths is the files a round can have changed, relative to the bundle
// root. Keeping the list short is what keeps somebody else's uncommitted work
// out of the commit.
func roundPaths(bundle *wiki.Bundle, report Report) []string {
	set := map[string]bool{}
	// report.save uses a four-digit name; the commit has to name the same file.
	for _, name := range []string{wiki.FileIndex,
		filepath.ToSlash(filepath.Join(wiki.DirMeta, "rounds", fmt.Sprintf("%04d.json", report.Round)))} {
		if _, err := os.Stat(filepath.Join(bundle.Root(), filepath.FromSlash(name))); err == nil {
			set[name] = true
		}
	}
	for _, task := range report.Tasks {
		path := task.Draft
		if task.Promoted != "" {
			path = task.Promoted
		}
		if path != "" {
			set[path] = true
		}
	}
	paths := make([]string, 0, len(set))
	for path := range set {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func itoa(number int) string {
	if number == 0 {
		return "0"
	}
	negative := number < 0
	if negative {
		number = -number
	}
	var digits [20]byte
	position := len(digits)
	for number > 0 {
		position--
		digits[position] = byte('0' + number%10)
		number /= 10
	}
	if negative {
		position--
		digits[position] = '-'
	}
	return string(digits[position:])
}

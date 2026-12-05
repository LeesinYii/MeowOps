package wikiloop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"motty/internal/wiki"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func gitReady(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	return true
}

// A round's commit must not sweep the reader's own staged work into the bundle.
// The bundle often lives inside a larger repository; a bare "git commit" would
// quietly commit everything the reader had staged for an unrelated change.
func TestRoundCommitLeavesOtherStagedFilesAlone(t *testing.T) {
	gitReady(t)
	root := t.TempDir()
	bundle, err := wiki.Open(filepath.Join(root, "wiki"))
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}
	runGit(t, root, "init", "-q")
	runGit(t, root, "config", "user.email", "test@example.com")
	runGit(t, root, "config", "user.name", "Test")

	// The reader staged their own file before the round started.
	other := filepath.Join(root, "reader.txt")
	if err := os.WriteFile(other, []byte("reader's work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "--", "reader.txt")

	report := Report{Round: 7}
	if err := report.save(bundle); err != nil {
		t.Fatalf("save report: %v", err)
	}
	commit := commitRound(bundle, report)
	if commit.Error != "" {
		t.Fatalf("commit: %s", commit.Error)
	}
	if commit.Hash == "" {
		t.Fatalf("the round reported no commit: %+v", commit)
	}

	tracked := runGit(t, root, "ls-tree", "-r", "--name-only", "HEAD")
	if strings.Contains(tracked, "reader.txt") {
		t.Fatalf("the reader's staged file was swept into the round:\n%s", tracked)
	}
	if !strings.Contains(tracked, "wiki/.wiki/rounds/0007.json") {
		t.Fatalf("the round's own report was not committed:\n%s", tracked)
	}
	staged := runGit(t, root, "diff", "--cached", "--name-only")
	if !strings.Contains(staged, "reader.txt") {
		t.Fatalf("the reader's staged file was disturbed:\n%s", staged)
	}
}

// A bundle outside a work tree is not a failure: the pages are still written,
// and the report says why there was no commit.
func TestCommitSkippedOutsideGit(t *testing.T) {
	gitReady(t)
	bundle, err := wiki.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open bundle: %v", err)
	}
	report := Report{Round: 1}
	if err := report.save(bundle); err != nil {
		t.Fatalf("save report: %v", err)
	}
	commit := commitRound(bundle, report)
	if commit.Hash != "" || commit.Error != "" || commit.Skipped == "" {
		t.Fatalf("a non-git bundle should skip cleanly, got %+v", commit)
	}
}

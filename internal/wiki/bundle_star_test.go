package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SetStarred is a one-line edit, not a rewrite. A page may carry fields Motty
// does not know about, and a reader's mark must not quietly drop them.
func TestSetStarredKeepsUnknownFrontmatterAndBody(t *testing.T) {
	root := t.TempDir()
	bundle, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	rel := "concepts/starred.md"
	file := filepath.Join(bundle.Root(), rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "---\ntype: concept\ntitle: 星标\ncustom: keep-me\n---\n\n# 正文\n\n这一行不该被格式化。\n"
	if err := os.WriteFile(file, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	page, err := bundle.SetStarred(rel, true)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Starred {
		t.Fatal("page was not starred")
	}
	marked, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(marked), "custom: keep-me") {
		t.Fatalf("unknown field was dropped:\n%s", marked)
	}
	if !strings.Contains(string(marked), "starred: true") {
		t.Fatalf("star was not written:\n%s", marked)
	}
	if !strings.Contains(string(marked), "这一行不该被格式化。") {
		t.Fatalf("body changed:\n%s", marked)
	}

	page, err = bundle.SetStarred(rel, false)
	if err != nil {
		t.Fatal(err)
	}
	if page.Starred {
		t.Fatal("page is still starred")
	}
	unmarked, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(unmarked), "starred:") {
		t.Fatalf("star line was left behind:\n%s", unmarked)
	}
	if !strings.Contains(string(unmarked), "custom: keep-me") {
		t.Fatalf("unknown field was dropped:\n%s", unmarked)
	}
}

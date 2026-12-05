package wiki

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// The bundle's fixed directory names. They are part of the format, not a
// setting: a page's path is its identity, and a tool that moved these would
// break every link already written.
const (
	DirInbox    = "inbox"
	DirSources  = "sources"
	DirConcepts = "concepts"
	DirProjects = "projects"
	DirClaims   = "claims"
	DirPeople   = "people"
	// DirDrafts holds pages the maintenance loop has written but not promoted:
	// a page that has not passed the standard is a candidate, not knowledge, and
	// filing it under concepts would make the library's own count a lie.
	DirDrafts = "drafts"
	DirMeta   = ".wiki"

	FileIndex   = "index.md"
	FileProgram = "program.md"
	FileConfig  = "wiki.yaml"
)

// pageDirs are the directories that hold pages, in the order the index lists
// them. inbox is not here: a delivery is not a page until it is taken in.
// drafts is not here either: a page that has not passed the standard is not
// part of the library yet, and counting it in the status line would overstate
// how much the library knows.
var pageDirs = []string{DirConcepts, DirSources, DirProjects, DirClaims, DirPeople}

//go:embed program_template.md
var defaultProgram string

//go:embed config_template.yaml
var defaultConfig string

// Bundle is a knowledge bundle rooted at one directory. One mutex guards the
// whole bundle rather than individual files: a scan reads many pages, and a
// half-written set of them is worse than a briefly waiting reader.
type Bundle struct {
	mu   sync.RWMutex
	root string
}

// Open prepares the bundle at root, creating the layout and the two files that
// describe it. Opening an existing bundle leaves every page alone.
func Open(root string) (*Bundle, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("wiki: empty bundle root")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("wiki: resolve bundle root: %w", err)
	}
	bundle := &Bundle{root: abs}
	dirs := append([]string{DirInbox, DirDrafts, DirMeta}, pageDirs...)
	for _, dir := range dirs {
		file, err := bundle.abs(dir)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(file, 0o755); err != nil {
			return nil, fmt.Errorf("wiki: create %s: %w", dir, err)
		}
	}
	if err := bundle.seed(FileProgram, defaultProgram); err != nil {
		return nil, err
	}
	if err := bundle.seed(FileConfig, defaultConfig); err != nil {
		return nil, err
	}
	return bundle, nil
}

// seed writes a file only when it is missing, so a bundle the user has edited is
// never overwritten by an upgrade.
func (bundle *Bundle) seed(rel, content string) error {
	file, err := bundle.abs(rel)
	if err != nil {
		return err
	}
	if _, err := os.Stat(file); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("wiki: stat %s: %w", rel, err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		return fmt.Errorf("wiki: write %s: %w", rel, err)
	}
	return nil
}

// Root is the bundle's absolute directory.
func (bundle *Bundle) Root() string { return bundle.root }

// abs resolves a bundle-relative path into an absolute path on disk. A path
// that leaves the bundle is refused: a page's path is an identity inside the
// bundle, and letting ".." through could read a file outside it into a prompt
// and send it to a provider. Every path, whether it came from a caller or from
// a model, goes through here.
func (bundle *Bundle) abs(rel string) (string, error) {
	resolved := filepath.Join(bundle.root, filepath.FromSlash(rel))
	relative, err := filepath.Rel(bundle.root, resolved)
	if err != nil {
		return "", fmt.Errorf("wiki: resolve path %s: %w", rel, err)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", errors.New("wiki: path outside bundle: " + rel)
	}
	return resolved, nil
}

// WriteFileAtomic puts data at path through a temporary file in the same
// directory. A reader that lists the directory while this runs sees either the
// old page or the new one, never a page truncated by an interrupted write.
//
// It is exported because the maintenance loop keeps its own record of a round
// in .wiki/, and a report half-written when the window closed would read as a
// corrupt round for ever. One implementation of this, not two.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".motty-*.tmp")
	if err != nil {
		return err
	}
	name := temp.Name()
	// After a successful rename the temporary name is gone; removing it then
	// is harmless, and on every failure path it clears the partial file.
	defer os.Remove(name)
	if err := temp.Chmod(perm); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// Pages reads every page of the bundle, in directory then file-name order, so
// two runs over unchanged files return the same slice.
func (bundle *Bundle) Pages() ([]Page, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.pagesLocked()
}

// pagesLocked reads the pages without taking the lock; callers already hold it.
func (bundle *Bundle) pagesLocked() ([]Page, error) {
	var pages []Page
	for _, dir := range pageDirs {
		found, err := bundle.pagesIn(dir)
		if err != nil {
			return nil, err
		}
		pages = append(pages, found...)
	}
	return pages, nil
}

// Snapshot reads every page of the bundle once, under one read lock.
//
// One visit to the knowledge base needs the same pages to count them, list the
// recent ones and search them. Reading the directory per consumer opens every
// file three times: a thousand pages is six megabytes of frontmatter parsed
// three times before the page has drawn anything. The slice is a point-in-time
// copy, meant to be used inside the pass that asked for it — there is
// deliberately no cache across passes, because a cache that goes stale shows a
// library that no longer exists, and that is worse than a slow scan.
func (bundle *Bundle) Snapshot() ([]Page, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.pagesLocked()
}

// PagesOf reads every page of one kind.
func (bundle *Bundle) PagesOf(kind Kind) ([]Page, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.pagesIn(kind.dir())
}

// Inbox reads the deliveries waiting to be taken in.
func (bundle *Bundle) Inbox() ([]Page, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.pagesIn(DirInbox)
}

// pagesIn reads one directory. A file that is not a page — no frontmatter, or
// unreadable — is skipped rather than failing the whole read: one stray file in
// a 30,000 page bundle must not hide the rest.
func (bundle *Bundle) pagesIn(dir string) ([]Page, error) {
	full, err := bundle.abs(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("wiki: read %s: %w", dir, err)
	}
	pages := make([]Page, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(path.Ext(entry.Name()), ".md") {
			continue
		}
		rel := path.Join(dir, entry.Name())
		page, err := bundle.read(rel)
		if err != nil {
			continue
		}
		pages = append(pages, page)
	}
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Path < pages[j].Path })
	return pages, nil
}

// Read reads one page by its bundle-relative path.
func (bundle *Bundle) Read(rel string) (Page, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.read(rel)
}

// read is the unlocked half of Read, for scans that already hold the lock.
func (bundle *Bundle) read(rel string) (Page, error) {
	rel = path.Clean(strings.TrimPrefix(filepath.ToSlash(rel), "/"))
	file, err := bundle.abs(rel)
	if err != nil {
		return Page{}, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Page{}, fmt.Errorf("wiki: read %s: %w", rel, err)
	}
	page, err := Parse(data)
	if err != nil {
		return Page{}, fmt.Errorf("wiki: read %s: %w", rel, err)
	}
	page.Path = rel
	return page, nil
}

// Write stores a page and returns its bundle-relative path. A page that already
// has a path keeps it; a new page is named after its kind and slug, and a
// colliding name gets a numeric suffix rather than overwriting what is there.
func (bundle *Bundle) Write(page Page) (string, error) {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	return bundle.write(page)
}

// write is the unlocked half of Write, for callers that already hold the lock.
func (bundle *Bundle) write(page Page) (string, error) {
	if page.Kind == "" {
		return "", errors.New("wiki: page has no kind")
	}
	rel := page.Path
	if rel == "" {
		slug := newSlug(page.Origin, page.Published, pageTitleKey(page))
		if slug == "" {
			slug = newSlug(page.Origin, time.Now(), page.Title)
		}
		free, err := bundle.freePath(page.Kind.dir(), slug)
		if err != nil {
			return "", err
		}
		rel = free
	}
	data, err := page.Format()
	if err != nil {
		return "", err
	}
	file, err := bundle.abs(rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", fmt.Errorf("wiki: create %s: %w", path.Dir(rel), err)
	}
	if err := WriteFileAtomic(file, data, 0o644); err != nil {
		return "", fmt.Errorf("wiki: write %s: %w", rel, err)
	}
	return rel, nil
}

// SetStarred writes only the reader's mark on a page. It edits the frontmatter
// line in place instead of formatting the whole page, so a source's body and
// any fields another tool wrote are left byte-for-byte alone.
func (bundle *Bundle) SetStarred(rel string, starred bool) (Page, error) {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	file, err := bundle.abs(rel)
	if err != nil {
		return Page{}, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Page{}, fmt.Errorf("wiki: read %s: %w", rel, err)
	}
	if _, err := Parse(data); err != nil {
		return Page{}, fmt.Errorf("wiki: read %s: %w", rel, err)
	}
	crlf := strings.Contains(string(data), "\r\n")
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "---" {
		return Page{}, fmt.Errorf("wiki: write %s: no frontmatter block", rel)
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return Page{}, fmt.Errorf("wiki: write %s: unterminated frontmatter", rel)
	}
	starLine := -1
	for i := 1; i < end; i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "starred:") {
			starLine = i
			break
		}
	}
	switch {
	case starred && starLine >= 0:
		lines[starLine] = "starred: true"
	case starred:
		lines = append(lines[:end], append([]string{"starred: true"}, lines[end:]...)...)
	case starLine >= 0:
		lines = append(lines[:starLine], lines[starLine+1:]...)
	}
	out := strings.Join(lines, "\n")
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	if err := WriteFileAtomic(file, []byte(out), 0o644); err != nil {
		return Page{}, fmt.Errorf("wiki: write %s: %w", rel, err)
	}
	page, err := Parse([]byte(out))
	if err != nil {
		return Page{}, fmt.Errorf("wiki: read %s after write: %w", rel, err)
	}
	page.Path = rel
	return page, nil
}

// freePath returns dir/slug.md, adding -2, -3 and so on when that name is taken.
func (bundle *Bundle) freePath(dir, slug string) (string, error) {
	candidate := path.Join(dir, slug+".md")
	for attempt := 2; attempt < 1000; attempt++ {
		file, err := bundle.abs(candidate)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
			return candidate, nil
		}
		candidate = path.Join(dir, fmt.Sprintf("%s-%d.md", slug, attempt))
	}
	return candidate, nil
}

// pageTitleKey is what makes two deliveries of the same material the same page:
// the URL when there is one, the title otherwise.
func pageTitleKey(page Page) string {
	if key := NormalizeURL(page.URL); key != "" {
		return key
	}
	return strings.TrimSpace(page.Title)
}

// Remove deletes a page by its bundle-relative path.
func (bundle *Bundle) Remove(rel string) error {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	return bundle.remove(rel)
}

// remove is the unlocked half of Remove, for callers that already hold the lock.
func (bundle *Bundle) remove(rel string) error {
	if rel == "" {
		return errors.New("wiki: empty page path")
	}
	file, err := bundle.abs(rel)
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("wiki: remove %s: %w", rel, err)
	}
	return nil
}

// Exists reports whether a bundle-relative path is already taken. A path that
// escapes the bundle is not one of its pages, so it does not exist here.
func (bundle *Bundle) Exists(rel string) bool {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.exists(rel)
}

// exists is the unlocked half of Exists, for callers that already hold the lock.
func (bundle *Bundle) exists(rel string) bool {
	file, err := bundle.abs(rel)
	if err != nil {
		return false
	}
	_, err = os.Stat(file)
	return err == nil
}

package wiki

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// IngestEntry is one delivery the bundle did something with.
type IngestEntry struct {
	From  string
	To    string
	Title string
	// Reason is why a delivery was skipped: "duplicate", "empty", "unreadable".
	Reason string
}

// IngestFailure is one delivery that could not be taken in.
type IngestFailure struct {
	From string
	Err  string
}

// IngestReport is what a pass over the inbox found.
type IngestReport struct {
	Taken   []IngestEntry
	Updated []IngestEntry
	Skipped []IngestEntry
	Failed  []IngestFailure
}

// Empty reports whether the pass found nothing to do and nothing wrong.
func (report IngestReport) Empty() bool {
	return len(report.Taken) == 0 && len(report.Updated) == 0 &&
		len(report.Skipped) == 0 && len(report.Failed) == 0
}

// IngestOptions tunes one pass over the inbox.
type IngestOptions struct {
	// DryRun reports what would happen without moving or writing anything.
	DryRun bool
	// Now is the day stamped on pages that arrive without a date; the zero
	// value means today.
	Now time.Time
	// DefaultOrigin names the tool that delivered a file whose frontmatter has
	// no origin. It is what a hand-dropped file is recorded as.
	DefaultOrigin string
}

// Ingest takes every delivery in the inbox into the bundle. A delivery becomes
// a source page: its body is kept as it arrived, and what the bundle learned
// from it is written later, on a concept page, by the maintenance loop.
//
// Taking a delivery in removes it from the inbox, so an empty inbox means
// nothing is waiting and a non-empty one shows exactly what is behind. A
// delivery whose material is already in the bundle is skipped and left in the
// inbox, with the reason recorded, so a repeated export cannot quietly double
// the bundle.
func (bundle *Bundle) Ingest(options IngestOptions) (IngestReport, error) {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	return bundle.ingest(options)
}

// ingest is the unlocked half of Ingest. A single pass holds the lock from its
// first inbox read to its last removal, so no scan can see a delivery half
// taken in.
func (bundle *Bundle) ingest(options IngestOptions) (IngestReport, error) {
	var report IngestReport
	day := options.Now
	if day.IsZero() {
		day = time.Now()
	}
	origin := strings.TrimSpace(options.DefaultOrigin)
	if origin == "" {
		origin = "note"
	}

	files, err := bundle.inboxFiles()
	if err != nil {
		return report, err
	}
	if len(files) == 0 {
		return report, nil
	}

	seen, err := bundle.knownMaterial()
	if err != nil {
		return report, err
	}

	for _, rel := range files {
		page, err := bundle.readDelivery(rel, origin, day)
		if err != nil {
			report.Failed = append(report.Failed, IngestFailure{From: rel, Err: err.Error()})
			continue
		}
		if strings.TrimSpace(page.Body) == "" {
			report.Skipped = append(report.Skipped, IngestEntry{From: rel, Title: page.Title, Reason: "empty"})
			continue
		}
		key := materialKey(page)
		if key != "" {
			if at, ok := seen[key]; ok {
				report.Skipped = append(report.Skipped, IngestEntry{
					From: rel, To: at, Title: page.Title, Reason: "duplicate",
				})
				continue
			}
		}
		target, err := bundle.freePath(DirSources, newSlug(page.Origin, page.Published, key))
		if err != nil {
			report.Failed = append(report.Failed, IngestFailure{From: rel, Err: err.Error()})
			continue
		}
		if options.DryRun {
			report.Taken = append(report.Taken, IngestEntry{From: rel, To: target, Title: page.Title})
			if key != "" {
				seen[key] = target
			}
			continue
		}
		page.Kind = KindSource
		page.Path = target
		if _, err := bundle.write(page); err != nil {
			report.Failed = append(report.Failed, IngestFailure{From: rel, Err: err.Error()})
			continue
		}
		if err := bundle.remove(rel); err != nil {
			// The page is safely in sources/; a leftover copy in the inbox is
			// a duplicate the next pass will skip, not a lost delivery.
			report.Failed = append(report.Failed, IngestFailure{From: rel, Err: err.Error()})
			continue
		}
		report.Taken = append(report.Taken, IngestEntry{From: rel, To: target, Title: page.Title})
		if key != "" {
			seen[key] = target
		}
	}
	return report, nil
}

// inboxFiles lists the inbox in name order, so a pass takes deliveries in the
// order they arrived. Only Markdown and plain text are read: anything else in
// the inbox is left for whoever put it there to convert.
func (bundle *Bundle) inboxFiles() ([]string, error) {
	dir, err := bundle.abs(DirInbox)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("wiki: read inbox: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		switch strings.ToLower(path.Ext(entry.Name())) {
		case ".md", ".txt":
			names = append(names, path.Join(DirInbox, entry.Name()))
		}
	}
	sort.Strings(names)
	return names, nil
}

// readDelivery reads one inbox file. A file without frontmatter is taken as
// plain material — a note dropped in by hand — rather than refused, because the
// inbox's contract is "put Markdown here", not "write this YAML".
func (bundle *Bundle) readDelivery(rel, origin string, day time.Time) (Page, error) {
	file, err := bundle.abs(rel)
	if err != nil {
		return Page{}, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Page{}, fmt.Errorf("read: %w", err)
	}
	page, parseErr := Parse(data)
	if parseErr != nil {
		if !errors.Is(parseErr, ErrNoFrontmatter) {
			return Page{}, parseErr
		}
		body := strings.ReplaceAll(string(bytes.ToValidUTF8(data, nil)), "\r\n", "\n")
		page = Page{Kind: KindSource, Title: titleFromBody(body), Body: body}
	}
	if page.Origin == "" {
		page.Origin = origin
	}
	if page.Published.IsZero() {
		page.Published = day
	}
	if page.Kind != KindSource && page.Kind != "" {
		// The inbox delivers material; what the material taught is a concept
		// page, and writing one here would let a mislabelled file skip review.
		page.Kind = KindSource
	}
	if page.Updated.IsZero() {
		page.Updated = day
	}
	return page, nil
}

// SourceIndex maps the identity of every piece of material the bundle already
// holds to the page it lives on. A delivery tool calls it before sending
// anything, so a re-export does not queue pages that are already here.
func (bundle *Bundle) SourceIndex() (map[string]string, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.knownMaterial()
}

// knownMaterial indexes what the bundle already holds by the key that makes two
// deliveries the same: the normalised URL, else the title.
func (bundle *Bundle) knownMaterial() (map[string]string, error) {
	pages, err := bundle.pagesIn(KindSource.dir())
	if err != nil {
		return nil, err
	}
	seen := make(map[string]string, len(pages))
	for _, page := range pages {
		if key := materialKey(page); key != "" {
			seen[key] = page.Path
		}
	}
	return seen, nil
}

// materialKey is the identity of one piece of material.
func materialKey(page Page) string {
	if key := NormalizeURL(page.URL); key != "" {
		return key
	}
	title := strings.TrimSpace(strings.ToLower(page.Title))
	if title == "" {
		return ""
	}
	return "title:" + title
}

// InboxCount reports how many deliveries are waiting.
func (bundle *Bundle) InboxCount() int {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.inboxCount()
}

// inboxCount is the unlocked half of InboxCount.
func (bundle *Bundle) inboxCount() int {
	files, err := bundle.inboxFiles()
	if err != nil {
		return 0
	}
	return len(files)
}

// Deliver writes a page into the inbox. It is the one call a source tool — the
// WeChat assistant, a document converter, a future bookmark importer — needs:
// the tool describes what it has, and the bundle decides where it lands.
//
// A delivery already in the inbox under the same identity is replaced, so a
// re-export refreshes the pending copy instead of queueing a second one.
func (bundle *Bundle) Deliver(page Page) (string, error) {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	return bundle.deliver(page)
}

// deliver is the unlocked half of Deliver.
func (bundle *Bundle) deliver(page Page) (string, error) {
	if strings.TrimSpace(page.Body) == "" {
		return "", errors.New("wiki: delivery has no body")
	}
	if page.Kind == "" {
		page.Kind = KindSource
	}
	key := materialKey(page)
	slug := newSlug(page.Origin, page.Published, key)
	rel := path.Join(DirInbox, slug+".md")
	if bundle.exists(rel) {
		page.Path = rel
	} else {
		page.Path = ""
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
		return "", fmt.Errorf("wiki: create inbox: %w", err)
	}
	if err := WriteFileAtomic(file, data, 0o644); err != nil {
		return "", fmt.Errorf("wiki: write delivery: %w", err)
	}
	return rel, nil
}

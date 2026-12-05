package wiki

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Kind is a page's `type` field in the Open Knowledge Format. The format
// requires the field to exist and says nothing about its values, so this set is
// the bundle's own vocabulary.
type Kind string

const (
	// KindSource is one piece of material as it arrived: an article, a note, a
	// converted document. Its body is the material itself, not a summary.
	KindSource Kind = "Source"
	// KindConcept is one idea the material taught, written in the bundle's own
	// words and linked to the sources it came from.
	KindConcept Kind = "Concept"
	// KindProject is an external project — a repository, a product, a paper —
	// that several pages refer to.
	KindProject Kind = "Project"
	// KindClaim is one statement that can be checked against the world, with
	// the verdict the check returned.
	KindClaim Kind = "Claim"
	// KindPerson is someone whose work the bundle cites.
	KindPerson Kind = "Person"
)

// Dir returns the bundle directory this kind is written to.
func (kind Kind) dir() string {
	switch kind {
	case KindConcept:
		return DirConcepts
	case KindProject:
		return DirProjects
	case KindClaim:
		return DirClaims
	case KindPerson:
		return DirPeople
	}
	return DirSources
}

// known reports whether this build writes and reads pages of this kind. A page
// with any other type is kept on disk untouched and listed as unknown.
func (kind Kind) known() bool {
	switch kind {
	case KindSource, KindConcept, KindProject, KindClaim, KindPerson:
		return true
	}
	return false
}

// allKinds is the menu order the index and the settings page use.
var allKinds = []Kind{KindSource, KindConcept, KindProject, KindClaim, KindPerson}

// Confidence is a page's own estimate of how settled its content is. It is a
// peer's opinion, not a verdict: the maintenance loop writes it, and a lower
// value is a sign to look rather than a sign to discard.
type Confidence string

const (
	ConfidenceUnverified Confidence = "unverified"
	ConfidenceLikely     Confidence = "likely"
	ConfidenceVerified   Confidence = "verified"
	ConfidenceDisputed   Confidence = "disputed"
)

// known reports whether a page's confidence is one this bundle understands. A
// value written by hand that is not in the set is treated as a shape problem
// rather than silently passed through: the standard's gates read this field.
func (confidence Confidence) known() bool {
	switch confidence {
	case ConfidenceUnverified, ConfidenceLikely, ConfidenceVerified, ConfidenceDisputed:
		return true
	}
	return false
}

// ErrNoFrontmatter says a file does not begin with a frontmatter block, so it
// is not a page this bundle wrote.
var ErrNoFrontmatter = errors.New("wiki: no frontmatter block")

// Page is one Markdown file of the bundle: its frontmatter and its body.
type Page struct {
	Kind Kind
	// Title is what the page is called. A page without one falls back to the
	// first heading of its body, and to its file name after that.
	Title       string
	Description string
	// Origin names the tool that delivered the material, when the bundle did
	// not write the page itself: "wechat", "note", "docx", "pdf", "web".
	Origin string
	URL    string
	Author string
	// Published is when the material was first published, not when it was
	// taken in.
	Published time.Time
	// Updated is when this page last changed under maintenance. It is what a
	// reader should trust when the published date is old.
	Updated time.Time
	Tags    []string
	// Aliases are other names a reader may use for this page. They are not
	// separate pages: they widen search and duplicate detection without adding a
	// second identity to the bundle.
	Aliases    []string
	Starred    bool
	Sources    []string
	Confidence Confidence
	// Score is the review total, on the same hundred-point scale as wiki.yaml.
	// Round is the loop that produced the page, ReviewedBy who scored it. They
	// are written only when a review actually happened, so a hand-written page
	// carries no claim of having been checked.
	Score      int    `json:"score,omitempty"`
	Round      int    `json:"round,omitempty"`
	ReviewedBy string `json:"reviewed_by,omitempty"`
	Body       string
	// BodyLine is the line the body starts on, counting from 1. A report that
	// names a line should name the one an editor shows, not one counted from
	// the end of the frontmatter.
	BodyLine int

	// Path is the page's place inside the bundle, with forward slashes. It is
	// empty for a page that has not been written yet.
	Path string
}

// frontmatter is the on-disk shape. Field order here is the order written to
// the file, and it is chosen so the most identifying fields come first: a diff
// or an editor's preview shows type and title before anything else.
type frontmatter struct {
	Type        string   `yaml:"type"`
	Title       string   `yaml:"title,omitempty"`
	Description string   `yaml:"description,omitempty"`
	Origin      string   `yaml:"origin,omitempty"`
	URL         string   `yaml:"url,omitempty"`
	Author      string   `yaml:"author,omitempty"`
	Published   string   `yaml:"published,omitempty"`
	Updated     string   `yaml:"updated,omitempty"`
	Tags        []string `yaml:"tags,omitempty"`
	Aliases     []string `yaml:"aliases,omitempty"`
	Starred     bool     `yaml:"starred,omitempty"`
	Sources     []string `yaml:"sources,omitempty"`
	Confidence  string   `yaml:"confidence,omitempty"`
	Score       int      `yaml:"score,omitempty"`
	Round       int      `yaml:"round,omitempty"`
	ReviewedBy  string   `yaml:"reviewed_by,omitempty"`
}

// dateLayout is the one date form the bundle writes. A time of day adds nothing
// to a knowledge page and makes diffs noisier, so pages carry the day only.
const dateLayout = "2006-01-02"

// Slug is the page's file name without the extension.
func (page Page) Slug() string {
	if page.Path == "" {
		return ""
	}
	base := path.Base(page.Path)
	return strings.TrimSuffix(base, path.Ext(base))
}

// Dir is the bundle directory the page lives in.
func (page Page) Dir() string {
	if page.Path == "" {
		return page.Kind.dir()
	}
	return path.Dir(page.Path)
}

// normalizeKind accepts the lower-case spelling the standard's examples use
// and the canonical spelling the program writes. A hand-written `type: concept`
// is the same page as `type: Concept`; treating it as an unknown kind would
// make the documented example fail every kind-specific check.
func normalizeKind(value string) Kind {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "source":
		return KindSource
	case "concept":
		return KindConcept
	case "project":
		return KindProject
	case "claim":
		return KindClaim
	case "person":
		return KindPerson
	}
	return Kind(strings.TrimSpace(value))
}

// Format renders the page as the bytes written to disk.
func (page Page) Format() ([]byte, error) {
	kind := normalizeKind(string(page.Kind))
	if kind == "" {
		kind = KindSource
	}
	fm := frontmatter{
		Type:        string(kind),
		Title:       strings.TrimSpace(page.Title),
		Description: strings.TrimSpace(page.Description),
		Origin:      strings.TrimSpace(page.Origin),
		URL:         strings.TrimSpace(page.URL),
		Author:      strings.TrimSpace(page.Author),
		Tags:        normalizeTags(page.Tags),
		Aliases:     normalizeTags(page.Aliases),
		Starred:     page.Starred,
		Sources:     normalizeRefs(page.Sources),
		Confidence:  string(page.Confidence),
		Score:       page.Score,
		Round:       page.Round,
		ReviewedBy:  strings.TrimSpace(page.ReviewedBy),
	}
	if !page.Published.IsZero() {
		fm.Published = page.Published.Format(dateLayout)
	}
	if !page.Updated.IsZero() {
		fm.Updated = page.Updated.Format(dateLayout)
	}
	head, err := yaml.Marshal(fm)
	if err != nil {
		return nil, fmt.Errorf("wiki: format frontmatter: %w", err)
	}
	var buf bytes.Buffer
	buf.Grow(len(head) + len(page.Body) + 12)
	buf.WriteString("---\n")
	buf.Write(head)
	buf.WriteString("---\n\n")
	buf.WriteString(strings.TrimLeft(page.Body, "\r\n"))
	if !bytes.HasSuffix(buf.Bytes(), []byte("\n")) {
		buf.WriteString("\n")
	}
	return buf.Bytes(), nil
}

// Parse reads a page from the bytes of a Markdown file.
func Parse(data []byte) (Page, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	head, body, bodyLine, ok := splitFrontmatter(text)
	if !ok {
		return Page{}, ErrNoFrontmatter
	}
	var fm frontmatter
	if err := yaml.Unmarshal([]byte(head), &fm); err != nil {
		return Page{}, fmt.Errorf("wiki: read frontmatter: %w", err)
	}
	page := Page{
		Kind:        normalizeKind(fm.Type),
		Title:       strings.TrimSpace(fm.Title),
		Description: strings.TrimSpace(fm.Description),
		Origin:      strings.TrimSpace(fm.Origin),
		URL:         strings.TrimSpace(fm.URL),
		Author:      strings.TrimSpace(fm.Author),
		Published:   parseDate(fm.Published),
		Updated:     parseDate(fm.Updated),
		Tags:        normalizeTags(fm.Tags),
		Aliases:     normalizeTags(fm.Aliases),
		Starred:     fm.Starred,
		Sources:     normalizeRefs(fm.Sources),
		Confidence:  Confidence(strings.TrimSpace(fm.Confidence)),
		Score:       fm.Score,
		Round:       fm.Round,
		ReviewedBy:  strings.TrimSpace(fm.ReviewedBy),
		Body:        body,
		BodyLine:    bodyLine,
	}
	if page.Kind == "" {
		// The format requires a type. A file that lost it is still material,
		// and refusing to read it would lose the body for no gain.
		page.Kind = KindSource
	}
	if page.Title == "" {
		page.Title = titleFromBody(body)
	}
	return page, nil
}

// splitFrontmatter cuts a leading --- block from the body. The closing fence
// must start its own line, so a --- inside the body never ends the block. It
// also reports the line the body begins on, which is where a link report has to
// point if the line number is to match what an editor shows.
func splitFrontmatter(text string) (head, body string, bodyLine int, ok bool) {
	if !strings.HasPrefix(text, "---") {
		return "", "", 0, false
	}
	rest := strings.TrimPrefix(text, "---")
	rest = strings.TrimPrefix(rest, "\n")
	offset := 0
	for offset <= len(rest) {
		end := strings.IndexByte(rest[offset:], '\n')
		var line string
		if end < 0 {
			line = rest[offset:]
		} else {
			line = rest[offset : offset+end]
		}
		if strings.TrimSpace(line) == "---" {
			head = rest[:offset]
			if end < 0 {
				return head, "", 0, true
			}
			start := offset + end + 1
			tail := rest[start:]
			trimmed := strings.TrimLeft(tail, "\n")
			skipped := len(tail) - len(trimmed)
			// One line for the opening fence, the ones the head took, one for
			// the closing fence, then the blank lines before the body.
			bodyLine = 2 + strings.Count(rest[:start], "\n") + skipped
			return head, trimmed, bodyLine, true
		}
		if end < 0 {
			break
		}
		offset += end + 1
	}
	return "", "", 0, false
}

// titleFromBody takes the first Markdown heading as a page's title, so a
// hand-written file needs no title in its frontmatter.
func titleFromBody(body string) string {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		title := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		if title != "" {
			return title
		}
	}
	return ""
}

func parseDate(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	for _, layout := range []string{dateLayout, time.RFC3339, "2006-01-02 15:04:05"} {
		if when, err := time.Parse(layout, value); err == nil {
			return when
		}
	}
	return time.Time{}
}

// normalizeTags trims, drops empties, collapses case-insensitive duplicates and
// keeps the order the page gave, so a round trip does not reorder the file.
func normalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeRefs(refs []string) []string {
	if len(refs) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(refs))
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		ref = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(ref), ".md"))
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// newSlug names a page by its origin, the day it arrived and a short digest of
// what makes it unique. A readable title would be nicer, but Chinese titles do
// not survive a file name intact, and a digest keeps a re-delivery of the same
// material landing on the same file.
func newSlug(origin string, day time.Time, identity string) string {
	prefix := slugWord(origin)
	if prefix == "" {
		prefix = "item"
	}
	if day.IsZero() {
		day = time.Now()
	}
	sum := sha1.Sum([]byte(identity))
	return fmt.Sprintf("%s-%s-%s", prefix, day.Format("20060102"), hex.EncodeToString(sum[:])[:6])
}

// slugWord keeps the letters and digits of an origin name and lowercases them,
// so "WeChat" and "wechat" name the same source.
func slugWord(value string) string {
	var buf strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			buf.WriteRune(r)
		}
	}
	return buf.String()
}

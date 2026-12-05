package wiki

import (
	"errors"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

// A draft is a page the maintenance loop wrote and has not promoted. It lives in
// its own directory for one reason: the standard decides what counts as
// knowledge, and a page that has not passed it must not be counted, indexed or
// searched as if it had. Keeping drafts out of pageDirs is what makes that true
// without any extra flag.

// Drafts lists the candidates waiting to be promoted, in path order.
func (bundle *Bundle) Drafts() ([]Page, error) {
	bundle.mu.RLock()
	defer bundle.mu.RUnlock()
	return bundle.pagesIn(DirDrafts)
}

// WriteDraft stores a candidate page under drafts/ and returns its path.
//
// The slug comes from the caller rather than from a hash, because a concept's
// file name is read by people: the standard asks for `local-llm-inference.md`,
// not `item-20261202-9f3a1c.md`. An unusable slug falls back to the hashed one
// the rest of the bundle uses, so a page is never lost to a naming mistake.
func (bundle *Bundle) WriteDraft(slug string, page Page) (string, error) {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	return bundle.writeDraft(slug, page)
}

// writeDraft is the unlocked half of WriteDraft.
func (bundle *Bundle) writeDraft(slug string, page Page) (string, error) {
	page.Kind = KindConcept
	slug = SlugFor(slug)
	if slug == "" {
		slug = newSlug("draft", page.Updated, page.Title)
	}
	rel, err := bundle.freePath(DirDrafts, slug)
	if err != nil {
		return "", err
	}
	page.Path = rel
	return bundle.write(page)
}

// Promote moves a draft into concepts/ and returns its new path. The page is
// written first and the draft removed after, so a failure never leaves the
// library without the page it was about to gain.
func (bundle *Bundle) Promote(rel string) (string, error) {
	bundle.mu.Lock()
	defer bundle.mu.Unlock()
	return bundle.promote(rel)
}

// promote is the unlocked half of Promote. Writing the page before removing
// the draft is what keeps a failure from losing the page altogether.
func (bundle *Bundle) promote(rel string) (string, error) {
	// A prefix check is not a boundary: "drafts/../../../x.md" starts with
	// "drafts/" but names a file outside the bundle. Compare resolved paths so
	// only a page that really sits under drafts/ can be promoted.
	base, err := bundle.abs(DirDrafts)
	if err != nil {
		return "", err
	}
	target, err := bundle.abs(rel)
	if err != nil {
		return "", errors.New("wiki: not a draft: " + rel)
	}
	inside, err := filepath.Rel(base, target)
	if err != nil || inside == ".." ||
		strings.HasPrefix(inside, ".."+string(filepath.Separator)) || filepath.IsAbs(inside) {
		return "", errors.New("wiki: not a draft: " + rel)
	}
	page, err := bundle.read(rel)
	if err != nil {
		return "", err
	}
	// The draft's own file name becomes the concept's: the slug is what links
	// already pointed at, and renaming it on promotion would break them.
	slug := strings.TrimSuffix(path.Base(rel), ".md")
	target, err = bundle.freePath(DirConcepts, slug)
	if err != nil {
		return "", err
	}
	page.Path = target
	page.Kind = KindConcept
	written, err := bundle.write(page)
	if err != nil {
		return "", err
	}
	if err := bundle.remove(rel); err != nil {
		return "", err
	}
	return written, nil
}

// SlugFor turns a title or a suggested name into a file name the bundle can use:
// lower-case ASCII letters, digits and single hyphens.
//
// Chinese titles have nothing to keep, so they come back empty and the caller's
// fallback decides. That is deliberate: a file name made of pinyin would be
// unreadable to half the readers and wrong to the other half.
func SlugFor(raw string) string {
	var buf strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			buf.WriteRune(r)
			dash = false
		case unicode.IsSpace(r) || r == '-' || r == '_' || r == '/':
			if buf.Len() > 0 && !dash {
				buf.WriteByte('-')
				dash = true
			}
		}
		if buf.Len() >= 60 {
			break
		}
	}
	return strings.Trim(buf.String(), "-")
}

// DraftPath is where a draft with this slug would go, for a caller that needs
// the path before writing.
func (bundle *Bundle) DraftPath(slug string) string {
	return path.Join(DirDrafts, SlugFor(slug)+".md")
}

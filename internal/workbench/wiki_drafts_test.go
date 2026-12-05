package workbench

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"motty/internal/wiki"
)

// A draft is kept out of the index on purpose, which means the only way to read
// one is a list that knows what it is holding. This is the acceptance path M1
// asks for: a person must be able to open what a round wrote and look at it.
func TestTheLandingPageOpensAWaitingDraft(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	bundle := state.wiki.bundle
	rel, err := bundle.WriteDraft("draft-one", wiki.Page{
		Title:      "草稿一",
		Body:       "# 草稿一\n\n这是评审还没通过的一段话。\n",
		Confidence: wiki.ConfidenceLikely,
		Round:      2,
		Score:      62,
	})
	if err != nil {
		t.Fatal(err)
	}
	state.reloadWiki()

	if len(state.wiki.drafts) != 1 {
		t.Fatalf("landing page counted %d drafts, want 1", len(state.wiki.drafts))
	}
	canvas, _ := paintedTexts(state)
	if _, ok := canvasHit(canvas.Hits(), hitWikiDrafts); !ok {
		t.Fatal("the landing page offers no way into the drafts")
	}

	state.Click(hitWikiDrafts)
	if state.wiki.view != wikiViewDrafts {
		t.Fatalf("view = %v, want the draft list", state.wiki.view)
	}
	if state.wiki.open != rel {
		t.Fatalf("open = %q, want %q", state.wiki.open, rel)
	}
	if state.wiki.detail.Title != "草稿一" {
		t.Fatalf("detail title = %q, want 草稿一", state.wiki.detail.Title)
	}
	if len(state.wiki.blocks) == 0 {
		t.Fatal("the open draft has no body blocks")
	}

	// The page says both what it is and where it came from: a reader deciding
	// about a draft needs the score, not only the text.
	_, texts := paintedTexts(state)
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"草稿一", "草稿", "第 2 轮", "62 分"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("the draft page does not mention %q; it says:\n%s", want, joined)
		}
	}
}

// A draft must stay out of the search. It is outside the index, and a query
// that returns it would make "not knowledge yet" a claim nobody can trust.
func TestADraftIsNotSearchable(t *testing.T) {
	state := newWikiState(t)
	if _, err := state.wiki.bundle.WriteDraft("hidden-one", wiki.Page{
		Title: "草稿里的独有词",
		Body:  "草稿里的独有词只出现在这里。\n",
	}); err != nil {
		t.Fatal(err)
	}
	state.reloadWiki()

	state.wiki.query = *text.NewEditor("独有词")
	state.wikiRunSearch(false)
	for _, hit := range state.wiki.hits {
		if hit.Page.Path == "drafts/hidden-one.md" {
			t.Fatal("a search returned a page that has not been promoted")
		}
	}
}

// Esc is the way back from every shape of the page, and the draft list is a
// shape. A reader who can get in but not out is stuck in a side room.
func TestEscapeLeavesTheDrafts(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	if _, err := state.wiki.bundle.WriteDraft("draft-one", wiki.Page{
		Title: "草稿一", Body: "正文\n",
	}); err != nil {
		t.Fatal(err)
	}
	state.reloadWiki()
	state.Click(hitWikiDrafts)
	if state.wiki.view != wikiViewDrafts {
		t.Fatalf("setup: view = %v", state.wiki.view)
	}

	result := state.Key(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !result.Handled {
		t.Fatal("Esc was not handled in the draft list")
	}
	if state.wiki.view != wikiViewHome {
		t.Fatalf("view = %v after Esc, want the landing page", state.wiki.view)
	}
}

// The arrow keys read the list without the mouse, the same way they read search
// results. The drafts view has no query box, so a row is the only thing focus
// can be on and the keys need no second condition.
func TestArrowKeysWalkTheDrafts(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	for _, slug := range []string{"draft-a", "draft-b"} {
		if _, err := state.wiki.bundle.WriteDraft(slug, wiki.Page{
			Title: slug, Body: slug + " 的正文\n",
		}); err != nil {
			t.Fatal(err)
		}
	}
	state.reloadWiki()
	state.Click(hitWikiDrafts)
	if len(state.wiki.rows) != 2 {
		t.Fatalf("the list holds %d drafts, want 2", len(state.wiki.rows))
	}
	first := state.wiki.open

	result := state.Key(gfx.KeyEvent{Key: gfx.KeyDown, Target: hitWikiDraft.At(0)})
	if !result.Handled {
		t.Fatal("Down was not handled in the draft list")
	}
	if state.wiki.open == first {
		t.Fatal("Down did not open the next draft")
	}
	if state.wiki.detail.Title == "" {
		t.Fatal("the next draft opened without a title")
	}
}

// An empty list is a normal state and says what it is for. A blank pane would
// read as a panel that failed to load.
func TestAnEmptyDraftListSaysWhatItIsFor(t *testing.T) {
	state := newWikiState(t)
	state.setActiveSection(sectionWiki)
	state.openWikiDrafts()
	if state.wiki.view != wikiViewDrafts {
		t.Fatalf("view = %v, want the draft list", state.wiki.view)
	}
	if len(state.wiki.drafts) != 0 {
		t.Fatalf("the seeded library has %d drafts, want none", len(state.wiki.drafts))
	}
	_, texts := paintedTexts(state)
	if !strings.Contains(strings.Join(texts, "\n"), "没有待定的草稿") {
		t.Fatalf("the empty draft list does not explain itself: %v", texts)
	}
}

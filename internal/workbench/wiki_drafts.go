package workbench

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/wiki"
)

// The drafts view is how a reader looks at what the growth loop wrote and the
// standard has not passed yet. Drafts are deliberately outside the index, the
// search and the counts: a page that has not met the bar must not be findable
// as if it had. That decision leaves one gap — a page nobody can open cannot be
// checked by a person either — so this list is the one door into them, and it
// says on every row that what is behind it is a candidate rather than
// knowledge.

// openWikiDrafts shows the candidates waiting to be promoted, reading them from
// disk first: a round may have written one since the library was last counted,
// and opening an empty list that is not empty is worse than one extra scan of a
// small directory.
func (state *State) openWikiDrafts() {
	view := &state.wiki
	if view.bundle == nil {
		return
	}
	view.view = wikiViewDrafts
	view.hits = nil
	view.searched = false
	state.setWikiStatus("", wikiToneQuiet)
	state.reloadWikiDrafts()
}

// reloadWikiDrafts rereads the drafts directory and keeps the open draft if it
// is still there. Promotion or a second round can remove the page that was on
// screen; leaving it there would show a draft the bundle no longer holds.
func (state *State) reloadWikiDrafts() {
	view := &state.wiki
	if view.bundle == nil {
		view.drafts = nil
		view.rows = nil
		return
	}
	drafts, err := view.bundle.Drafts()
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	state.applyWikiDrafts(drafts)
}

// applyWikiDrafts rebuilds the list and the open page from a set of drafts. It
// takes the pages rather than reading them so a reload that has already walked
// the directory does not walk it again.
func (state *State) applyWikiDrafts(drafts []wiki.Page) {
	view := &state.wiki
	view.drafts = drafts
	view.rows = append([]wiki.Page(nil), drafts...)
	for index, page := range view.rows {
		if page.Path == view.open {
			// The open draft is read again: a refresh that leaves an edited
			// body on screen is a refresh the reader cannot trust.
			state.openWikiDraft(index)
			return
		}
	}
	if len(view.rows) == 0 {
		view.open = ""
		view.detail = wiki.Page{}
		view.blocks = nil
		view.detailEmpty = false
		return
	}
	// Open the first candidate so the pane beside the list is never blank: a
	// list of titles and an empty page reads as a failure to load.
	state.openWikiDraft(0)
}

// openWikiDraft opens the candidate a row names. The list page carries no body
// — pagesIn reads frontmatter for the list — so the text comes from the file.
func (state *State) openWikiDraft(index int) {
	view := &state.wiki
	if view.bundle == nil || index < 0 || index >= len(view.rows) {
		return
	}
	full, err := view.bundle.Read(view.rows[index].Path)
	if err != nil {
		state.setWikiStatus(err.Error(), wikiToneDanger)
		return
	}
	state.showWikiDetail(full)
}

// declareWikiDrafts draws the candidates: what is waiting, then the one that is
// open. It shares the results view's geometry on purpose — the left list and
// the page beside it are the same two panes — while the wording keeps saying
// that these pages are not part of the library yet.
func (state *State) declareWikiDrafts(c ui.C) {
	view := &state.wiki
	pal := state.pal
	metrics := state.theme.Metrics

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(56).FillWidth().PadSides(16, 16, 0, 16).Gap(8).Items(ui.Center).Children(func() {
			ui.Button(c, state.wikiText("Back", "返回")).Small().Outline().Shrink(0).
				Hit(hitWikiHome, state.wikiText("Back", "返回"))
			ui.Text(c, state.wikiDraftLine()).FontSize(metrics.FontSizeS).
				Color(state.wikiDraftLineColor()).Grow(1).Ellipsis()
			state.wikiActionButton(c, hitWikiRefresh, state.wikiText("Refresh", "刷新"), true, wikiButtonAction)
			if state.wiki.open != "" {
				state.wikiActionButton(c, hitWikiDraftFile, state.wikiText("Open file", "打开文件"), true, wikiButtonAction)
			}
		})
		if len(view.drafts) == 0 {
			state.declareWikiNoDrafts(c)
			return
		}
		ui.Row(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).Width(300).FillHeight().Children(func() {
				state.declareWikiDraftList(c)
			})
			ui.Slot(c).Width(1).FillHeight().Background(pal.line)
			ui.Column(c).Grow(1).FillHeight().Children(func() {
				state.declareWikiDetail(c)
			})
		})
	})
}

// revealWikiDraft opens the folder holding the draft that is on screen. The
// page is kept out of the index and search on purpose, so there is no other
// way for a person to take the text into their own editor.
func (state *State) revealWikiDraft() {
	view := &state.wiki
	if view.bundle == nil || view.open == "" {
		return
	}
	path := filepath.Join(view.bundle.Root(), filepath.FromSlash(view.open))
	state.revealLocalPath(path,
		state.wikiText("Draft file", "草稿文件"),
		state.wikiText("Could not open the draft folder.", "无法打开草稿所在目录。"),
		state.wikiText("The draft file no longer exists.", "草稿文件已不存在。"))
}

// declareWikiNoDrafts is the whole page when nothing is waiting. A draft list
// is only ever empty because a round has not run or everything it wrote was
// promoted, and both are worth saying in one sentence rather than in a blank
// pane.
func (state *State) declareWikiNoDrafts(c ui.C) {
	metrics := state.theme.Metrics
	message := state.wikiText(
		"Nothing is waiting. A round writes each page it could not promote here, "+
			"so a person can look at it before it becomes knowledge.",
		"没有待定的草稿。跑一轮之后，没过门槛的页面会先出现在这里，"+
			"等人看过再决定要不要收进知识库。")
	ui.Column(c).Fill().Children(func() {
		ui.Spacer(c).Grow(2).Basis(0)
		ui.Column(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Wrap(c, message).MaxWidth(460).FontSize(metrics.FontSizeS).
				Color(state.pal.muted).LineHeight(22).TextCenter()
		})
		ui.Spacer(c).Grow(3).Basis(0)
	})
}

// declareWikiDraftList lists the candidates by name, with the round that wrote
// them and the score it gave. Those two numbers are what a person checking a
// draft actually reads: a page held back at 62 and one held back at 79 are not
// the same decision.
func (state *State) declareWikiDraftList(c ui.C) {
	view := &state.wiki
	list := ui.Scroll(c).FillHeight().FillWidth().Shrink(0).Gap(1)
	list.Children(func() {
		for index, page := range view.rows {
			state.declareWikiDraftRow(c, index, page)
		}
	})
}

// declareWikiDraftRow declares one candidate row.
func (state *State) declareWikiDraftRow(c ui.C, index int, page wiki.Page) {
	view := &state.wiki
	metrics := state.theme.Metrics
	selected := page.Path == view.open
	background := gfx.Color{}
	if selected {
		background = state.pal.surfaceSoft
	}
	title := page.Title
	if title == "" {
		title = page.Slug()
	}
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).Height(wikiResultRowHeight).FillWidth().PadSides(16, 14, 0, 12).Gap(6).
			Background(background).Items(ui.Center).Hit(hitWikiDraft.At(index), title).
			Children(func() {
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(metrics.FontSizeS).Color(state.pal.text).Ellipsis()
					ui.Text(c, state.wikiDraftFacts(page)).FontSize(metrics.FontSizeS).
						LineHeight(16).Color(state.pal.muted).Ellipsis()
				})
			})
		state.declareWikiRowDivider(c, selected, 16, 14)
	})
}

// wikiDraftFacts is the line under a candidate's name: which round wrote it and
// what it scored. Either can be missing — a page written by hand and left in
// drafts has neither — and a missing number is said in words rather than shown
// as a zero that looks like a failing score.
func (state *State) wikiDraftFacts(page wiki.Page) string {
	parts := make([]string, 0, 2)
	if page.Round > 0 {
		parts = append(parts, state.wikiText(
			"round "+strconv.Itoa(page.Round), "第 "+strconv.Itoa(page.Round)+" 轮"))
	}
	if page.Score > 0 {
		parts = append(parts, state.wikiText(
			strconv.Itoa(page.Score)+" points", strconv.Itoa(page.Score)+" 分"))
	}
	if len(parts) == 0 {
		return state.wikiText("not reviewed", "未评审")
	}
	return strings.Join(parts, " · ")
}

// wikiDraftLine is what the toolbar says above the list. It names the count and
// the standing of the pages in it, so the number is never read as "pages of the
// library".
func (state *State) wikiDraftLine() string {
	count := len(state.wiki.drafts)
	if count == 0 {
		return state.wikiText("No drafts", "没有草稿")
	}
	return state.wikiText(
		countWords(count, "draft", "drafts")+" waiting · not in search or the index",
		strconv.Itoa(count)+" 篇草稿待定 · 不进搜索与索引")
}

// wikiDraftLineColor keeps the line quiet. A draft is a normal part of a round,
// not a problem: a page held back is the standard working, and painting it in a
// warning colour would ask the reader to fix something that is not broken.
func (state *State) wikiDraftLineColor() gfx.Color {
	if len(state.wiki.drafts) == 0 {
		return state.pal.muted
	}
	return state.pal.info
}

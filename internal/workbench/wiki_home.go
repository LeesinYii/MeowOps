package workbench

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/wiki"
	"motty/internal/workbench/icons"
)

// wikiVoiceIcon is the microphone in the search box.
var wikiVoiceIcon = icons.Voice

// wikiSearchWidth is how wide the search box gets on the landing page. Wider
// reads as a form; this is one field and one question.
const wikiSearchWidth = float32(520)

// wikiFieldHeight is the height of the search box in both shapes of the page:
// the same question in the same box, whether it sits alone on the landing page
// or in the toolbar above the results. Two heights for one control made going
// back and forth look like landing on a different page.
const wikiFieldHeight = float32(40)

// wikiStarSlot is the width a star takes in a list row. Every row reserves it,
// starred or not, so titles line up down the list.
const wikiStarSlot = float32(11)

// wikiReadWidth is how wide a paragraph is allowed to get before it stops being
// readable. It only binds on a wide window; the column still fills a narrow one.
const wikiReadWidth = float32(720)

// wikiResultRowHeight is one search result: a title and two lines of context.
const wikiResultRowHeight = float32(58)

// wikiRecentLimit is how many pages the landing page lists.
const wikiRecentLimit = 6

// declareWikiWorkspace declares the knowledge base. It has two shapes: the
// landing page, which asks what you are looking for, and the results of having
// asked. Both are the same page so the menu keeps one entry and the reader keeps
// one place for both.
func (state *State) declareWikiWorkspace(c ui.C) {
	state.pumpWiki()
	state.pumpWikiRound()
	state.pumpWikiVoice()
	state.ensureWikiLoaded()
	switch state.wiki.view {
	case wikiViewResults:
		state.declareWikiResults(c)
	case wikiViewDrafts:
		state.declareWikiDrafts(c)
	default:
		state.declareWikiHome(c)
	}
}

// declareWikiHome is the page the window opens on: one question, the state of
// the library, and what changed lately. It has no list, because a list of three
// thousand titles is not the way anyone finds anything.
func (state *State) declareWikiHome(c ui.C) {
	view := &state.wiki
	pal := state.pal
	metrics := state.theme.Metrics

	// The landing page asks one question, so the cursor starts in the box that
	// asks it. One shot on purpose: asking on every paint would take the focus
	// back from whatever the reader had clicked a frame earlier.
	if view.wantFocus {
		c.Canvas().RequestFocusOnce(hitWikiQuery)
		view.wantFocus = false
	}

	ui.Column(c).Fill().PadSides(24, 24, 0, 24).Children(func() {
		ui.Spacer(c).Grow(2).Basis(0)
		ui.Column(c).FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Text(c, state.wikiText("Knowledge base", "知识库")).FontSize(metrics.FontSizeL).
				Weight(gfx.WeightMedium).Color(pal.text)
			ui.Text(c, state.wikiHomeSubtitle()).FontSize(metrics.FontSizeS).Color(pal.muted)
			// A broken link is not one number in a summary: it is the one line
			// on this page that asks the reader to do something, so it gets a
			// colour of its own instead of being folded into a grey sentence.
			if broken := view.stats.Broken; broken > 0 {
				ui.Text(c, state.wikiText(
					countWords(broken, "broken link", "broken links"),
					strconv.Itoa(broken)+" 处断链")).FontSize(metrics.FontSizeS).
					Color(pal.warning).MarginTop(2)
			}
			// Why the library failed to open is the filesystem's or the network
			// stack's wording, not the page's: it gets a line of its own, in the
			// failure colour and clipped to the search box's width. A raw path
			// left to grow would push the centred column out of shape, and a
			// grey sentence would say "minor" about a page that cannot work.
			// It never sits beside the broken-link line: an open that failed
			// leaves no stats to count links from.
			if err := view.loadErr; err != "" {
				ui.Text(c, err).FontSize(metrics.FontSizeS).Color(pal.danger).
					MaxWidth(wikiSearchWidth).Ellipsis().MarginTop(2)
			}
		})
		ui.Row(c).FillWidth().Height(48).MarginTop(22).Children(func() {
			state.declareWikiSearchBox(c)
		})
		if view.voice.active {
			ui.Row(c).FillWidth().MarginTop(12).Children(func() {
				ui.Spacer(c)
				state.declareWikiVoiceMeter(c)
				ui.Spacer(c)
			})
		}
		if message := state.wikiVoiceMessage(); message != "" {
			ui.Row(c).FillWidth().Height(28).MarginTop(4).Items(ui.Center).Children(func() {
				ui.Spacer(c)
				ui.Text(c, message).FontSize(metrics.FontSizeS).Color(state.wikiVoiceColor()).
					MaxWidth(wikiSearchWidth - 96).Ellipsis()
				// A missing recogniser is the one failure the reader can fix
				// without leaving the page, so it gets the button.
				if view.voice.needSetup {
					ui.Button(c, state.wikiText("Set up", "现在配置")).Small().Ghost().Shrink(0).
						Hit(hitWikiVoiceSetup, state.wikiText("Set up", "现在配置")).
						MarginSides(10, 0, 0, 0)
				}
				ui.Spacer(c)
			})
		}
		// Last in the group and in the quietest colour the palette has: the
		// keyboard works here, and a reader who has not guessed that should not
		// have to. It sits under the microphone's own line so the live parts of
		// the page stay next to the box they belong to.
		ui.Row(c).FillWidth().Height(20).MarginTop(6).Justify(ui.Center).Children(func() {
			ui.Text(c, state.wikiText(
				"Enter to search · ↑↓ to move · Esc to go back",
				"Enter 搜索 · ↑↓ 切换 · Esc 返回")).
				FontSize(metrics.FontSizeS).Color(pal.faint)
		})
		// The short list and the quiet actions share the search box's width and
		// its centre line: everything on this page answers one question, and a
		// block pinned to the left edge makes the page look like two pages.
		ui.Column(c).FillWidth().Items(ui.Center).Children(func() {
			if len(view.recent) == 0 && view.stats.Sources == 0 {
				// An empty library must say how it fills, or the page reads as
				// broken. The way back to the hosts page is named too, because
				// the menu ships with 服务器管理 switched off.
				ui.Column(c).Width(wikiSearchWidth).MarginTop(20).Children(func() {
					ui.Wrap(c, state.wikiText(
						"Nothing here yet. Drop a Markdown file into the inbox folder, or pull material from WeChat. "+
							"The hosts page is in the command palette.",
						"还没有内容。往 inbox 目录放一篇 Markdown 就行，或从微信取素材。"+
							"要回主机页，用命令面板。")).
						FontSize(metrics.FontSizeS).Color(pal.muted).LineHeight(20).TextCenter()
				})
			}
			if recent := view.recent; len(recent) > 0 {
				ui.Column(c).Width(wikiSearchWidth).MarginTop(18).Gap(2).Children(func() {
					// The label is indented by a row's padding plus its icon slot
					// — the star and the gap after it — so the heading and the
					// titles under it start on the same line, whichever rows
					// happen to carry a star.
					ui.Text(c, state.wikiText("Recently updated", "最近更新")).FontSize(metrics.FontSizeS).
						Color(pal.muted).MarginSides(10, 0, 0, 29).MarginBottom(4)
					for index, page := range recent {
						state.declareWikiRecentRow(c, index, page)
					}
				})
			}
			// The row takes the box's width and centres inside it, so the quiet
			// actions sit on the same centre line as the field they act on.
			ui.Row(c).Width(wikiSearchWidth).Justify(ui.Center).Gap(10).MarginTop(22).Children(func() {
				// An empty inbox is a normal state, not a reason to disable the
				// button. Pressing it is how a reader learns it is empty: the
				// ingest pass already says so in the status line.
				state.wikiActionButton(c, hitWikiIngest, state.wikiText("Take in", "收进来"), view.bundle != nil, wikiButtonAction)
				if state.wikiCanPull() {
					state.wikiActionButton(c, hitWikiPull, state.wikiText("Pull material", "从微信取素材"), true, wikiButtonAction)
				}
				state.wikiActionButton(c, hitWikiReindex, state.wikiText("Rebuild index", "重建索引"), view.bundle != nil, wikiButtonAction)
				// The landing page needs the same reread the results page has:
				// a file edited elsewhere must not require a search to refresh.
				state.wikiActionButton(c, hitWikiRefresh, state.wikiText("Refresh", "刷新"), view.bundle != nil, wikiButtonAction)
				state.wikiActionButton(c, hitWikiCheck, state.wikiText("Check links", "检查断链"), view.bundle != nil, wikiButtonAction)
				// A round writes pages, so it stays available whenever the
				// library is open. While one runs the same control stops it, and
				// that press is dressed in the danger colour: it is the one
				// button on the page whose press ends something rather than
				// starting it.
				variant := wikiButtonAction
				if view.round.running {
					variant = wikiButtonStop
				}
				state.wikiActionButton(c, hitWikiRound, state.wikiRoundLabel(), view.bundle != nil, variant)
			})
			if line := state.wikiRoundLine(); line != "" {
				ui.Row(c).Width(wikiSearchWidth).Justify(ui.Center).MarginTop(6).Children(func() {
					ui.Text(c, line).FontSize(metrics.FontSizeS).Color(state.wikiRoundColor()).
						MaxWidth(wikiSearchWidth).Ellipsis()
				})
			}
			// The candidates get a line of their own rather than a seventh
			// button: the action row is already as wide as the search box, and
			// what the page needs here is not another verb but a number that
			// says a round left something for a person to look at.
			if len(view.drafts) > 0 {
				ui.Row(c).Width(wikiSearchWidth).Justify(ui.Center).MarginTop(12).Gap(8).
					Items(ui.Center).Children(func() {
					ui.Text(c, state.wikiDraftLine()).FontSize(metrics.FontSizeS).
						Color(pal.info).Ellipsis()
					ui.Button(c, state.wikiText("Open", "查看")).Small().Outline().Shrink(0).
						Hit(hitWikiDrafts, state.wikiText("Open drafts", "查看草稿"))
				})
			}
		})
		ui.Spacer(c).Grow(3).Basis(0)
	})
}

// wikiHomeSubtitle is the line under the title: what the library holds, in the
// few numbers that say whether it is worth searching.
func (state *State) wikiHomeSubtitle() string {
	view := &state.wiki
	if view.loadErr != "" {
		// The failure is stated once, in words a reader can act on. The error
		// string itself is drawn on its own line below, where it can be
		// clipped and coloured as the failure it is.
		return state.wikiText("The library could not be opened.", "知识库打不开")
	}
	if view.bundle == nil {
		return state.wikiText("Nothing yet", "还没有内容")
	}
	stats := view.stats
	organized := stats.Concepts + stats.Projects + stats.Claims + stats.People
	if stats.Sources == 0 && organized == 0 {
		// "0 pieces of material · 0 pages" is a row of zeroes where a sentence
		// belongs: an empty library is a state, not a measurement.
		return state.wikiText("Nothing yet", "还没有内容")
	}
	parts := []string{
		state.wikiText(countWords(stats.Sources, "piece of material", "pieces of material"),
			strconv.Itoa(stats.Sources)+" 篇素材"),
		state.wikiText(countWords(organized, "organized page", "organized pages"),
			strconv.Itoa(organized)+" 条整理"),
	}
	if stats.Inbox > 0 {
		parts = append(parts, state.wikiText(
			strconv.Itoa(stats.Inbox)+" waiting in the inbox",
			strconv.Itoa(stats.Inbox)+" 篇待处理"))
	}
	return strings.Join(parts, " · ")
}

// declareWikiSearchBox declares the field the query is typed into, with the
// microphone inside it: speaking and typing are two ways to ask the same
// question and belong in the same control.
func (state *State) declareWikiSearchBox(c ui.C) {
	view := &state.wiki
	label := state.wikiText("Search", "搜索")
	placeholder := state.wikiText("Search titles, text and tags", "搜索标题、正文、标签")
	ui.Row(c).FillWidth().Grow(1).Basis(0).Items(ui.Center).Children(func() {
		ui.Spacer(c)
		field := ui.TextField(c, state.wikiQueryField(), label, placeholder, ui.WithID(hitWikiQuery)).
			Icon(lucideIcons[iconSearch]).Height(wikiFieldHeight).Width(wikiSearchWidth).Shrink(1)
		if view.voice.active {
			field.Action(lucideIcons[iconPause], state.wikiText("Stop recording", "停止录音"))
		} else if view.voice.busy {
			field.Action(lucideIcons[iconPause], state.wikiText("Cancel transcription", "取消识别"))
		} else {
			field.Action(wikiVoiceIcon, state.wikiText("Search by voice", "语音搜索"))
		}
		if field.ActionClicked() {
			switch {
			case view.voice.active:
				state.stopWikiVoice()
			case view.voice.busy:
				state.cancelWikiVoice()
			default:
				state.startWikiVoice()
			}
		}
		ui.Spacer(c)
	})
}

// declareWikiVoiceMeter draws the loudness under the box while recording, so a
// muted microphone is visible before the recording is transcribed to nothing.
// It sits under the box rather than inside it: a field's addons cannot hold a
// live bar without squeezing the text being typed. The bar is the info blue and
// its track is a control's pressed fill, so the level reads as a level rather
// than as a hairline that grew.
func (state *State) declareWikiVoiceMeter(c ui.C) {
	pal := state.pal
	const width, height = float32(200), float32(5)
	level := state.wiki.voice.meter
	ui.Row(c).Width(width).Height(height).Radius(3).Background(pal.surfaceHot).Children(func() {
		filled := width * float32(level)
		if filled < 3 {
			filled = 3
		}
		ui.Slot(c).Width(filled).Height(height).Radius(3).Background(pal.info)
	})
}

// wikiVoiceMessage is what the search box says about the microphone, if
// anything. It is empty when nothing needs saying.
func (state *State) wikiVoiceMessage() string {
	voice := &state.wiki.voice
	switch {
	case voice.err != "":
		return voice.err
	case voice.busy:
		return state.wikiText("Listening back…", "正在识别…")
	case voice.active:
		// The mark in the box turned into a stop mark, so the sentence names
		// the stop mark rather than a microphone that is no longer there.
		return state.wikiText("Speak now, then press stop.",
			"请说话，说完点一下右边的停止。")
	case voice.heard != "":
		return state.wikiText("Recognised: "+voice.heard, "识别到："+voice.heard)
	}
	return ""
}

// wikiVoiceColor gives the message the colour its meaning carries: a microphone
// that failed is a failure, one that is listening or being transcribed is
// information, and words that came back are a result. The accent is left out of
// it — it is the colour of the button that starts the recording, and a status
// line in it reads as another thing to press.
func (state *State) wikiVoiceColor() gfx.Color {
	voice := &state.wiki.voice
	switch {
	case voice.err != "":
		// The tone was decided where the sentence was written: a machine with
		// no recogniser yet is a thing to do, one that failed is a failure.
		return state.toneColor(voice.errTone)
	case voice.active || voice.busy:
		return state.pal.info
	case voice.heard != "":
		return state.pal.success
	}
	return state.pal.muted
}

// declareWikiRecentRow declares one line of the landing page's recent list. It
// opens the page it names, so the landing page is not a dead end.
func (state *State) declareWikiRecentRow(c ui.C, index int, page wiki.Page) {
	title := page.Title
	if title == "" {
		title = page.Slug()
	}
	ui.Row(c).Height(32).FillWidth().PadSides(10, 10, 0, 10).Gap(8).Items(ui.Center).
		Radius(radius.control).Hit(hitWikiRecent.At(index), title).Children(func() {
		if page.Starred {
			// A star is a mark the reader made, not a primary action: the info
			// blue says "you flagged this" without competing with the button
			// that starts the work.
			ui.Icon(c, lucideIcons[iconStarSolid]).Size(wikiStarSlot, 11).Color(state.pal.info).Shrink(0)
		} else {
			state.declareWikiStarSlot(c)
		}
		ui.Text(c, title).FontSize(state.theme.Metrics.FontSizeS).Color(state.pal.text).
			Grow(1).Ellipsis()
		if !page.Updated.IsZero() {
			ui.Text(c, page.Updated.Format("01-02")).FontSize(state.theme.Metrics.FontSizeS).
				LineHeight(16).Color(state.pal.muted).Shrink(0)
		}
	})
}

// declareWikiStarSlot keeps the place a star would take. Without it a starred row
// starts 19px further right than the row under it, and a list of titles that
// each start somewhere else is a list nobody can skim.
func (state *State) declareWikiStarSlot(c ui.C) {
	ui.Slot(c).Width(wikiStarSlot).Height(1).Shrink(0)
}

// declareWikiResults is the searched shape: the box that asked, the results, and
// the open page.
func (state *State) declareWikiResults(c ui.C) {
	view := &state.wiki
	pal := state.pal
	metrics := state.theme.Metrics

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(56).FillWidth().PadSides(16, 16, 0, 16).Gap(8).Items(ui.Center).Children(func() {
			ui.Button(c, state.wikiText("Back", "返回")).Small().Outline().Shrink(0).
				Hit(hitWikiHome, state.wikiText("Back", "返回"))
			field := ui.TextField(c, state.wikiQueryField(), state.wikiText("Search", "搜索"),
				state.wikiText("Search titles, text and tags", "搜索标题、正文、标签"),
				ui.WithID(hitWikiQuery)).Icon(lucideIcons[iconSearch]).Height(wikiFieldHeight).
				Width(320).Shrink(1)
			if view.voice.active {
				field.Action(lucideIcons[iconPause], state.wikiText("Stop recording", "停止录音"))
			} else {
				field.Action(wikiVoiceIcon, state.wikiText("Search by voice", "语音搜索"))
			}
			if field.ActionClicked() {
				if view.voice.active {
					state.stopWikiVoice()
				} else {
					state.startWikiVoice()
				}
			}
			ui.Text(c, state.wikiResultLine()).FontSize(metrics.FontSizeS).Color(pal.muted).
				MarginSides(6, 0, 0, 0).Grow(1).Ellipsis()
			state.wikiActionButton(c, hitWikiIngest, state.wikiText("Take in", "收进来"), view.stats.Inbox > 0, wikiButtonAction)
			state.wikiActionButton(c, hitWikiCheck, state.wikiText("Check links", "检查断链"), view.bundle != nil, wikiButtonAction)
			state.wikiActionButton(c, hitWikiRefresh, state.wikiText("Refresh", "刷新"), true, wikiButtonAction)
		})

		// The microphone reports here too. On this shape the search box is one
		// control among several in a toolbar, so a failed recording has nowhere
		// of its own to speak up: without this line the icon would simply do
		// nothing.
		if message := state.wikiVoiceMessage(); message != "" {
			ui.Row(c).Height(28).FillWidth().PadSides(16, 16, 0, 16).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, message).FontSize(metrics.FontSizeS).Color(state.wikiVoiceColor()).
					Grow(1).Ellipsis()
				if view.voice.needSetup {
					ui.Button(c, state.wikiText("Set up", "现在配置")).Small().Ghost().Shrink(0).
						Hit(hitWikiVoiceSetup, state.wikiText("Set up", "现在配置"))
				}
			})
		}

		ui.Row(c).Grow(1).FillWidth().Children(func() {
			switch {
			case view.searched && len(view.hits) == 0:
				// No hit means no split: an empty list beside a message says
				// the same thing twice, and the divider makes the blank half
				// look like a panel that failed to load.
				state.declareWikiNoMatches(c)
				return
			case len(view.hits) == 0 && len(view.rows) == 1:
				// A page opened from "Recently updated" arrives here as a list
				// of one with no query behind it. A 300px column holding that
				// single row, beside the page it names, reads as a panel that
				// failed to load: the text takes the whole width instead.
				ui.Column(c).Grow(1).FillHeight().Children(func() {
					state.declareWikiDetail(c)
				})
				return
			}
			ui.Column(c).Width(300).FillHeight().Children(func() {
				state.declareWikiResultList(c)
			})
			ui.Slot(c).Width(1).FillHeight().Background(pal.line)
			ui.Column(c).Grow(1).FillHeight().Children(func() {
				state.declareWikiDetail(c)
			})
		})
	})
}

// declareWikiNoMatches is the whole page after a search that found nothing: one
// sentence, in the middle, saying what to try next. The query stays in the box
// so it can be corrected rather than retyped.
func (state *State) declareWikiNoMatches(c ui.C) {
	metrics := state.theme.Metrics
	query := strings.TrimSpace(state.wiki.query.String())
	message := state.wikiText(
		"No page matches “"+query+"”. Try fewer words, or part of a title.",
		"没有匹配「"+query+"」的页面。少说几个词，或者只留标题里的两三个字。")
	ui.Column(c).Fill().Children(func() {
		ui.Spacer(c).Grow(2).Basis(0)
		ui.Column(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Wrap(c, message).MaxWidth(460).FontSize(metrics.FontSizeS).
				Color(state.pal.muted).LineHeight(22).TextCenter()
		})
		ui.Spacer(c).Grow(3).Basis(0)
	})
}

// wikiResultLine is what the toolbar says after a search.
func (state *State) wikiResultLine() string {
	view := &state.wiki
	if view.searched {
		result := state.wikiText(
			countWords(len(view.hits), "result", "results")+" for "+
				"“"+strings.TrimSpace(view.query.String())+"”",
			"“"+strings.TrimSpace(view.query.String())+"” 共 "+strconv.Itoa(len(view.hits))+" 条")
		// The count belongs first on a results page: a status left over from an
		// earlier action used to replace it, so a search of two hits could read
		// as "Index rebuilt." and never say how many were found.
		if view.status != "" {
			return result + " · " + view.status
		}
		return result
	}
	if view.status != "" {
		return view.status
	}
	return ""
}

// declareWikiResultList declares the results with the reason each one matched.
// A row without its snippet makes the reader open pages to find out whether the
// search understood them.
func (state *State) declareWikiResultList(c ui.C) {
	view := &state.wiki
	list := ui.Scroll(c).FillHeight().FillWidth().Shrink(0).Gap(1)
	list.Children(func() {
		for index, hit := range view.hits {
			state.declareWikiResultRow(c, index, hit)
		}
	})
}

// declareWikiResultRow declares one result: the title, then the line that
// matched.
func (state *State) declareWikiResultRow(c ui.C, index int, hit wiki.Hit) {
	view := &state.wiki
	metrics := state.theme.Metrics
	selected := hit.Page.Path == view.open
	background := gfx.Color{}
	if selected {
		background = state.pal.surfaceSoft
	}
	title := hit.Page.Title
	if title == "" {
		title = hit.Page.Slug()
	}
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).Height(wikiResultRowHeight).FillWidth().PadSides(16, 14, 0, 12).Gap(6).
			Background(background).Items(ui.Center).Hit(hitWikiPage.At(index), title).
			Children(func() {
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
						if hit.Page.Starred {
							ui.Icon(c, lucideIcons[iconStarSolid]).Size(wikiStarSlot, 11).
								Color(state.pal.info).Shrink(0)
						} else {
							state.declareWikiStarSlot(c)
						}
						ui.Text(c, title).FontSize(metrics.FontSizeS).Color(state.pal.text).
							Grow(1).Ellipsis()
					})
					snippet := clipSnippet(hit.Snippet, 64)
					if snippet == "" {
						snippet = wikiKindLabel(hit.Page.Kind)
					}
					// The same size as the title above it: 11px under 12px is
					// the size a caption is set at, and this line is the reason
					// the row matched, not a caption to the title.
					ui.Text(c, snippet).FontSize(metrics.FontSizeS).
						LineHeight(16).Color(state.pal.muted).Ellipsis()
				})
			})
		state.declareWikiRowDivider(c, selected, 16, 14)
	})
}

// clipSnippet shortens a snippet to what two lines of a narrow column hold. It
// cuts on a rune boundary so a Chinese character is never split in half.
func clipSnippet(text string, limit int) string {
	text = strings.TrimSpace(text)
	if limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}

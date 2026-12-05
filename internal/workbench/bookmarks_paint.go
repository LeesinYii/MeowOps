package workbench

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/bookmarks"
)

const (
	bookmarkRailWidth   = float32(224)
	bookmarkDetailWidth = float32(316)
	bookmarkToolbarH    = float32(58)
	bookmarkFieldH      = float32(36)
	bookmarkCardMin     = float32(228)
	bookmarkCardH       = float32(150)
	bookmarkRowH        = float32(56)
)

// bookmarkLook is one bookmark's colour. The accent is the solid mark, the
// wash is its tinted surface, and the edge is the card outline. The colour is
// derived from the URL, so a link keeps the same colour across restarts and
// reimports without storing a preference for it.
type bookmarkLook struct {
	accent  gfx.Color
	wash    gfx.Color
	edge    gfx.Color
	surface gfx.Color
}

var bookmarkDarkAccents = [...]gfx.Color{
	{Red: 0.478, Green: 0.635, Blue: 1.000, Alpha: 1}, // blue
	{Red: 0.655, Green: 0.545, Blue: 0.980, Alpha: 1}, // violet
	{Red: 0.204, Green: 0.827, Blue: 0.600, Alpha: 1}, // green
	{Red: 0.984, Green: 0.749, Blue: 0.141, Alpha: 1}, // amber
	{Red: 0.957, Green: 0.447, Blue: 0.714, Alpha: 1}, // pink
	{Red: 0.133, Green: 0.827, Blue: 0.933, Alpha: 1}, // cyan
	{Red: 0.984, Green: 0.573, Blue: 0.235, Alpha: 1}, // orange
	{Red: 0.639, Green: 0.902, Blue: 0.208, Alpha: 1}, // lime
}

var bookmarkLightAccents = [...]gfx.Color{
	{Red: 0.184, Green: 0.373, Blue: 0.816, Alpha: 1}, // blue
	{Red: 0.427, Green: 0.290, Blue: 0.847, Alpha: 1}, // violet
	{Red: 0.043, Green: 0.478, Blue: 0.459, Alpha: 1}, // green
	{Red: 0.706, Green: 0.325, Blue: 0.035, Alpha: 1}, // amber
	{Red: 0.706, Green: 0.141, Blue: 0.365, Alpha: 1}, // pink
	{Red: 0.055, Green: 0.455, Blue: 0.565, Alpha: 1}, // cyan
	{Red: 0.761, Green: 0.255, Blue: 0.047, Alpha: 1}, // orange
	{Red: 0.302, Green: 0.486, Blue: 0.059, Alpha: 1}, // lime
}

func (state *State) bookmarkLook(bookmark bookmarks.Bookmark) bookmarkLook {
	accents := state.bookmarkPalette()
	mix := float32(0.045)
	if bookmarkColorIsDark(state.pal.workspace) {
		mix = 0.065
	}
	accent := accents[bookmarkColorIndex(bookmark)]
	if bookmark.Color > 0 && bookmark.Color <= len(accents) {
		accent = accents[bookmark.Color-1]
	}
	return bookmarkLook{
		accent:  accent,
		wash:    withAlpha(accent, 0.16),
		edge:    withAlpha(accent, 0.42),
		surface: blendColor(state.pal.surface, accent, mix),
	}
}

func (state *State) bookmarkPalette() []gfx.Color {
	if bookmarkColorIsDark(state.pal.workspace) {
		return bookmarkDarkAccents[:]
	}
	return bookmarkLightAccents[:]
}

// bookmarkColorIndex walks the palette by bookmark id. Sequential ids make a
// fresh library wear eight distinct colours instead of a few that a hash
// happens to collide on. Links without an id (a preview before saving) fall
// back to a hash of their URL.
func bookmarkColorIndex(bookmark bookmarks.Bookmark) int {
	count := int64(len(bookmarkDarkAccents))
	if bookmark.ID > 0 {
		return int((bookmark.ID - 1) % count)
	}
	hash := uint32(2166136261)
	for _, rune := range bookmark.URL {
		hash ^= uint32(rune)
		hash *= 16777619
	}
	return int(hash % uint32(count))
}

func bookmarkColorIsDark(color gfx.Color) bool {
	return 0.2126*color.Red+0.7152*color.Green+0.0722*color.Blue < 0.5
}

func blendColor(base, tint gfx.Color, amount float32) gfx.Color {
	return gfx.Color{
		Red:   base.Red*(1-amount) + tint.Red*amount,
		Green: base.Green*(1-amount) + tint.Green*amount,
		Blue:  base.Blue*(1-amount) + tint.Blue*amount,
		Alpha: base.Alpha,
	}
}

// declareBookmarksWorkspace declares the saved-link library. The three columns
// are the same page: a cut on the left, the list in the middle, and the open
// link's own record on the right.
func (state *State) declareBookmarksWorkspace(c ui.C) {
	state.ensureBookmarksLoaded()
	view := &state.bookmarks
	pal := state.pal
	metrics := state.theme.Metrics
	if view.focusURL {
		c.Canvas().RequestFocusOnce(hitBookmarkURL)
		view.focusURL = false
	}
	ui.Column(c).Fill().Background(pal.workspace).Children(func() {
		state.declareBookmarksToolbar(c)
		if view.capture {
			state.declareBookmarkCapture(c)
		}
		if view.loadErr != "" {
			state.declareBookmarksError(c)
			return
		}
		ui.Row(c).Grow(1).FillWidth().Children(func() {
			state.declareBookmarkRail(c)
			ui.Slot(c).Width(1).FillHeight().Background(pal.line)
			ui.Column(c).Grow(1).FillHeight().Children(func() {
				state.declareBookmarkResults(c)
			})
			if len(view.rows) > 0 || view.open != 0 {
				ui.Slot(c).Width(1).FillHeight().Background(pal.line)
				state.declareBookmarkDetail(c)
			}
		})
		if view.status != "" {
			ui.Row(c).Height(28).FillWidth().PadSides(16, 16, 0, 12).Items(ui.Center).Children(func() {
				ui.Text(c, view.status).FontSize(metrics.FontSizeS).Color(state.toneColor(view.tone)).Ellipsis()
			})
		}
	})
}

func (state *State) declareBookmarksToolbar(c ui.C) {
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Row(c).Height(bookmarkToolbarH).FillWidth().PadSides(16, 14, 0, 12).Gap(10).Items(ui.Center).Children(func() {
		ui.Column(c).Shrink(0).Children(func() {
			ui.Text(c, state.bookmarksText("Bookmarks", "收藏")).FontSize(metrics.FontSizeL).
				Weight(gfx.WeightSemibold).Color(pal.text)
			ui.Text(c, state.bookmarkSubtitle()).FontSize(metrics.FontSizeS).Color(pal.muted)
		})
		ui.Spacer(c).Grow(1).Basis(0)
		field := ui.TextField(c, state.bookmarkSearchField(), state.bookmarksText("Search", "搜索"),
			state.bookmarksText("Search titles, links and tags", "搜索标题、链接、标签"),
			ui.WithID(hitBookmarkSearch)).Icon(lucideIcons[iconSearch]).Height(bookmarkFieldH).
			Width(300).Shrink(1)
		if field.ActionClicked() {
			state.runBookmarkSearch()
		}
		state.bookmarkAction(c, hitBookmarkImport, state.bookmarksText("Import", "导入书签"), iconFolderOpen, false)
		state.bookmarkAction(c, hitBookmarkCapture, state.bookmarksText("New bookmark", "新建书签"), iconPlus, true)
		state.bookmarkIconAction(c, hitBookmarkRefresh, iconRefresh,
			state.bookmarksText("Refresh", "刷新"), false)
	})
}

func (state *State) bookmarkSubtitle() string {
	view := &state.bookmarks
	if view.loadErr != "" {
		return state.bookmarksText("The library is not open.", "收藏库没有打开。")
	}
	if view.store == nil || view.stats.Total == 0 {
		return state.bookmarksText("A local library of links worth coming back to.", "本地收藏库，存下值得再读的链接。")
	}
	return state.bookmarksText(
		countWords(view.stats.Total, "link", "links")+" · "+strconv.Itoa(view.stats.Unread)+" unread · "+
			strconv.Itoa(view.stats.Starred)+" important",
		strconv.Itoa(view.stats.Total)+" 条 · "+strconv.Itoa(view.stats.Unread)+" 条未读 · "+
			strconv.Itoa(view.stats.Starred)+" 条重点")
}

func (state *State) declareBookmarkCapture(c ui.C) {
	pal := state.pal
	ui.Row(c).Height(50).FillWidth().PadSides(16, 14, 0, 12).Gap(8).Items(ui.Center).
		Background(pal.surfaceSoft).Children(func() {
		ui.TextField(c, state.bookmarkURLField(), state.bookmarksText("Link", "链接"),
			"https://…", ui.WithID(hitBookmarkURL)).Icon(lucideIcons[iconLink]).
			Height(bookmarkFieldH).Grow(1).Shrink(1)
		ui.TextField(c, state.bookmarkTitleField(), state.bookmarksText("Title", "标题"),
			state.bookmarksText("Optional; the site is used if empty", "可留空，默认用站点名"),
			ui.WithID(hitBookmarkTitle)).Height(bookmarkFieldH).Width(240).Shrink(0)
		ui.Button(c, state.bookmarksText("Save", "收藏")).Small().Shrink(0).
			Hit(hitBookmarkSave, state.bookmarksText("Save this link", "保存这条链接"))
		ui.Button(c, state.bookmarksText("Cancel", "取消")).Small().Ghost().Shrink(0).
			Hit(hitBookmarkCapture, state.bookmarksText("Close", "关闭"))
	})
}

func (state *State) declareBookmarksError(c ui.C) {
	view := &state.bookmarks
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).Grow(1).FillWidth().Items(ui.Center).PadSides(80, 0, 0, 0).Gap(8).Children(func() {
		ui.Icon(c, lucideIcons[iconLink]).Size(28, 28).Color(pal.danger)
		ui.Text(c, state.bookmarksText("The bookmark library could not be opened.", "收藏库打不开")).
			FontSize(metrics.FontSizeM).Weight(gfx.WeightMedium).Color(pal.text)
		ui.Wrap(c, view.loadErr).MaxWidth(560).FontSize(metrics.FontSizeS).Color(pal.muted).
			LineHeight(20).TextCenter()
		ui.Button(c, state.bookmarksText("Try again", "重试")).Small().
			Hit(hitBookmarkRefresh, state.bookmarksText("Try again", "重试")).MarginTop(4)
	})
}

func (state *State) declareBookmarkRail(c ui.C) {
	view := &state.bookmarks
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).Width(bookmarkRailWidth).FillHeight().Children(func() {
		scroll := ui.Scroll(c).Grow(1).FillWidth().Shrink(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().PadSides(12, 8, 0, 10).Gap(2).Children(func() {
				state.bookmarkRailHeading(c, state.bookmarksText("Library", "资料库"))
				state.declareBookmarkFilterRow(c, hitBookmarkAll, state.bookmarksText("All bookmarks", "全部收藏"),
					iconLink, view.stats.Total, view.filter == bookmarksAll && view.category == 0 && view.tag == "")
				state.declareBookmarkFilterRow(c, hitBookmarkStarred, state.bookmarksText("Important", "重点"),
					iconStarSolid, view.stats.Starred, view.filter == bookmarksStarred)
				state.declareBookmarkFilterRow(c, hitBookmarkUnread, state.bookmarksText("Unread", "未读"),
					iconRecord, view.stats.Unread, view.filter == bookmarksUnread)
				ui.Text(c, strconv.Itoa(view.stats.Reading)+" "+state.bookmarksText("reading", "在读")).
					FontSize(metrics.FontSizeS).Color(pal.faint).MarginSides(8, 0, 0, 8)
				ui.Text(c, strconv.Itoa(view.stats.Tags)+" "+state.bookmarksText("tags", "个标签")).
					FontSize(metrics.FontSizeS).Color(pal.faint).MarginSides(8, 0, 0, 10)

				state.bookmarkRailHeading(c, state.bookmarksText("Categories", "分类"))
				if len(view.cats) == 0 {
					ui.Wrap(c, state.bookmarksText("Folders appear when a browser export is imported.",
						"导入浏览器书签后，会按文件夹生成分类。")).MaxWidth(bookmarkRailWidth-32).
						FontSize(metrics.FontSizeS).Color(pal.faint).LineHeight(17).MarginSides(8, 0, 0, 8)
				} else {
					for index, category := range view.cats {
						state.declareBookmarkCategoryRow(c, index, category)
					}
				}
				state.bookmarkRailHeading(c, state.bookmarksText("Tags", "标签"))
				if len(view.tags) == 0 {
					ui.Text(c, state.bookmarksText("No tags yet.", "还没有标签。")).FontSize(metrics.FontSizeS).
						Color(pal.faint).MarginSides(8, 0, 0, 8)
				} else {
					for index, tag := range view.tags {
						state.declareBookmarkTagRow(c, index, tag)
					}
				}
			})
		})
	})
}

func (state *State) bookmarkRailHeading(c ui.C, label string) {
	ui.Text(c, strings.ToUpper(label)).FontSize(10).Weight(gfx.WeightMedium).Color(state.pal.faint).
		MarginSides(14, 0, 0, 10).MarginTop(8)
}

func (state *State) declareBookmarkFilterRow(c ui.C, id gfx.ID, label string, icon uint8, count int, selected bool) {
	pal := state.pal
	metrics := state.theme.Metrics
	background := gfx.Color{}
	if selected {
		background = pal.surfaceSoft
	}
	ui.Row(c).Height(32).FillWidth().PadSides(8, 8, 0, 8).Gap(8).Items(ui.Center).
		Radius(radius.control).Background(background).Hit(id, label).Children(func() {
		ui.Icon(c, lucideIcons[icon]).Size(14, 14).Color(state.toneColor(bookmarkIconTone(icon))).Shrink(0)
		ui.Text(c, label).FontSize(metrics.FontSizeS).Color(ifColor(selected, pal.text, pal.muted)).
			Grow(1).Ellipsis()
		ui.Text(c, strconv.Itoa(count)).FontSize(metrics.FontSizeS).Color(pal.faint).Shrink(0)
	})
}

func bookmarkIconTone(icon uint8) wikiTone {
	if icon == iconStarSolid {
		return wikiToneWarning
	}
	return wikiToneQuiet
}

func (state *State) declareBookmarkCategoryRow(c ui.C, index int, category bookmarks.Category) {
	view := &state.bookmarks
	pal := state.pal
	metrics := state.theme.Metrics
	selected := view.category == category.ID
	background := gfx.Color{}
	if selected {
		background = pal.surfaceSoft
	}
	ui.Row(c).Height(30).FillWidth().PadSides(8, 8, 0, 8).Gap(8).Items(ui.Center).
		Radius(radius.control).Background(background).Hit(hitBookmarkCategory.At(index), category.Name).
		Children(func() {
			ui.Icon(c, lucideIcons[iconFolderOpen]).Size(13, 13).Color(pal.muted).Shrink(0)
			ui.Text(c, category.Name).FontSize(metrics.FontSizeS).Color(ifColor(selected, pal.text, pal.muted)).
				Grow(1).Ellipsis()
			ui.Text(c, strconv.Itoa(category.Count)).FontSize(metrics.FontSizeS).Color(pal.faint).Shrink(0)
		})
}

func (state *State) declareBookmarkTagRow(c ui.C, index int, tag string) {
	view := &state.bookmarks
	pal := state.pal
	metrics := state.theme.Metrics
	selected := view.tag == tag
	background := gfx.Color{}
	if selected {
		background = pal.surfaceSoft
	}
	ui.Row(c).Height(28).FillWidth().PadSides(8, 8, 0, 8).Gap(8).Items(ui.Center).
		Radius(radius.control).Background(background).Hit(hitBookmarkTag.At(index), tag).Children(func() {
		ui.Icon(c, lucideIcons[iconSnippets]).Size(12, 12).Color(pal.faint).Shrink(0)
		ui.Text(c, "# "+tag).FontSize(metrics.FontSizeS).Color(ifColor(selected, pal.text, pal.muted)).
			Grow(1).Ellipsis()
	})
}

func ifColor(condition bool, yes, no gfx.Color) gfx.Color {
	if condition {
		return yes
	}
	return no
}

func (state *State) declareBookmarkResults(c ui.C) {
	view := &state.bookmarks
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(44).FillWidth().PadSides(16, 14, 0, 10).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, state.bookmarkResultLine()).FontSize(metrics.FontSizeS).Color(pal.muted).
				Grow(1).Ellipsis()
			state.bookmarkIconAction(c, hitBookmarkViewCards, iconGrid2x2,
				state.bookmarksText("Cards", "卡片"), view.view == bookmarksCards)
			state.bookmarkIconAction(c, hitBookmarkViewList, iconListTree,
				state.bookmarksText("List", "列表"), view.view == bookmarksList)
		})
		if len(view.rows) == 0 {
			state.declareBookmarksEmpty(c)
			return
		}
		scroll := ui.Scroll(c).Grow(1).FillWidth().Shrink(0)
		scroll.Children(func() {
			if view.view == bookmarksList {
				ui.Column(c).FillWidth().Gap(1).Children(func() {
					for index := range view.rows {
						state.declareBookmarkListRow(c, index)
					}
				})
				return
			}
			ui.Column(c).FillWidth().PadSides(16, 14, 12, 14).Children(func() {
				ui.Grid(c, bookmarkCardMin).FillWidth().Gap(12).Children(func() {
					for index := range view.rows {
						state.declareBookmarkCard(c, index)
					}
				})
			})
			if len(view.rows) >= state.bookmarkListLimit() {
				ui.Row(c).Height(40).FillWidth().Items(ui.Center).Shrink(0).Children(func() {
					ui.Button(c, state.bookmarksText("Load more", "载入更多")).Small().Outline().
						Hit(hitBookmarkMore, state.bookmarksText("Read the next page", "读下一页"))
				})
			}
		})
	})
}

func (state *State) bookmarkListLimit() int {
	if state.bookmarks.limit > 0 {
		return state.bookmarks.limit
	}
	return bookmarkPageSize
}

func (state *State) bookmarkResultLine() string {
	view := &state.bookmarks
	parts := []string{state.bookmarksText(countWords(len(view.rows), "link", "links"),
		strconv.Itoa(len(view.rows))+" 条")}
	if view.query != "" {
		parts = append(parts, state.bookmarksText("for “"+view.query+"”", "匹配“"+view.query+"”"))
	}
	if view.category != 0 {
		for _, category := range view.cats {
			if category.ID == view.category {
				parts = append(parts, category.Name)
				break
			}
		}
	}
	if view.tag != "" {
		parts = append(parts, "#"+view.tag)
	}
	return strings.Join(parts, " · ")
}

func (state *State) declareBookmarksEmpty(c ui.C) {
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).Grow(1).FillWidth().Items(ui.Center).PadSides(40, 0, 0, 0).Gap(8).Children(func() {
		ui.Icon(c, lucideIcons[iconLink]).Size(26, 26).Color(pal.muted)
		ui.Text(c, state.bookmarksText("Nothing saved here yet.", "这里还没有收藏。")).
			FontSize(metrics.FontSizeM).Weight(gfx.WeightMedium).Color(pal.text)
		ui.Wrap(c, state.bookmarksText(
			"Import a browser bookmark file, or press Ctrl+K to save a link.",
			"导入浏览器书签，或按 Ctrl+K 收藏一条链接。")).
			MaxWidth(420).FontSize(metrics.FontSizeS).Color(pal.muted).LineHeight(20).TextCenter()
		ui.Row(c).Gap(8).MarginTop(4).Children(func() {
			state.bookmarkAction(c, hitBookmarkImport, state.bookmarksText("Import bookmarks", "导入书签"), iconFolderOpen, false)
			state.bookmarkAction(c, hitBookmarkCapture, state.bookmarksText("New bookmark", "新建书签"), iconPlus, true)
		})
	})
}

func (state *State) declareBookmarkCard(c ui.C, index int) {
	view := &state.bookmarks
	bookmark := view.rows[index]
	pal := state.pal
	metrics := state.theme.Metrics
	look := state.bookmarkLook(bookmark)
	selected := view.open == bookmark.ID
	stroke := look.edge
	width := float32(1)
	if selected {
		stroke = look.accent
		width = 2
	}
	ui.Column(c).Height(bookmarkCardH).FillWidth().Radius(radius.popup).Background(look.surface).
		Border(width, stroke).PadSides(12, 12, 0, 10).Gap(6).Hit(hitBookmarkCard.At(index), bookmark.Title).
		Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				state.declareBookmarkSiteTile(c, bookmark.Site, look)
				ui.Column(c).Grow(1).Children(func() {
					ui.Text(c, bookmark.Title).FontSize(metrics.FontSizeM).Weight(gfx.WeightMedium).
						Color(pal.text).Ellipsis()
					ui.Text(c, bookmark.Site).FontSize(metrics.FontSizeS).Color(pal.faint).Ellipsis()
				})
				if bookmark.Starred {
					ui.Icon(c, lucideIcons[iconStarSolid]).Size(14, 14).Color(pal.warning).Shrink(0)
				}
			})
			description := bookmark.Description
			if description == "" {
				description = state.bookmarksText("No description yet.", "还没有描述。")
			}
			ui.Paragraph(c, description, 3).FontSize(metrics.FontSizeS).Color(pal.muted).LineHeight(17).
				Grow(1)
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				for _, tag := range bookmark.Tags {
					if len([]rune(tag)) > 10 {
						tag = string([]rune(tag)[:10]) + "…"
					}
					ui.Text(c, "#"+tag).FontSize(10).Color(pal.faint).Shrink(0)
				}
				ui.Spacer(c).Grow(1)
				ui.Text(c, bookmark.CreatedAt.Format("01-02")).FontSize(10).Color(pal.faint).Shrink(0)
			})
		})
}

func (state *State) declareBookmarkListRow(c ui.C, index int) {
	view := &state.bookmarks
	bookmark := view.rows[index]
	pal := state.pal
	metrics := state.theme.Metrics
	look := state.bookmarkLook(bookmark)
	selected := view.open == bookmark.ID
	background := gfx.Color{}
	if selected {
		background = pal.surfaceSoft
	}
	ui.Row(c).Height(bookmarkRowH).FillWidth().PadSides(16, 14, 0, 10).Gap(10).Items(ui.Center).
		Background(background).Hit(hitBookmarkListRow.At(index), bookmark.Title).Children(func() {
		ui.Slot(c).Width(3).FillHeight().Radius(2).Background(look.accent).Shrink(0)
		state.declareBookmarkSiteTile(c, bookmark.Site, look)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(c, bookmark.Title).FontSize(metrics.FontSizeS).Color(pal.text).Grow(1).Ellipsis()
				if bookmark.Starred {
					ui.Icon(c, lucideIcons[iconStarSolid]).Size(12, 12).Color(pal.warning).Shrink(0)
				}
			})
			ui.Text(c, bookmark.URL).FontSize(10).Color(pal.faint).Ellipsis()
		})
		ui.Text(c, bookmarkReadLabel(bookmark, state)).FontSize(10).
			Color(ifColor(bookmark.ReadState == bookmarks.Unread, pal.warning, pal.faint)).Shrink(0)
		ui.Text(c, bookmark.CreatedAt.Format("01-02")).FontSize(10).Color(pal.faint).Shrink(0)
	})
}

// bookmarkReadLabel is the list row's word for the reading state.
func bookmarkReadLabel(bookmark bookmarks.Bookmark, state *State) string {
	switch bookmark.ReadState {
	case bookmarks.Read:
		return state.bookmarksText("Read", "已读")
	case bookmarks.Reading:
		return state.bookmarksText("Reading", "在读")
	default:
		return state.bookmarksText("Unread", "未读")
	}
}

// declareBookmarkColorPicker is the detail rail's row of paint pots. It shows
// the colour the card is already wearing (automatic or chosen) with one ring,
// so the reader can see the current pick before changing it.
func (state *State) declareBookmarkColorPicker(c ui.C, bookmark bookmarks.Bookmark) {
	pal := state.pal
	metrics := state.theme.Metrics
	accents := state.bookmarkPalette()
	active := bookmark.Color
	if active <= 0 || active > len(accents) {
		active = bookmarkColorIndex(bookmark) + 1
	}
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, state.bookmarksText("Color", "颜色")).FontSize(metrics.FontSizeS).
			Color(pal.faint).Width(36)
		for index, accent := range accents {
			selected := index+1 == active
			ring, background := gfx.Color{}, gfx.Color{}
			if selected {
				ring, background = accent, withAlpha(accent, 0.14)
			}
			ui.Row(c).Size(24, 24).Radius(12).Background(background).Border(1, ring).
				Items(ui.Center).Hit(hitBookmarkColor.At(index),
				state.bookmarksText("Use this color", "用这个颜色")).Children(func() {
				ui.Slot(c).Size(16, 16).Radius(8).Background(accent)
			})
		}
	})
}

func (state *State) declareBookmarkSiteTile(c ui.C, site string, look bookmarkLook) {
	initial := "?"
	if runes := []rune(strings.TrimSpace(site)); len(runes) > 0 {
		initial = strings.ToUpper(string(runes[0]))
	}
	ui.Row(c).Size(28, 28).Radius(6).Background(look.wash).Items(ui.Center).Shrink(0).
		Children(func() {
			ui.Text(c, initial).FontSize(12).Weight(gfx.WeightSemibold).Color(look.accent)
		})
}

func (state *State) declareBookmarkDetail(c ui.C) {
	view := &state.bookmarks
	bookmark := view.detail
	pal := state.pal
	metrics := state.theme.Metrics
	if bookmark.ID == 0 {
		return
	}
	look := state.bookmarkLook(bookmark)
	ui.Column(c).Width(bookmarkDetailWidth).FillHeight().PadSides(16, 14, 0, 14).Children(func() {
		scroll := ui.Scroll(c).Grow(1).FillWidth().Shrink(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Gap(10).Children(func() {
				ui.Slot(c).Height(3).FillWidth().Radius(2).Background(look.accent)
				ui.Row(c).FillWidth().Gap(10).Items(ui.Center).Children(func() {
					state.declareBookmarkSiteTile(c, bookmark.Site, look)
					ui.Column(c).Grow(1).Children(func() {
						ui.Text(c, bookmark.Title).FontSize(metrics.FontSizeM).Weight(gfx.WeightSemibold).
							Color(pal.text).MaxLines(2)
						ui.Text(c, bookmark.Site).FontSize(metrics.FontSizeS).Color(pal.faint).Ellipsis()
					})
				})
				ui.Text(c, bookmark.URL).FontSize(metrics.FontSizeS).Color(pal.info).Ellipsis().
					Hit(hitBookmarkOpen, state.bookmarksText("Open in the browser", "在浏览器中打开"))

				ui.Row(c).FillWidth().Gap(6).Children(func() {
					state.bookmarkAction(c, hitBookmarkOpen, state.bookmarksText("Open", "打开原文"), iconLink, true)
					state.bookmarkIconAction(c, hitBookmarkStar,
						ifIcon(bookmark.Starred, iconStarSolid, iconStar),
						ifString(bookmark.Starred, state.bookmarksText("Remove important", "取消重点"),
							state.bookmarksText("Mark important", "标为重点")),
						bookmark.Starred)
					state.bookmarkIconAction(c, hitBookmarkDelete, iconTrash,
						ifString(view.deleteArm, state.bookmarksText("Press again", "再次确认"),
							state.bookmarksText("Remove", "删除")), false)
				})
				state.declareBookmarkColorPicker(c, bookmark)
				state.declareBookmarkReadState(c)

				ui.Slot(c).Height(1).FillWidth().Background(pal.line).MarginTop(2)
				state.bookmarkDetailHeading(c, state.bookmarksText("Description", "描述"))
				description := bookmark.Description
				if description == "" {
					description = state.bookmarksText("No description saved with this link.", "这条收藏没有描述。")
				}
				ui.Paragraph(c, description, 8).FontSize(metrics.FontSizeS).Color(pal.muted).LineHeight(19)
				if bookmark.Note != "" {
					state.bookmarkDetailHeading(c, state.bookmarksText("Note", "备注"))
					ui.Paragraph(c, bookmark.Note, 8).FontSize(metrics.FontSizeS).Color(pal.text).LineHeight(19)
				}

				ui.Slot(c).Height(1).FillWidth().Background(pal.line)
				state.bookmarkDetailHeading(c, state.bookmarksText("Details", "信息"))
				state.bookmarkMetaRow(c, state.bookmarksText("Saved", "收藏于"), bookmark.CreatedAt.Format("2006-01-02"))
				if !bookmark.VisitedAt.IsZero() {
					state.bookmarkMetaRow(c, state.bookmarksText("Last opened", "最近打开"),
						bookmark.VisitedAt.Format("2006-01-02"))
				}
				state.bookmarkMetaRow(c, state.bookmarksText("Opens", "打开次数"), strconv.Itoa(bookmark.VisitCount))
				state.bookmarkMetaRow(c, state.bookmarksText("Health", "状态"), bookmarkHealthLabel(bookmark, state))

				if len(bookmark.Tags) > 0 {
					state.bookmarkDetailHeading(c, state.bookmarksText("Tags", "标签"))
					ui.Flow(c).FillWidth().Gap(6).LineGap(6).Children(func() {
						for _, tag := range bookmark.Tags {
							ui.Text(c, "#"+tag).FontSize(metrics.FontSizeS).Color(pal.info)
						}
					})
				}
			})
		})
	})
}

func (state *State) declareBookmarkReadState(c ui.C) {
	view := &state.bookmarks
	pal := state.pal
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		state.bookmarkReadChip(c, hitBookmarkReadUnread, state.bookmarksText("Unread", "未读"),
			view.detail.ReadState == bookmarks.Unread)
		state.bookmarkReadChip(c, hitBookmarkReadDoing, state.bookmarksText("Reading", "在读"),
			view.detail.ReadState == bookmarks.Reading)
		state.bookmarkReadChip(c, hitBookmarkReadDone, state.bookmarksText("Read", "已读"),
			view.detail.ReadState == bookmarks.Read)
	})
	ui.Text(c, state.bookmarksText("Reading state is yours; it does not score or change the link.",
		"阅读状态只是自己的标记，不影响链接本身。")).FontSize(10).Color(pal.faint)
}

func (state *State) bookmarkReadChip(c ui.C, id gfx.ID, label string, selected bool) {
	pal := state.pal
	background := gfx.Color{}
	if selected {
		background = pal.surfaceHot
	}
	ui.Row(c).Height(28).PadSides(12, 12, 0, 12).Radius(radius.control).Background(background).
		Items(ui.Center).Hit(id, label).Children(func() {
		ui.Text(c, label).FontSize(state.theme.Metrics.FontSizeS).
			Color(ifColor(selected, pal.text, pal.muted))
	})
}

func (state *State) bookmarkDetailHeading(c ui.C, label string) {
	ui.Text(c, strings.ToUpper(label)).FontSize(10).Weight(gfx.WeightMedium).Color(state.pal.faint)
}

func (state *State) bookmarkMetaRow(c ui.C, label, value string) {
	pal := state.pal
	ui.Row(c).FillWidth().Height(22).Items(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(state.theme.Metrics.FontSizeS).Color(pal.muted).Grow(1).Ellipsis()
		ui.Text(c, value).FontSize(state.theme.Metrics.FontSizeS).Color(pal.text).Shrink(0)
	})
}

func bookmarkHealthLabel(bookmark bookmarks.Bookmark, state *State) string {
	if bookmark.CheckedAt.IsZero() {
		return state.bookmarksText("Not checked", "未检查")
	}
	if bookmark.HTTPStatus == 0 {
		return state.bookmarksText("Did not answer", "没有响应")
	}
	return strconv.Itoa(bookmark.HTTPStatus)
}

// bookmarkAction is the page's ordinary button. A primary action wears the
// accent; a secondary one is an outline, so the eye lands on one press per
// group rather than on four equal pills.
func (state *State) bookmarkAction(c ui.C, id gfx.ID, label string, icon uint8, primary bool) {
	button := ui.Button(c, label).Small().Icon(lucideIcons[icon]).Gap(6).Shrink(0)
	if !primary {
		button = button.Outline()
	}
	button.Hit(id, label)
}

func (state *State) bookmarkIconAction(c ui.C, id gfx.ID, icon uint8, tooltip string, active bool) {
	background := gfx.Color{}
	if active {
		background = state.pal.surfaceHot
	}
	ui.Row(c).Size(30, 30).Radius(radius.control).Background(background).Items(ui.Center).
		Hit(id, tooltip).Children(func() {
		ui.Icon(c, lucideIcons[icon]).Size(14, 14).Color(ifColor(active, state.pal.text, state.pal.muted))
	})
}

func ifIcon(condition bool, yes, no uint8) uint8 {
	if condition {
		return yes
	}
	return no
}

func ifString(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}

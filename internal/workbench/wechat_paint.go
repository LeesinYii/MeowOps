package workbench

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/wechat"
)

type wechatArticleSource struct {
	label string
	value string
}

var weChatArticleSources = [...]wechatArticleSource{
	{label: "全部", value: "all"},
	{label: "推送", value: "推送"},
	{label: "收藏", value: "收藏"},
	{label: "聊天", value: "聊天"},
	{label: "朋友圈", value: "朋友圈"},
	{label: "浏览", value: "浏览"},
}

const (
	wechatTabsHeight   = float32(34)
	wechatSessionWidth = float32(278)
	wechatPreviewWidth = float32(342)
)

func (state *State) declareWeChatWorkspace(c ui.C) {
	state.pumpWeChat()
	state.ensureWeChatArchiveLoaded()
	wechatState := &state.wechat
	pal := state.pal

	body := ui.Column(c).Fill().PadSides(12, 18, 0, 18)
	body.Children(func() {
		ui.Row(c).Height(40).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
			ui.Text(c, state.wechatText("WeChat Assistant", "微信助手", "微信助手")).
				FontSize(18).Weight(gfx.WeightSemibold).Color(pal.text).Shrink(0)
			ui.Text(c, state.wechatText2("Local archives and search", "本地档案与检索")).
				FontSize(12).Color(pal.muted).Shrink(0).MarginSides(0, 0, 0, 6)
			ui.Slot(c).Grow(1).MinWidth(4)
			importLabel := state.wechatText2("Import export", "导入导出")
			if wechatState.importing {
				importLabel = state.wechatText2("Importing…", "导入中…")
			}
			importWidth := toolbarButtonWidth(c.Canvas(), importLabel, true)
			state.declareButtonSized(c, hitWeChatImport, importLabel, iconFolderOpen, false, false, !wechatState.importing, toolbarFont, false).
				Size(importWidth, 28)
			refreshLabel := state.wechatText2("Refresh", "刷新")
			refreshWidth := toolbarButtonWidth(c.Canvas(), refreshLabel, true)
			state.declareButtonSized(c, hitWeChatRefresh, refreshLabel, iconRefresh, false, false, !wechatState.importing, toolbarFont, false).
				Size(refreshWidth, 28)
		})

		state.declareWeChatTabs(c)
		ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(pal.line)

		if wechatState.status != "" {
			statusColor := pal.muted
			if strings.Contains(strings.ToLower(wechatState.status), "error") || strings.Contains(wechatState.status, "失败") {
				statusColor = pal.danger
			}
			ui.Text(c, wechatState.status).FontSize(11).Color(statusColor).Height(22).Shrink(0).Ellipsis()
		}
		if wechatState.importing {
			state.declareWeChatImportProgress(c)
		}

		if wechatState.loadErr != "" {
			state.wechatEmpty(c, iconInfo, wechatState.loadErr)
			return
		}
		switch wechatState.tab {
		case wechatTabChat:
			state.declareWeChatChat(c)
		case wechatTabArticles:
			state.declareWeChatArticles(c)
		case wechatTabVoice:
			state.declareWeChatVoice(c)
		case wechatTabSearch:
			state.declareWeChatSearch(c)
		default:
			state.declareWeChatOverview(c)
		}
	})
}

func (state *State) declareWeChatTabs(c ui.C) {
	ui.Row(c).Height(wechatTabsHeight).Shrink(0).Gap(14).MarginSides(0, 0, 10, 0).Items(ui.Center).Children(func() {
		state.declareWeChatTab(c, hitWeChatTabOverview, state.wechatText2("Overview", "概览"), wechatTabOverview)
		state.declareWeChatTab(c, hitWeChatTabChat, state.wechatText2("Chats", "聊天"), wechatTabChat)
		state.declareWeChatTab(c, hitWeChatTabArticles, state.wechatText2("Articles", "公众号"), wechatTabArticles)
		state.declareWeChatTab(c, hitWeChatTabVoice, state.wechatText2("Voice", "语音"), wechatTabVoice)
		state.declareWeChatTab(c, hitWeChatTabSearch, state.wechatText2("Search", "搜索"), wechatTabSearch)
	})
}

func (state *State) declareWeChatTab(c ui.C, id gfx.ID, label string, tab wechatTab) {
	pal := state.pal
	active := state.wechat.tab == tab
	width := toolbarButtonWidth(c.Canvas(), label, false) + 12
	if width < 54 {
		width = 54
	}
	foreground := pal.muted
	underline := gfx.Color{}
	weight := gfx.WeightRegular
	if active {
		foreground, underline, weight = pal.text, pal.accent, gfx.WeightSemibold
	}
	tabBox := ui.Column(c).Height(wechatTabsHeight-1).Width(width).Shrink(0).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active})
	tabBox.Children(func() {
		ui.Column(c).Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(metrics.FontSizeS + 1).Weight(weight).Color(foreground).Ellipsis()
		})
		ui.Slot(c).Height(2).Shrink(0).FillWidth().Background(underline)
	})
}

func (state *State) declareWeChatImportProgress(c ui.C) {
	wechatState := &state.wechat
	pal := state.pal
	label, detail := state.wechatImportLabel(wechatState.progress)
	done, total := wechatState.progress.Done, wechatState.progress.Total
	fraction := float32(0)
	if total > 0 {
		fraction = float32(done) / float32(total)
	}
	if fraction > 1 {
		fraction = 1
	}
	if fraction < 0 {
		fraction = 0
	}
	percent := int(fraction * 100)
	ui.Row(c).Height(30).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
		ui.Text(c, detail).FontSize(11).Color(pal.muted).Grow(1).MinWidth(0).Ellipsis()
		ui.Row(c).Width(190).Height(6).Shrink(0).Radius(3).Background(pal.line).Children(func() {
			width := float32(190) * fraction
			if width > 0 && width < 2 {
				width = 2
			}
			ui.Slot(c).Width(width).Height(6).Shrink(0).Radius(3).Background(pal.accent)
		})
		ui.Text(c, fmt.Sprintf("%s %d%%", label, percent)).FontSize(10).Color(pal.muted).Shrink(0)
	})
}

func (state *State) wechatImportLabel(progress wechat.ImportProgress) (string, string) {
	switch progress.Phase {
	case "articles":
		if progress.Reused {
			return state.wechatText2("Articles current", "文章已是最新"), state.wechatText2("Skipping unchanged articles", "文章未变化，跳过")
		}
		return state.wechatText2("Articles", "文章"), fmt.Sprintf(state.wechatText2("Reading %s · %d / %d", "读取 %s · %d / %d"), progress.Detail, progress.Done, progress.Total)
	case "chat":
		if progress.Reused {
			return state.wechatText2("Chats current", "聊天已是最新"), state.wechatText2("Skipping unchanged chat export", "聊天导出未变化，跳过")
		}
		return state.wechatText2("Chats", "聊天"), fmt.Sprintf(state.wechatText2("Reading %s · %d / %d", "读取 %s · %d / %d"), progress.Detail, progress.Done, progress.Total)
	case "voice":
		if progress.Reused {
			return state.wechatText2("Voice current", "语音已是最新"), state.wechatText2("Skipping unchanged voice manifest", "语音清单未变化，跳过")
		}
		return state.wechatText2("Voice", "语音"), fmt.Sprintf(state.wechatText2("Linking clips · %d / %d", "关联语音 · %d / %d"), progress.Done, progress.Total)
	case "done":
		return state.wechatText2("Done", "完成"), state.wechatText2("Refreshing the page", "正在刷新页面")
	}
	return state.wechatText2("Preparing", "准备中"), state.wechatText2("Checking the export folder", "检查导出目录")
}

func (state *State) wechatEmpty(c ui.C, icon uint8, text string) {
	pal := state.pal
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Icon(c, lucideIcons[icon]).Size(26, 26).Color(pal.faint)
		ui.Wrap(c, text).FontSize(metrics.FontSizeS).Color(pal.muted).MarginSides(8, 0, 0, 0).MaxWidth(520)
	})
}

func (state *State) declareWeChatOverview(c ui.C) {
	wechatState := &state.wechat
	pal := state.pal
	if wechatState.overview.Sessions == 0 && wechatState.overview.Articles == 0 && wechatState.overview.Voices == 0 {
		ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, lucideIcons[iconWeChat]).Size(32, 32).Color(pal.faint)
			if wechatState.importing {
				ui.Text(c, state.wechatText2("Building the local archive…", "正在建立本地档案…")).
					FontSize(15).Weight(gfx.WeightSemibold).Color(pal.text).MarginSides(10, 0, 0, 0)
				ui.Text(c, state.wechatText2("Progress is shown above; you can keep using the rest of Motty.",
					"导入进度显示在页头上方，期间可以继续使用 Motty 的其他功能。")).
					FontSize(12).Color(pal.muted).MarginSides(4, 0, 0, 0).Ellipsis().MaxWidth(560)
				return
			}
			ui.Text(c, state.wechatText2("No WeChat archive yet.", "还没有微信档案。")).
				FontSize(15).Weight(gfx.WeightSemibold).Color(pal.text).MarginSides(10, 0, 0, 0)
			ui.Text(c, state.wechatText2("Choose the folder that holds wechat-articles.json, chat-export and voice.",
				"选择包含 wechat-articles.json、chat-export 和 voice 的导出目录。")).
				FontSize(12).Color(pal.muted).MarginSides(4, 0, 0, 0).Ellipsis().MaxWidth(560)
		})
		return
	}
	ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Row(c).Shrink(0).Gap(10).Children(func() {
			state.declareWeChatStatCard(c, state.wechatText2("Messages", "消息"), fmt.Sprintf("%d", wechatState.overview.Messages),
				state.wechatText2("in the archive", "已归档"))
			state.declareWeChatStatCard(c, state.wechatText2("Articles", "文章"), fmt.Sprintf("%d", wechatState.overview.Articles),
				fmt.Sprintf(state.wechatText2("%d accounts", "%d 个公众号"), wechatState.overview.Accounts))
			state.declareWeChatStatCard(c, state.wechatText2("Voice", "语音"), fmt.Sprintf("%d", wechatState.overview.Voices),
				fmt.Sprintf(state.wechatText2("%d transcribed", "%d 条已转写"), wechatState.overview.Transcribed))
			state.declareWeChatStatCard(c, state.wechatText2("Chats", "会话"), fmt.Sprintf("%d", wechatState.overview.Sessions),
				state.wechatText2("direct and group", "私聊与群聊"))
		})
		ui.Slot(c).Height(10).Shrink(0)
		ui.Row(c).Shrink(0).Gap(10).Children(func() {
			state.declareWeChatStatCard(c, state.wechatText2("Images", "图片"), fmt.Sprintf("%d / %d", wechatState.overview.ImagesLocal, wechatState.overview.Images),
				state.wechatText2("local originals", "本地原件"))
			state.declareWeChatStatCard(c, state.wechatText2("Videos", "视频"), fmt.Sprintf("%d / %d", wechatState.overview.VideosLocal, wechatState.overview.Videos),
				state.wechatText2("local originals", "本地原件"))
			state.declareWeChatStatCard(c, state.wechatText2("Unknown names", "未知公众号"), fmt.Sprintf("%d", wechatState.overview.UnknownNames),
				state.wechatText2("articles without an account", "没有公众号名"))
			state.declareWeChatStatCard(c, state.wechatText2("Archive", "档案库"), fmt.Sprintf("%d", wechatState.overview.Messages+wechatState.overview.Articles+wechatState.overview.Voices),
				state.wechatText2("rows indexed", "条索引记录"))
		})

		ui.Slot(c).Height(14).Shrink(0)
		ui.Row(c).Shrink(0).Gap(16).Children(func() {
			state.declareWeChatPanel(c, state.wechatText2("Time coverage", "时间覆盖"), func() {
				state.declareWeChatMetaLine(c, state.wechatText2("Chat", "聊天"), wechatRange(wechatState.overview.ChatFirst, wechatState.overview.ChatLast))
				state.declareWeChatMetaLine(c, state.wechatText2("Articles", "公众号"), wechatRange(wechatState.overview.ArticleFirst, wechatState.overview.ArticleLast))
				state.declareWeChatMetaLine(c, state.wechatText2("Voice", "语音"), wechatRange(wechatState.overview.VoiceFirst, wechatState.overview.VoiceLast))
			})
			state.declareWeChatPanel(c, state.wechatText2("Article sources", "文章来源"), func() {
				state.declareWeChatMetaLine(c, state.wechatText2("Pushed", "推送"), fmt.Sprintf("%d", wechatState.overview.Sources.Push))
				state.declareWeChatMetaLine(c, state.wechatText2("Favorites", "收藏"), fmt.Sprintf("%d", wechatState.overview.Sources.Favorite))
				state.declareWeChatMetaLine(c, state.wechatText2("Chat shares", "聊天分享"), fmt.Sprintf("%d", wechatState.overview.Sources.Chat))
				state.declareWeChatMetaLine(c, state.wechatText2("Moments", "朋友圈"), fmt.Sprintf("%d", wechatState.overview.Sources.Moments))
				state.declareWeChatMetaLine(c, state.wechatText2("Browser history", "浏览"), fmt.Sprintf("%d", wechatState.overview.Sources.Browse))
			})
		})
		ui.Slot(c).Height(12).Shrink(0)
		state.declareWeChatPanel(c, state.wechatText2("Archive source", "档案来源"), func() {
			state.declareWeChatMetaLine(c, state.wechatText2("Export folder", "导出目录"), wechatState.overview.ExportDir)
			state.declareWeChatMetaLine(c, state.wechatText2("Imported at", "导入时间"), wechatState.overview.ImportedAt)
			state.declareWeChatMetaLine(c, state.wechatText2("Archive file", "档案文件"), state.wechatArchivePath())
			ui.Text(c, state.wechatText2("The archive is a local read-only index. The exporter's decrypted databases and keys are not kept here.",
				"档案库是本机只读索引，不保存导出器留下的解密数据库与密钥。")).
				FontSize(11).Color(pal.muted).MarginSides(6, 0, 4, 0).Ellipsis()
		})
	})
	ui.Slot(c).Height(10).Shrink(0)
}

func (state *State) declareWeChatStatCard(c ui.C, label, value, detail string) {
	pal := state.pal
	ui.Column(c).Grow(1).Basis(0).Height(82).Shrink(0).PadSides(12, 14, 10, 14).
		Border(1, pal.line).Radius(radius.control).Background(pal.surface).Children(func() {
		ui.Text(c, label).FontSize(11).Color(pal.muted).Height(18).Shrink(0).Ellipsis()
		ui.Text(c, value).FontSize(20).Weight(gfx.WeightSemibold).Color(pal.text).Height(28).Shrink(0).Ellipsis()
		ui.Text(c, detail).FontSize(10).Color(pal.faint).Height(16).Shrink(0).Ellipsis()
	})
}

func (state *State) declareWeChatPanel(c ui.C, title string, content func()) {
	pal := state.pal
	ui.Column(c).Grow(1).Basis(0).Shrink(0).PadSides(12, 14, 10, 14).
		Border(1, pal.line).Radius(radius.control).Background(pal.surface).Children(func() {
		ui.Text(c, title).FontSize(12).Weight(gfx.WeightSemibold).Color(pal.text).Height(22).Shrink(0).Ellipsis()
		content()
	})
}

func (state *State) declareWeChatMetaLine(c ui.C, label, value string) {
	pal := state.pal
	ui.Row(c).Height(20).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(11).Color(pal.muted).Width(90).Shrink(0).Ellipsis()
		ui.Text(c, value).FontSize(11).Color(pal.text).Grow(1).MinWidth(0).Ellipsis()
	})
}

func wechatRange(first, last int64) string {
	if first <= 0 || last <= 0 {
		return "—"
	}
	return fmt.Sprintf("%s → %s", time.Unix(first, 0).Local().Format("2006-01-02"), time.Unix(last, 0).Local().Format("2006-01-02"))
}

func (state *State) declareWeChatChat(c ui.C) {
	wechatState := &state.wechat
	pal := state.pal
	if len(wechatState.sessions) == 0 {
		state.wechatEmpty(c, iconWeChat, state.wechatText2("No chat sessions in the archive.", "档案里还没有聊天会话。"))
		return
	}
	if query := strings.TrimSpace(wechatState.sessionQuery.Text()); query != wechatState.sessionQueryShown {
		state.rebuildWeChatRows()
	}
	ui.Row(c).Grow(1).Shrink(1).MinHeight(0).Gap(12).Children(func() {
		left := ui.Column(c).Width(wechatSessionWidth).Shrink(0).MinHeight(0).FillHeight().
			Border(1, pal.line).Radius(radius.control).Background(pal.surface).Clip()
		left.Children(func() {
			ui.Row(c).Height(38).Shrink(0).FillWidth().PadSides(8, 10, 6, 10).Items(ui.Center).Children(func() {
				ui.TextField(c, &wechatState.sessionQuery, state.wechatText2("Search chats", "搜索会话"), state.wechatText2("Name or id", "名称或 ID"), ui.WithID(hitWeChatSessionSearch)).
					Icon(lucideIcons[iconSearch]).Height(28).Grow(1)
			})
			ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(pal.line)
			if len(wechatState.sessionRows) == 0 {
				state.wechatEmpty(c, iconSearch, state.wechatText2("No matching chat.", "没有匹配的会话。"))
				return
			}
			state.declareWeChatSessionList(c)
		})

		center := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillHeight().Gap(0)
		center.Children(func() {
			session, _ := state.selectedWeChatSession()
			ui.Row(c).Height(44).Shrink(0).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, session.Name).FontSize(14).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis()
					ui.Text(c, state.wechatSessionKind(session)).FontSize(10).Color(pal.muted).Ellipsis()
				})
				ui.TextField(c, &wechatState.messageQuery, state.wechatText2("Search messages", "搜索消息"), state.wechatText2("Text, voice transcript, sender", "正文、语音转写、发送者"), ui.WithID(hitWeChatMessageSearch)).
					Icon(lucideIcons[iconSearch]).Height(28).Width(300).Shrink(0)
			})
			ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(pal.line)
			if len(wechatState.messageRows) == 0 {
				state.wechatEmpty(c, iconSearch, state.wechatText2("No matching message.", "没有匹配的消息。"))
				return
			}
			state.declareWeChatMessageList(c)
		})
	})
}

func (state *State) declareWeChatSessionList(c ui.C) {
	wechatState := &state.wechat
	state.syncWeChatSessionSelection()
	ui.List(c, &wechatState.sessionList, len(wechatState.sessionRows), state.declareWeChatSessionRow).
		Grow(1).Basis(0).MinHeight(0).Scrollbars().ScrollbarSize(6).Label(state.wechatText2("Chats", "会话"))
}

func (state *State) syncWeChatSessionSelection() {
	wechatState := &state.wechat
	if selected := wechatState.sessionList.Selected(); selected >= 0 && selected < len(wechatState.sessionRows) {
		id := wechatState.sessions[wechatState.sessionRows[selected]].ID
		if id != wechatState.selectedSession {
			wechatState.selectedSession = id
			state.rebuildWeChatMessageRows()
		}
		return
	}
	if wechatState.selectedSession != "" {
		for index, rowIndex := range wechatState.sessionRows {
			if wechatState.sessions[rowIndex].ID == wechatState.selectedSession {
				wechatState.sessionList.Select(index)
				return
			}
		}
	}
	if len(wechatState.sessionRows) > 0 {
		wechatState.sessionList.Select(0)
		wechatState.selectedSession = wechatState.sessions[wechatState.sessionRows[0]].ID
		state.rebuildWeChatMessageRows()
	}
}

func (state *State) declareWeChatSessionRow(row ui.ListRow) {
	wechatState := &state.wechat
	pal := state.pal
	if row.Index < 0 || row.Index >= len(wechatState.sessionRows) {
		return
	}
	session := wechatState.sessions[wechatState.sessionRows[row.Index]]
	selected := session.ID == wechatState.selectedSession
	background := gfx.Color{}
	if selected {
		background = withAlpha(pal.accent, 0.12)
	}
	row.Element.Height(58).FillWidth().PadSides(8, 4, 6, 4).Radius(4).Background(background).
		HitWith(row.ID, session.Name, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: selected}).Children(func() {
		ui.Column(row.C).Grow(1).MinWidth(0).PadSides(5, 8, 4, 8).Children(func() {
			ui.Row(row.C).Height(19).Gap(6).Items(ui.Center).Children(func() {
				ui.Text(row.C, session.Name).FontSize(12).Weight(gfx.WeightSemibold).Color(pal.text).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(row.C, wechatShortTime(session.LastTS)).FontSize(9).Color(pal.faint).Shrink(0)
			})
			ui.Row(row.C).Height(16).Gap(6).Items(ui.Center).Children(func() {
				ui.Text(row.C, state.wechatSessionKind(session)).FontSize(9).Color(pal.muted).Ellipsis()
				ui.Text(row.C, fmt.Sprintf("%d", session.MessageCount)).FontSize(9).Color(pal.faint).Shrink(0)
			})
		})
	})
}

func (state *State) declareWeChatMessageList(c ui.C) {
	wechatState := &state.wechat
	ui.List(c, &wechatState.messageList, len(wechatState.messageRows), state.declareWeChatMessageRow).
		Grow(1).Basis(0).MinHeight(0).Scrollbars().ScrollbarSize(8).Label(state.wechatText2("Messages", "消息"))
}

func (state *State) declareWeChatMessageRow(row ui.ListRow) {
	wechatState := &state.wechat
	pal := state.pal
	if row.Index < 0 || row.Index >= len(wechatState.messageRows) {
		return
	}
	message := wechatState.messages[wechatState.selectedSession][wechatState.messageRows[row.Index]]
	if message.Kind == "sys" {
		row.Element.PadSides(8, 16, 8, 16).FillWidth().Children(func() {
			ui.Wrap(row.C, message.Text).FontSize(10).Color(pal.faint)
		})
		return
	}
	self := message.IsSelf
	bubble := pal.surface
	border := pal.line
	if self {
		bubble = withAlpha(pal.accent, 0.12)
		border = withAlpha(pal.accent, 0.35)
	}
	if row.Selected() {
		border = pal.accent
	}
	row.Element.PadSides(5, 8, 5, 8).FillWidth().Children(func() {
		ui.Column(row.C).Grow(1).MinWidth(0).PadSides(9, 12, 9, 12).Radius(6).
			Border(1, border).Background(bubble).Children(func() {
			ui.Row(row.C).Height(18).Gap(8).Items(ui.Center).Children(func() {
				sender := message.Sender
				if sender == "" {
					sender = state.wechatText2("Unknown", "未知")
				}
				if self {
					sender = state.wechatText2("Me", "我")
				}
				ui.Text(row.C, sender).FontSize(10).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis()
				ui.Text(row.C, wechatMessageKind(state, message)).FontSize(9).Color(pal.muted).Shrink(0)
				ui.Slot(row.C).Grow(1)
				ui.Text(row.C, wechat.FormatTime(message.TS)).FontSize(9).Color(pal.faint).Shrink(0)
			})
			if message.Text != "" {
				ui.Wrap(row.C, message.Text).FontSize(12).Color(pal.text).MarginSides(3, 0, 2, 0)
			}
			if message.Transcript != "" {
				ui.Row(row.C).PadSides(6, 7, 5, 7).Radius(4).Background(withAlpha(pal.accent, 0.08)).Children(func() {
					ui.Icon(row.C, lucideIcons[iconRecord]).Size(12, 12).Color(pal.accent).MarginSides(0, 5, 0, 0)
					ui.Wrap(row.C, message.Transcript).FontSize(11).Color(pal.muted)
				})
			}
			if message.Kind == "voice" {
				state.declareWeChatMessageVoice(row.C, row.Index, message)
			}
			if message.MediaLocal && message.MediaPath != "" &&
				(message.MediaKind == "image" || message.Kind == "image" || message.MediaKind == "sticker") {
				state.declareWeChatMessageImage(row.C, message)
			}
			if message.MediaPath != "" || message.MediaKind != "" {
				state.declareWeChatMediaLine(row.C, message)
			}
		})
	})
}

func (state *State) declareWeChatMessageImage(c ui.C, message wechat.Message) {
	pal := state.pal
	bitmap, status := state.wechatThumbnail(message.MediaPath)
	switch status {
	case "ok":
		width, height := wechatThumbnailSize(bitmap.Width, bitmap.Height)
		ui.Column(c).Width(float32(width)).Height(float32(height)).Shrink(0).
			Radius(6).Clip().MarginSides(4, 0, 4, 0).Children(func() {
			ui.Image(c, bitmap).Size(float32(width), float32(height))
		})
	case "loading":
		ui.Row(c).Width(150).Height(74).Shrink(0).Radius(6).Border(1, pal.line).
			Background(withAlpha(pal.surfaceSoft, 0.8)).Items(ui.Center).Justify(ui.Center).
			MarginSides(4, 0, 4, 0).Children(func() {
			ui.Icon(c, lucideIcons[iconImage]).Size(18, 18).Color(pal.faint)
		})
	default:
		ui.Text(c, state.wechatText2("Thumbnail unavailable", "缩略图不可用")).FontSize(9).Color(pal.faint).
			MarginSides(4, 0, 2, 0).Ellipsis()
	}
}

func (state *State) declareWeChatMessageVoice(c ui.C, rowIndex int, message wechat.Message) {
	voice, ok := state.wechatVoiceForMessage(message)
	if !ok {
		return
	}
	pal := state.pal
	playing := state.wechat.audioVoice == voice.ID
	playLabel := state.wechatText2("Play", "播放")
	if playing {
		playLabel = state.wechatText2("Stop", "停止")
	}
	durationMS := message.DurationMS
	if durationMS <= 0 {
		durationMS = voice.DurationMS
	}
	ui.Row(c).Height(30).Shrink(0).Gap(8).MarginSides(4, 0, 2, 0).Items(ui.Center).Children(func() {
		icon := uint8(iconPlay)
		if playing {
			icon = iconStop
		}
		ui.Row(c).Width(24).Height(24).Shrink(0).Radius(12).Background(withAlpha(pal.accent, 0.14)).
			Items(ui.Center).Justify(ui.Center).
			HitWith(hitWeChatMessageVoice.At(rowIndex), playLabel, gfx.HitOptions{Role: gfx.RoleButton, Selected: playing}).
			Children(func() {
				ui.Icon(c, lucideIcons[icon]).Size(13, 13).Color(pal.accent)
			})
		ui.Row(c).Width(92).Height(4).Shrink(0).Radius(2).Background(pal.line).Children(func() {
			width := float32(0)
			if playing && state.wechat.audioDuration > 0 {
				elapsed := time.Since(state.wechat.audioStarted)
				width = float32(92) * float32(elapsed.Milliseconds()) / float32(state.wechat.audioDuration)
			}
			if width > 92 {
				width = 92
			}
			ui.Slot(c).Width(width).Height(4).Shrink(0).Radius(2).Background(pal.accent)
		})
		ui.Text(c, wechatDuration(durationMS)).FontSize(9).Color(pal.muted).Shrink(0)
	})
}

func (state *State) declareWeChatMediaLine(c ui.C, message wechat.Message) {
	pal := state.pal
	label := wechatMessageKind(state, message)
	if message.MediaBytes > 0 {
		label += " · " + wechat.HumanBytes(message.MediaBytes)
	}
	if message.MediaWidth > 0 && message.MediaHeight > 0 {
		label += fmt.Sprintf(" · %dx%d", message.MediaWidth, message.MediaHeight)
	}
	voiceLinked := false
	if message.Kind == "voice" {
		_, voiceLinked = state.wechatVoiceForMessage(message)
	}
	if !message.MediaLocal && !voiceLinked {
		label += " · " + state.wechatText2("no local file", "本地无原件")
	}
	ui.Row(c).Height(18).Gap(6).Items(ui.Center).Children(func() {
		ui.Icon(c, lucideIcons[iconImage]).Size(12, 12).Color(pal.faint)
		ui.Text(c, label).FontSize(10).Color(pal.muted).Ellipsis()
		if message.MediaPath != "" {
			ui.Text(c, filepath.Base(message.MediaPath)).FontSize(9).Color(pal.faint).Grow(1).MinWidth(0).Ellipsis()
		}
	})
}

func wechatMessageKind(state *State, message wechat.Message) string {
	switch message.Kind {
	case "text":
		return state.wechatText2("text", "文本")
	case "image":
		return state.wechatText2("image", "图片")
	case "video":
		return state.wechatText2("video", "视频")
	case "voice":
		return state.wechatText2("voice", "语音")
	case "file":
		return state.wechatText2("file", "文件")
	case "link":
		return state.wechatText2("link", "链接")
	case "quote":
		return state.wechatText2("quote", "引用")
	case "forward":
		return state.wechatText2("forward", "合并转发")
	case "sticker":
		return state.wechatText2("sticker", "表情")
	case "app":
		return state.wechatText2("app", "应用消息")
	case "mini":
		return state.wechatText2("mini program", "小程序")
	case "sys":
		return state.wechatText2("system", "系统")
	case "solan":
		return state.wechatText2("shared link", "分享卡片")
	case "call":
		return state.wechatText2("call", "通话")
	}
	if message.Kind == "" {
		return state.wechatText2("message", "消息")
	}
	return message.Kind
}

func wechatShortTime(ts int64) string {
	if ts <= 0 {
		return ""
	}
	t := time.Unix(ts, 0).Local()
	now := time.Now()
	if t.Year() == now.Year() {
		return t.Format("01-02")
	}
	return t.Format("2006-01")
}

func (state *State) declareWeChatArticles(c ui.C) {
	wechatState := &state.wechat
	pal := state.pal
	if len(wechatState.articles) == 0 {
		state.wechatEmpty(c, iconNotebook, state.wechatText2("No articles in the archive.", "档案里还没有公众号文章。"))
		return
	}
	if query := strings.TrimSpace(wechatState.articleQuery.Text()); query != wechatState.articleQueryShown {
		state.rebuildWeChatArticleRows()
	}
	ui.Row(c).Height(34).Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.TextField(c, &wechatState.articleQuery, state.wechatText2("Search articles", "搜索文章"), state.wechatText2("Title or account", "标题或公众号"), ui.WithID(hitWeChatArticleSearch)).
			Icon(lucideIcons[iconSearch]).Height(28).Width(300).Shrink(0)
		for index, source := range weChatArticleSources {
			state.declareWeChatChip(c, hitWeChatArticleSource.At(index), state.wechatText2(source.label, source.label), wechatState.articleSource == source.value)
		}
		ui.Slot(c).Grow(1)
		ui.Text(c, fmt.Sprintf(state.wechatText2("%d results", "%d 条结果"), len(wechatState.articleRows))).
			FontSize(10).Color(pal.muted).Shrink(0)
	})
	ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(pal.line)
	ui.Row(c).Grow(1).Shrink(1).MinHeight(0).Gap(10).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillHeight().Children(func() {
			ui.Row(c).Height(26).Shrink(0).FillWidth().PadSides(0, 12, 0, 12).Items(ui.Center).Children(func() {
				ui.Text(c, state.wechatText2("Title", "标题")).FontSize(10).Color(pal.faint).Grow(1)
				ui.Text(c, state.wechatText2("Source", "来源")).FontSize(10).Color(pal.faint).Width(80).Shrink(0)
				ui.Text(c, state.wechatText2("Date", "时间")).FontSize(10).Color(pal.faint).Width(104).Shrink(0)
			})
			if len(wechatState.articleRows) == 0 {
				state.wechatEmpty(c, iconSearch, state.wechatText2("No matching article.", "没有匹配的文章。"))
				return
			}
			state.declareWeChatArticleList(c)
		})
		if article, ok := state.selectedWeChatArticle(); ok {
			state.declareWeChatArticlePreview(c, article)
		}
	})
}

func (state *State) declareWeChatArticleList(c ui.C) {
	wechatState := &state.wechat
	state.syncWeChatArticleSelection()
	ui.List(c, &wechatState.articleList, len(wechatState.articleRows), state.declareWeChatArticleRow).
		Grow(1).Basis(0).MinHeight(0).Scrollbars().ScrollbarSize(8).Label(state.wechatText2("Articles", "文章"))
}

func (state *State) syncWeChatArticleSelection() {
	wechatState := &state.wechat
	if selected := wechatState.articleList.Selected(); selected >= 0 && selected < len(wechatState.articleRows) {
		wechatState.selectedArticle = wechatState.articles[wechatState.articleRows[selected]].ID
		return
	}
	if wechatState.selectedArticle != 0 {
		for index, rowIndex := range wechatState.articleRows {
			if wechatState.articles[rowIndex].ID == wechatState.selectedArticle {
				wechatState.articleList.Select(index)
				return
			}
		}
	}
	if len(wechatState.articleRows) > 0 {
		wechatState.articleList.Select(0)
		wechatState.selectedArticle = wechatState.articles[wechatState.articleRows[0]].ID
	}
}

func (state *State) declareWeChatArticleRow(row ui.ListRow) {
	wechatState := &state.wechat
	pal := state.pal
	if row.Index < 0 || row.Index >= len(wechatState.articleRows) {
		return
	}
	article := wechatState.articles[wechatState.articleRows[row.Index]]
	background := gfx.Color{}
	if article.ID == wechatState.selectedArticle {
		background = withAlpha(pal.accent, 0.12)
	}
	row.Element.Height(48).FillWidth().PadSides(6, 12, 6, 12).Radius(4).Background(background).
		HitWith(row.ID, article.Title, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: article.ID == wechatState.selectedArticle}).Children(func() {
		ui.Column(row.C).Grow(1).MinWidth(0).Children(func() {
			ui.Text(row.C, article.Title).FontSize(12).Weight(gfx.WeightMedium).Color(pal.text).Height(20).Ellipsis()
			account := article.Account
			if account == "" {
				account = state.wechatText2("Unknown account", "未知公众号")
			}
			ui.Text(row.C, account).FontSize(10).Color(pal.muted).Height(17).Ellipsis()
		})
		ui.Text(row.C, article.Source).FontSize(9).Color(pal.muted).Width(80).Shrink(0).Ellipsis()
		ui.Text(row.C, article.DisplayTime).FontSize(9).Color(pal.faint).Width(104).Shrink(0).Ellipsis()
	})
}

func (state *State) declareWeChatArticlePreview(c ui.C, article wechat.Article) {
	pal := state.pal
	ui.Column(c).Width(wechatPreviewWidth).Shrink(0).MinHeight(0).FillHeight().
		Border(1, pal.line).Radius(radius.control).Background(pal.surface).Children(func() {
		ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Scrollbars().Children(func() {
			ui.Wrap(c, article.Title).FontSize(15).Weight(gfx.WeightSemibold).Color(pal.text).MarginSides(14, 14, 8, 14)
			account := article.Account
			if account == "" {
				account = state.wechatText2("Unknown account", "未知公众号")
			}
			ui.Text(c, account).FontSize(11).Color(pal.muted).MarginSides(0, 14, 6, 14).Ellipsis()
			ui.Row(c).Height(24).Gap(8).MarginSides(0, 14, 0, 14).Items(ui.Center).Children(func() {
				state.declareWeChatChip(c, gfx.ID{}, article.Source, true)
				ui.Text(c, article.DisplayTime).FontSize(10).Color(pal.faint).Ellipsis()
				if article.YearMonth != "" {
					ui.Text(c, article.YearMonth).FontSize(10).Color(pal.faint).Ellipsis()
				}
			})
			ui.Slot(c).Height(1).Shrink(0).MarginSides(14, 14, 8, 14).Background(pal.line)
			ui.Wrap(c, article.URL).FontSize(10).Color(pal.muted).MarginSides(0, 14, 10, 14)
			openLabel := state.wechatText2("Open article", "打开原文")
			openWidth := toolbarButtonWidth(c.Canvas(), openLabel, false)
			state.declareButtonSized(c, hitWeChatOpenArticle, openLabel, iconExternal, false, false, article.URL != "", toolbarFont, false).
				Size(openWidth, 28).MarginSides(0, 14, 10, 14)
		})
	})
}

func (state *State) declareWeChatChip(c ui.C, id gfx.ID, label string, active bool) {
	pal := state.pal
	foreground := pal.muted
	background := gfx.Color{}
	if active {
		foreground = pal.text
		background = withAlpha(pal.accent, 0.16)
	}
	width := toolbarButtonWidth(c.Canvas(), label, false) + 4
	if width < 44 {
		width = 44
	}
	box := ui.Row(c).Height(24).Width(width).Shrink(0).Radius(4).Background(background).Items(ui.Center).Justify(ui.Center)
	if id != (gfx.ID{}) {
		box.HitWith(id, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active})
	}
	box.Children(func() {
		ui.Text(c, label).FontSize(10).Weight(gfx.WeightMedium).Color(foreground).Ellipsis()
	})
}

func (state *State) declareWeChatVoice(c ui.C) {
	wechatState := &state.wechat
	pal := state.pal
	if len(wechatState.voices) == 0 {
		state.wechatEmpty(c, iconRecord, state.wechatText2("No voice clips in the archive.", "档案里还没有语音。"))
		return
	}
	if query := strings.TrimSpace(wechatState.voiceQuery.Text()); query != wechatState.voiceQueryShown {
		state.rebuildWeChatVoiceRows()
	}
	ui.Row(c).Height(34).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		ui.TextField(c, &wechatState.voiceQuery, state.wechatText2("Search transcripts", "搜索转写"), state.wechatText2("Text, chat or sender", "文本、会话或发送者"), ui.WithID(hitWeChatVoiceSearch)).
			Icon(lucideIcons[iconSearch]).Height(28).Width(320).Shrink(0)
		ui.Text(c, fmt.Sprintf(state.wechatText2("%d clips", "%d 条语音"), len(wechatState.voiceRows))).FontSize(10).Color(pal.muted)
	})
	ui.Slot(c).Height(1).Shrink(0).FillWidth().Background(pal.line)
	ui.Row(c).Grow(1).Shrink(1).MinHeight(0).Gap(10).Children(func() {
		state.syncWeChatVoiceSelection()
		ui.List(c, &wechatState.voiceList, len(wechatState.voiceRows), state.declareWeChatVoiceRow).
			Grow(1).Basis(0).MinHeight(0).Scrollbars().ScrollbarSize(8).Label(state.wechatText2("Voice clips", "语音"))
		if voice, ok := state.selectedWeChatVoice(); ok {
			state.declareWeChatVoicePreview(c, voice)
		}
	})
}

func (state *State) syncWeChatVoiceSelection() {
	wechatState := &state.wechat
	if selected := wechatState.voiceList.Selected(); selected >= 0 && selected < len(wechatState.voiceRows) {
		wechatState.selectedVoice = wechatState.voices[wechatState.voiceRows[selected]].ID
		return
	}
	if wechatState.selectedVoice != 0 {
		for index, rowIndex := range wechatState.voiceRows {
			if wechatState.voices[rowIndex].ID == wechatState.selectedVoice {
				wechatState.voiceList.Select(index)
				return
			}
		}
	}
	if len(wechatState.voiceRows) > 0 {
		wechatState.voiceList.Select(0)
		wechatState.selectedVoice = wechatState.voices[wechatState.voiceRows[0]].ID
	}
}

func (state *State) declareWeChatVoiceRow(row ui.ListRow) {
	wechatState := &state.wechat
	pal := state.pal
	if row.Index < 0 || row.Index >= len(wechatState.voiceRows) {
		return
	}
	voice := wechatState.voices[wechatState.voiceRows[row.Index]]
	background := gfx.Color{}
	if voice.ID == wechatState.selectedVoice {
		background = withAlpha(pal.accent, 0.12)
	}
	row.Element.Height(62).FillWidth().PadSides(7, 12, 7, 12).Radius(4).Background(background).
		HitWith(row.ID, voice.SessionName, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: voice.ID == wechatState.selectedVoice}).Children(func() {
		ui.Icon(row.C, lucideIcons[iconRecord]).Size(16, 16).Color(pal.accent)
		ui.Column(row.C).Grow(1).MinWidth(0).Children(func() {
			ui.Row(row.C).Height(19).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(row.C, voice.SessionName).FontSize(12).Weight(gfx.WeightSemibold).Color(pal.text).Grow(1).Ellipsis()
				ui.Text(row.C, wechatDuration(voice.DurationMS)).FontSize(9).Color(pal.faint).Shrink(0)
			})
			ui.Wrap(row.C, voice.Transcript).FontSize(10).Color(pal.muted).Height(31).LineHeight(16)
		})
	})
}

func (state *State) declareWeChatVoicePreview(c ui.C, voice wechat.Voice) {
	pal := state.pal
	ui.Column(c).Width(wechatPreviewWidth).Shrink(0).MinHeight(0).FillHeight().
		Border(1, pal.line).Radius(radius.control).Background(pal.surface).Children(func() {
		ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Scrollbars().Children(func() {
			ui.Text(c, voice.SessionName).FontSize(15).Weight(gfx.WeightSemibold).Color(pal.text).MarginSides(14, 14, 4, 14).Ellipsis()
			ui.Text(c, fmt.Sprintf("%s · %s · %s", voice.Sender, voice.Time, wechatDuration(voice.DurationMS))).
				FontSize(10).Color(pal.muted).MarginSides(0, 14, 10, 14).Ellipsis()
			ui.Row(c).Height(36).Gap(8).MarginSides(0, 14, 8, 14).Items(ui.Center).Children(func() {
				playLabel := state.wechatText2("Play", "播放")
				playWidth := toolbarButtonWidth(c.Canvas(), playLabel, true)
				playing := state.wechat.audioVoice == voice.ID
				if playing {
					playLabel = state.wechatText2("Playing", "播放中")
				}
				state.declareButtonSized(c, hitWeChatPlayVoice, playLabel, iconPlay, true, false, voice.WAVPath != "", toolbarFont, false).
					Size(playWidth, 30)
				stopLabel := state.wechatText2("Stop", "停止")
				stopWidth := toolbarButtonWidth(c.Canvas(), stopLabel, true)
				state.declareButtonSized(c, hitWeChatStopVoice, stopLabel, iconStop, false, false, state.wechat.audioOutput != nil, toolbarFont, false).
					Size(stopWidth, 30)
			})
			if state.wechat.audioStatus != "" {
				ui.Wrap(c, state.wechat.audioStatus).FontSize(10).Color(pal.muted).MarginSides(0, 14, 6, 14)
			}
			if state.wechat.audioVoice == voice.ID {
				fraction := float32(0)
				if state.wechat.audioDuration > 0 {
					fraction = float32(time.Since(state.wechat.audioStarted).Milliseconds()) / float32(state.wechat.audioDuration)
				}
				if fraction > 1 {
					fraction = 1
				}
				ui.Row(c).Height(18).Gap(8).MarginSides(0, 14, 6, 14).Items(ui.Center).Children(func() {
					ui.Row(c).Width(180).Height(4).Shrink(0).Radius(2).Background(pal.line).Children(func() {
						ui.Slot(c).Width(180 * fraction).Height(4).Shrink(0).Radius(2).Background(pal.accent)
					})
					ui.Text(c, wechatDuration(state.wechat.audioDuration)).FontSize(9).Color(pal.faint)
				})
			}
			ui.Slot(c).Height(1).Shrink(0).MarginSides(14, 14, 8, 14).Background(pal.line)
			ui.Wrap(c, voice.Transcript).FontSize(12).Color(pal.text).MarginSides(0, 14, 10, 14)
			ui.Text(c, state.wechatText2("Transcript", "转写")).FontSize(10).Color(pal.faint).MarginSides(0, 14, 4, 14)
			ui.Wrap(c, voice.WAVPath).FontSize(9).Color(pal.muted).MarginSides(0, 14, 10, 14)
		})
	})
}

func (state *State) declareWeChatSearch(c ui.C) {
	wechatState := &state.wechat
	if query := strings.TrimSpace(wechatState.searchQuery.Text()); query != wechatState.searchShown {
		state.rebuildWeChatSearch()
	}
	ui.Row(c).Height(38).Shrink(0).Children(func() {
		ui.TextField(c, &wechatState.searchQuery, state.wechatText2("Search everything", "搜索全部"), state.wechatText2("Messages, articles, voice transcripts", "消息、文章、语音转写"), ui.WithID(hitWeChatSearchField)).
			Icon(lucideIcons[iconSearch]).Height(30).Grow(1).MaxWidth(620)
	})
	ui.Slot(c).Height(8).Shrink(0)
	if wechatState.searchShown == "" {
		state.wechatEmpty(c, iconSearch, state.wechatText2("Search the archive by message, article or voice transcript.", "按消息、文章或语音转写搜索整个档案。"))
		return
	}
	ui.Row(c).Grow(1).Shrink(1).MinHeight(0).Gap(10).Children(func() {
		state.declareWeChatSearchColumn(c, state.wechatText2("Messages", "消息"), len(wechatState.search.Messages), func(index int) {
			state.declareWeChatSearchMessage(c, hitWeChatSearchMessages.At(index), wechatState.search.Messages[index])
		})
		state.declareWeChatSearchColumn(c, state.wechatText2("Articles", "公众号"), len(wechatState.search.Articles), func(index int) {
			state.declareWeChatSearchArticle(c, hitWeChatSearchArticles.At(index), wechatState.search.Articles[index])
		})
		state.declareWeChatSearchColumn(c, state.wechatText2("Voice", "语音"), len(wechatState.search.Voices), func(index int) {
			state.declareWeChatSearchVoice(c, hitWeChatSearchVoices.At(index), wechatState.search.Voices[index])
		})
	})
}

func (state *State) declareWeChatSearchColumn(c ui.C, title string, total int, row func(int)) {
	pal := state.pal
	ui.Column(c).Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Row(c).Height(26).Shrink(0).Gap(6).Items(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(11).Weight(gfx.WeightSemibold).Color(pal.muted).Shrink(0)
			ui.Text(c, fmt.Sprintf("%d", total)).FontSize(10).Color(pal.faint).Shrink(0)
		})
		if total == 0 {
			ui.Text(c, state.wechatText2("No matches.", "没有匹配。")).FontSize(10).Color(pal.faint).Height(22).Shrink(0).MarginSides(4, 0, 8, 0)
			return
		}
		ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Scrollbars().ScrollbarSize(6).Children(func() {
			for index := 0; index < total; index++ {
				row(index)
			}
		})
	})
}

func (state *State) declareWeChatSearchMessage(c ui.C, id gfx.ID, message wechat.Message) {
	pal := state.pal
	session := state.wechat.messagesSessionName(message.SessionID)
	ui.Column(c).Shrink(0).PadSides(8, 12, 8, 12).Radius(4).MarginSides(0, 2, 4, 2).
		Border(1, pal.line).Background(pal.surface).
		HitWith(id, message.Text, gfx.HitOptions{Role: gfx.RoleMenuItem}).Children(func() {
		ui.Row(c).Height(18).Gap(8).Children(func() {
			ui.Text(c, session).FontSize(10).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis()
			ui.Text(c, message.Sender).FontSize(9).Color(pal.muted).Ellipsis()
			ui.Slot(c).Grow(1)
			ui.Text(c, wechat.FormatTime(message.TS)).FontSize(9).Color(pal.faint)
		})
		ui.Wrap(c, wechat.Quote(message.Text, 160)).FontSize(11).Color(pal.text)
	})
}

func (state *State) declareWeChatSearchArticle(c ui.C, id gfx.ID, article wechat.Article) {
	pal := state.pal
	ui.Column(c).Shrink(0).PadSides(8, 12, 8, 12).Radius(4).MarginSides(0, 2, 4, 2).
		Border(1, pal.line).Background(pal.surface).
		HitWith(id, article.Title, gfx.HitOptions{Role: gfx.RoleMenuItem}).Children(func() {
		ui.Row(c).Height(20).Gap(8).Children(func() {
			ui.Text(c, article.Title).FontSize(11).Weight(gfx.WeightMedium).Color(pal.text).Grow(1).Ellipsis()
			ui.Text(c, article.DisplayTime).FontSize(9).Color(pal.faint)
		})
		account := article.Account
		if account == "" {
			account = state.wechatText2("Unknown account", "未知公众号")
		}
		ui.Text(c, account+" · "+article.Source).FontSize(9).Color(pal.muted).Ellipsis()
	})
}

func (state *State) declareWeChatSearchVoice(c ui.C, id gfx.ID, voice wechat.Voice) {
	pal := state.pal
	ui.Column(c).Shrink(0).PadSides(8, 12, 8, 12).Radius(4).MarginSides(0, 2, 4, 2).
		Border(1, pal.line).Background(pal.surface).
		HitWith(id, voice.Transcript, gfx.HitOptions{Role: gfx.RoleMenuItem}).Children(func() {
		ui.Row(c).Height(18).Gap(8).Children(func() {
			ui.Text(c, voice.SessionName).FontSize(10).Weight(gfx.WeightSemibold).Color(pal.text).Ellipsis()
			ui.Text(c, voice.Sender).FontSize(9).Color(pal.muted)
			ui.Slot(c).Grow(1)
			ui.Text(c, wechatDuration(voice.DurationMS)).FontSize(9).Color(pal.faint)
		})
		ui.Wrap(c, wechat.Quote(voice.Transcript, 160)).FontSize(11).Color(pal.text)
	})
}

func (wechatState *wechatState) messagesSessionName(id string) string {
	for _, session := range wechatState.sessions {
		if session.ID == id {
			return session.Name
		}
	}
	return id
}

func wechatDuration(ms int) string {
	if ms <= 0 {
		return "0:00"
	}
	seconds := ms / 1000
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

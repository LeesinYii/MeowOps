//go:build wxhelper

package workbench

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/wechat"
	wechatexport "motty/internal/wechat/export"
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
			if state.weChatLiveExportAllowed() {
				syncLabel := state.wechatText2("Sync now", "一键同步")
				if wechatState.exporting || wechatState.importing {
					syncLabel = state.wechatText2("Syncing…", "同步中…")
				}
				syncWidth := toolbarButtonWidth(c.Canvas(), syncLabel, true)
				state.declareButtonSized(c, hitWeChatSync, syncLabel, iconRefresh, true, false, !wechatState.exporting && !wechatState.importing, toolbarFont, false).
					Size(syncWidth, 28)
			} else {
				// A build can carry the assistant without carrying consent to read
				// another process's database keys. In that state the only honest
				// primary action is importing a folder that already exists.
				importLabel := state.wechatText2("Import data", "导入数据")
				importWidth := toolbarButtonWidth(c.Canvas(), importLabel, true)
				state.declareButtonSized(c, hitWeChatImport, importLabel, iconFolderOpen, true, false, !wechatState.exporting && !wechatState.importing, toolbarFont, false).
					Size(importWidth, 28)
			}
			// The reader's own account is configuration, not a name compiled into
			// the program. The label says whether it is set so an unattributed
			// export is something the reader can notice and fix.
			selfLabel := state.wechatText2("My account", "我的账号")
			if wechatState.selfWXID == "" {
				selfLabel = state.wechatText2("Set my account", "设置我的账号")
			}
			selfWidth := toolbarButtonWidth(c.Canvas(), selfLabel, false)
			state.declareButtonSized(c, hitWeChatSelfAccount, selfLabel, iconSettings, false, false, true, toolbarFont, false).
				Size(selfWidth, 28)
			settingsLabel := state.wechatText2("Settings", "微信设置")
			settingsWidth := toolbarButtonWidth(c.Canvas(), settingsLabel, false)
			state.declareButtonSized(c, hitWeChatSettings, settingsLabel, iconSettings, false, false, true, toolbarFont, false).
				Size(settingsWidth, 28)
			refreshLabel := state.wechatText2("Refresh", "刷新")
			refreshWidth := toolbarButtonWidth(c.Canvas(), refreshLabel, true)
			state.declareButtonSized(c, hitWeChatRefresh, refreshLabel, iconRefresh, false, false, !wechatState.importing && !wechatState.exporting, toolbarFont, false).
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
		if wechatState.exporting {
			state.declareWeChatExportProgress(c)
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

func (state *State) declareWeChatExportProgress(c ui.C) {
	wechatState := &state.wechat
	label, detail := state.wechatExportLabel(wechatState.exportProgress)
	done, total := wechatState.exportProgress.Done, wechatState.exportProgress.Total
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
	ui.Row(c).Height(30).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
		ui.Text(c, detail).FontSize(11).Color(state.pal.muted).Grow(1).MinWidth(0).Ellipsis()
		ui.Row(c).Width(190).Height(6).Shrink(0).Radius(3).Background(state.pal.line).Children(func() {
			width := float32(190) * fraction
			if width > 0 && width < 2 {
				width = 2
			}
			ui.Slot(c).Width(width).Height(6).Shrink(0).Radius(3).Background(state.pal.accent)
		})
		ui.Text(c, fmt.Sprintf("%s %d%%", label, int(fraction*100))).FontSize(10).Color(state.pal.muted).Shrink(0)
	})
}

func (state *State) wechatExportLabel(progress wechatexport.Progress) (string, string) {
	labels := map[string]string{
		wechatexport.StageKeys:       state.wechatText2("Keys", "密钥"),
		wechatexport.StageDecrypt:    state.wechatText2("Decrypt", "解密"),
		wechatexport.StageArticles:   state.wechatText2("Articles", "文章"),
		wechatexport.StageChats:      state.wechatText2("Chats", "聊天"),
		wechatexport.StageMedia:      state.wechatText2("Media", "媒体"),
		wechatexport.StageVoice:      state.wechatText2("Voice", "语音"),
		wechatexport.StageDecode:     state.wechatText2("Decode", "解码"),
		wechatexport.StageASR:        state.wechatText2("Transcribe", "转写"),
		wechatexport.StageTranscript: state.wechatText2("Transcript", "文字稿"),
		wechatexport.StageVerify:     state.wechatText2("Verify", "校验"),
		wechatexport.StageDone:       state.wechatText2("Done", "完成"),
	}
	label := labels[progress.Stage]
	if label == "" {
		label = state.wechatText2("Preparing", "准备中")
	}
	detail := progress.Detail
	if detail == "" {
		detail = state.wechatText2("Working…", "正在处理…")
	}
	if progress.Total > 0 {
		detail = fmt.Sprintf("%s · %d / %d", detail, progress.Done, progress.Total)
	}
	return label, detail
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
			return state.wechatText2("Chats current", "聊天已是最新"), state.wechatText2("No new chat data", "聊天没有新数据，跳过")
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
	return state.wechatText2("Preparing", "准备中"), state.wechatText2("Checking the synced data folder", "检查同步数据目录")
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
					"同步进度显示在页头上方，期间可以继续使用 Motty 的其他功能。")).
					FontSize(12).Color(pal.muted).MarginSides(4, 0, 0, 0).Ellipsis().MaxWidth(560)
				return
			}
			ui.Text(c, state.wechatText2("No WeChat archive yet.", "还没有微信档案。")).
				FontSize(15).Weight(gfx.WeightSemibold).Color(pal.text).MarginSides(10, 0, 0, 0)
			ui.Text(c, state.wechatText2("Click Sync to pull articles, chats, voices and media from the local WeChat data. If the account folder is not found, set it once in Overview.",
				"点击右上角「一键同步」，自动获取公众号、聊天、语音和媒体。若找不到账号目录，可在「概览」设置一次。")).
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
		state.declareWeChatPanel(c, state.wechatText2("Sync and annotations", "同步与标注"), func() {
			state.declareWeChatMetaLine(c, state.wechatText2("Synced data folder", "同步数据目录"), wechatState.overview.ExportDir)
			state.declareWeChatMetaLine(c, state.wechatText2("Synced at", "同步时间"), wechatState.overview.ImportedAt)
			state.declareWeChatMetaLine(c, state.wechatText2("Important articles", "重点文章"), fmt.Sprintf("%d", wechatState.overview.Starred))
			state.declareWeChatMetaLine(c, state.wechatText2("Tags", "标签"), fmt.Sprintf(state.wechatText2("%d tags · %d articles", "%d 个标签 · %d 篇文章"), wechatState.overview.Tags, wechatState.overview.Tagged))
			ui.Row(c).Height(30).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
				if state.weChatLiveExportAllowed() {
					setSourceLabel := state.wechatText2("Set WeChat folder", "设置微信目录")
					setSourceWidth := toolbarButtonWidth(c.Canvas(), setSourceLabel, false)
					state.declareButtonSized(c, hitWeChatChooseSource, setSourceLabel, iconFolderOpen, false, false,
						!wechatState.importing && !wechatState.exporting, toolbarFont, false).Size(setSourceWidth, 28)
				}
				importLabel := state.wechatText2("Import existing data", "导入已有数据")
				importWidth := toolbarButtonWidth(c.Canvas(), importLabel, false)
				state.declareButtonSized(c, hitWeChatImport, importLabel, iconFolderOpen, false, false,
					!wechatState.importing && !wechatState.exporting, toolbarFont, false).Size(importWidth, 28)
			})
			note := state.wechatText2("Import reads a folder produced by an earlier sync.",
				"「导入已有数据」读取之前同步生成的目录。")
			if state.weChatLiveExportAllowed() {
				note = state.wechatText2("Sync reads the local WeChat data automatically. Import is only for a folder produced by an earlier sync.",
					"同步会自动读取本机微信数据；「导入已有数据」只用于载入之前同步生成的目录。")
			}
			ui.Text(c, note).FontSize(11).Color(pal.muted).MarginSides(6, 0, 4, 0).Ellipsis()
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
				kindChoice := ui.Select(c, &wechatState.messageKind, wechatState.messageKinds, state.wechatMessageKindChoice).
					Label(state.wechatText2("Type", "类型")).Width(112).Height(28).Shrink(0)
				if kindChoice.Changed() {
					state.rebuildWeChatMessageRows()
				}
				state.declareWeChatChip(c, hitWeChatOnlySelf, state.wechatText2("Only me", "只看我"), wechatState.messageOnlySelf)
				ui.TextField(c, &wechatState.messageQuery, state.wechatText2("Search messages", "搜索消息"), state.wechatText2("Text, voice transcript, sender", "正文、语音转写、发送者"), ui.WithID(hitWeChatMessageSearch)).
					Icon(lucideIcons[iconSearch]).Height(28).Width(260).Shrink(0)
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
	row.Element.Height(56).FillWidth().PadSides(6, 4, 6, 4).Radius(4).Background(background).
		HitWith(row.ID, session.Name, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: selected}).Children(func() {
		ui.Column(row.C).Grow(1).MinWidth(0).PadSides(3, 8, 3, 10).Children(func() {
			ui.Row(row.C).Height(19).Gap(6).Items(ui.Center).Children(func() {
				ui.Text(row.C, session.Name).FontSize(12).Weight(gfx.WeightSemibold).Color(pal.text).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(row.C, wechatShortTime(session.LastTS)).FontSize(9).Color(pal.faint).Shrink(0)
			})
			ui.Row(row.C).Height(16).Gap(6).Items(ui.Center).Children(func() {
				ui.Text(row.C, state.wechatSessionKind(session)).FontSize(9).Color(pal.muted).Ellipsis()
				ui.Text(row.C, fmt.Sprintf("%d", session.MessageCount)).FontSize(9).Color(pal.faint).Shrink(0)
			})
		})
		state.declareWeChatRowDivider(row.C, selected, 14, 12)
	})
}

// declareWeChatRowDivider separates a list row from the one under it. Unselected
// rows carry a hairline inset from both ends: enough to stop a long run of rows
// from reading as one block, light enough not to compete with the text. The
// selected row keeps the accent bar instead, because its own background already
// sets it apart and a divider under it would cut the highlight in half.
func (state *State) declareWeChatRowDivider(c ui.C, selected bool, left, right float32) {
	pal := state.pal
	if selected {
		ui.Slot(c).Absolute().Left(0).Top(9).Bottom(9).Width(2).Radius(1).Background(pal.accent)
		return
	}
	ui.Slot(c).Absolute().Left(left).Right(right).Bottom(0).Height(1).Background(pal.line)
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
	dayLabel := ""
	if row.Index == 0 || len(wechatState.messageRows) == 0 {
		dayLabel = wechatMessageDay(message.TS)
	} else {
		previous := wechatState.messages[wechatState.selectedSession][wechatState.messageRows[row.Index-1]]
		if wechatMessageDay(previous.TS) != wechatMessageDay(message.TS) {
			dayLabel = wechatMessageDay(message.TS)
		}
	}
	if message.Kind == "sys" {
		row.Element.PadSides(8, 12, 8, 12).FillWidth().Children(func() {
			state.declareWeChatDayLabel(row.C, dayLabel)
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
		state.declareWeChatDayLabel(row.C, dayLabel)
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

func wechatMessageDay(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).Local().Format("2006-01-02")
}

func (state *State) declareWeChatDayLabel(c ui.C, label string) {
	if label == "" {
		return
	}
	ui.Row(c).Height(24).FillWidth().Items(ui.Center).Justify(ui.Center).MarginSides(0, 0, 6, 0).Children(func() {
		ui.Text(c, label).FontSize(9).Color(state.pal.faint)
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

func (state *State) wechatMessageKindChoice(value string) string {
	if value == "all" || value == "" {
		return state.wechatText2("All types", "全部类型")
	}
	return wechatMessageKind(state, wechat.Message{Kind: value})
}

func weChatArticleSourceValues() []string {
	values := make([]string, 0, len(weChatArticleSources))
	for _, source := range weChatArticleSources {
		values = append(values, source.value)
	}
	return values
}

func (state *State) wechatArticleSourceChoice(value string) string {
	if value == "all" || value == "" {
		return state.wechatText2("All sources", "全部来源")
	}
	return value
}

func (state *State) wechatArticleTagChoice(value string) string {
	if value == "all" || value == "" {
		return state.wechatText2("All tags", "全部标签")
	}
	return value
}

func (state *State) wechatArticleMonthChoice(value string) string {
	if value == "all" || value == "" {
		return state.wechatText2("All months", "全部月份")
	}
	return value
}

func (state *State) wechatArticleAccountChoice(value string) string {
	if value == "all" || value == "" {
		return state.wechatText2("All accounts", "全部公众号")
	}
	return value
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
			Icon(lucideIcons[iconSearch]).Height(28).Width(260).Shrink(0)
		sourceChoice := ui.Select(c, &wechatState.articleSource, weChatArticleSourceValues(), state.wechatArticleSourceChoice).
			Label(state.wechatText2("Source", "来源")).Width(110).Height(28).Shrink(0)
		if sourceChoice.Changed() {
			state.rebuildWeChatArticleRows()
		}
		monthChoice := ui.Select(c, &wechatState.articleMonth, wechatState.articleMonths, state.wechatArticleMonthChoice).
			Label(state.wechatText2("Month", "月份")).Width(112).Height(28).Shrink(0)
		if monthChoice.Changed() {
			state.rebuildWeChatArticleRows()
		}
		accountChoice := ui.Select(c, &wechatState.articleAccount, wechatState.articleAccounts, state.wechatArticleAccountChoice).
			Label(state.wechatText2("Account", "公众号")).Width(136).Height(28).Shrink(0)
		if accountChoice.Changed() {
			state.rebuildWeChatArticleRows()
		}
		tagChoice := ui.Select(c, &wechatState.articleTag, wechatState.articleTags, state.wechatArticleTagChoice).
			Label(state.wechatText2("Tag", "标签")).Width(126).Height(28).Shrink(0)
		if tagChoice.Changed() {
			state.rebuildWeChatArticleRows()
		}
		state.declareWeChatChip(c, hitWeChatArticleStar, state.wechatText2("Important", "重点"), wechatState.articleStarredOnly)
		ui.Slot(c).Grow(1).MinWidth(4)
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
	row.Element.Height(52).FillWidth().PadSides(6, 12, 6, 12).Radius(4).Background(background).
		HitWith(row.ID, article.Title, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: article.ID == wechatState.selectedArticle}).Children(func() {
		ui.Column(row.C).Grow(1).MinWidth(0).Children(func() {
			ui.Text(row.C, article.Title).FontSize(12).Weight(gfx.WeightMedium).Color(pal.text).Height(20).Ellipsis()
			account := article.Account
			if account == "" {
				account = state.wechatText2("Unknown account", "未知公众号")
			}
			ui.Text(row.C, account).FontSize(10).Color(pal.muted).Height(17).Ellipsis()
		})
		if article.Starred {
			ui.Text(row.C, state.wechatText2("Important", "重点")).FontSize(9).Weight(gfx.WeightMedium).
				Color(pal.accent).Width(34).Shrink(0).Ellipsis()
		}
		ui.Text(row.C, article.Source).FontSize(9).Color(pal.muted).Width(80).Shrink(0).Ellipsis()
		ui.Text(row.C, article.DisplayTime).FontSize(9).Color(pal.faint).Width(104).Shrink(0).Ellipsis()
		state.declareWeChatRowDivider(row.C, article.ID == wechatState.selectedArticle, 12, 12)
	})
}

func (state *State) declareWeChatArticlePreview(c ui.C, article wechat.Article) {
	wechatState := &state.wechat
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
			ui.Row(c).Height(34).Gap(8).MarginSides(14, 8, 8, 14).Items(ui.Center).Children(func() {
				starLabel := state.wechatText2("Mark important", "标为重点")
				if article.Starred {
					starLabel = state.wechatText2("Remove important mark", "取消重点")
				}
				starWidth := toolbarButtonWidth(c.Canvas(), starLabel, false)
				state.declareButtonSized(c, hitWeChatStarToggle, starLabel, iconStar, false, false, true, toolbarFont, false).
					Size(starWidth, 28)
				ui.Text(c, state.wechatText2("Tags", "标签")).FontSize(10).Color(pal.muted).Shrink(0)
				for index, name := range article.Tags {
					state.declareWeChatChip(c, hitWeChatArticleTagRemove.At(index), name+" · "+state.wechatText2("remove", "移除"), false)
				}
			})
			ui.Row(c).Height(34).Gap(8).MarginSides(0, 14, 8, 14).Items(ui.Center).Children(func() {
				ui.TextField(c, &wechatState.tagInput, state.wechatText2("Add tag", "添加标签"), state.wechatText2("Tag name", "标签名"), ui.WithID(hitWeChatTagField)).
					Height(28).Grow(1).MinWidth(0)
				addLabel := state.wechatText2("Add", "添加")
				addWidth := toolbarButtonWidth(c.Canvas(), addLabel, false)
				state.declareButtonSized(c, hitWeChatAddTag, addLabel, iconPlus, false, false, true, toolbarFont, false).
					Size(addWidth, 28)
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

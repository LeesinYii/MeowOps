package workbench

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"motty/internal/accountvault"
)

const (
	accountListWidth = float32(300)
	accountRowHeight = float32(64)
	accountFieldH    = float32(38)
)

func (state *State) declareAccountsWorkspace(c ui.C) {
	state.ensureAccountsLoaded()
	view := &state.accounts
	pal := state.pal
	if view.focusUnlock {
		c.Canvas().RequestFocusOnce(hitAccountMaster)
		view.focusUnlock = false
	}
	if !state.accountsUnlocked() {
		state.declareAccountLock(c)
		return
	}
	if view.focusEdit {
		c.Canvas().RequestFocusOnce(hitAccountEditTitle)
		view.focusEdit = false
	}
	ui.Column(c).Fill().Background(pal.workspace).Children(func() {
		state.declareAccountToolbar(c)
		ui.Row(c).Grow(1).FillWidth().Children(func() {
			state.declareAccountList(c)
			ui.Slot(c).Width(1).FillHeight().Background(pal.line)
			state.declareAccountDetail(c)
		})
		if view.status != "" {
			ui.Row(c).Height(28).FillWidth().PadSides(18, 18, 0, 12).Items(ui.Center).Children(func() {
				ui.Text(c, view.status).FontSize(state.theme.Metrics.FontSizeS).
					Color(state.toneColor(view.tone)).Ellipsis()
			})
		}
	})
}

func (state *State) declareAccountToolbar(c ui.C) {
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Row(c).Height(64).FillWidth().PadSides(20, 18, 0, 12).Gap(10).Items(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			ui.Text(c, state.accountsText("Accounts", "账号管理")).FontSize(metrics.FontSizeL).
				Weight(gfx.WeightSemibold).Color(pal.text)
			ui.Text(c, state.accountSubtitle()).FontSize(metrics.FontSizeS).Color(pal.muted).Ellipsis()
		})
		ui.TextField(c, state.accountSearchField(), state.accountsText("Search", "搜索"),
			state.accountsText("Search name, user or site", "搜索名称、用户名或网站"),
			ui.WithID(hitAccountSearch)).Icon(lucideIcons[iconSearch]).Height(accountFieldH).
			Width(260).Shrink(1)
		ui.Button(c, state.accountsText("New account", "新建账号")).Icon(lucideIcons[iconPlus]).Small().
			Shrink(0).Hit(hitAccountAdd, state.accountsText("Add a local account", "添加一个本地账号"))
		state.declareIconButton(c, hitAccountLock, iconLock,
			state.accountsText("Lock now", "立即锁定"), false, iconButtonQuiet).Size(36, 36).Shrink(0)
	})
}

func (state *State) accountSubtitle() string {
	view := &state.accounts
	if view.missing {
		return state.accountsText("Set a master password. Everything stays on this computer.",
			"设置独立主密码，所有内容只保存在这台电脑。")
	}
	count := len(view.rows)
	if count == 0 {
		return state.accountsText("A local encrypted password vault.", "本地加密密码库。")
	}
	return state.accountsText(
		fmt.Sprintf("%d accounts · encrypted here · locks after %d min", count, int(accountsAutoLock.Minutes())),
		fmt.Sprintf("%d 个账号 · 仅本机加密 · %d 分钟自动锁定", count, int(accountsAutoLock.Minutes())))
}

func (state *State) declareAccountLock(c ui.C) {
	view := &state.accounts
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).Fill().Background(pal.workspace).Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Column(c).Width(440).Pad(28).Gap(12).Background(pal.surface).Border(1, pal.line).
			Radius(radius.popup).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
				ui.Row(c).Size(44, 44).Radius(22).Background(pal.surfaceHot).Items(ui.Center).Children(func() {
					ui.Icon(c, lucideIcons[iconKey]).Size(20, 20).Color(pal.accent)
				})
				ui.Column(c).Grow(1).MarginSides(12, 0, 0, 0).Children(func() {
					if view.missing {
						ui.Text(c, state.accountsText("Create the account vault", "创建账号保险箱")).
							FontSize(metrics.FontSizeM).Weight(gfx.WeightSemibold).Color(pal.text)
						ui.Text(c, state.accountsText("One password for every saved login", "用一个主密码保护所有账号")).
							FontSize(metrics.FontSizeS).Color(pal.muted)
					} else {
						ui.Text(c, state.accountsText("Account vault is locked", "账号保险箱已锁定")).
							FontSize(metrics.FontSizeM).Weight(gfx.WeightSemibold).Color(pal.text)
						ui.Text(c, state.accountsText("Enter the master password to open it", "输入主密码后查看账号")).
							FontSize(metrics.FontSizeS).Color(pal.muted)
					}
				})
			})
			ui.Slot(c).Height(1).FillWidth().Background(pal.line).MarginSides(0, 0, 10, 6)
			placeholder := state.accountsText("At least 10 characters", "至少 10 个字符")
			if !view.missing {
				placeholder = state.accountsText("Master password", "输入主密码")
			}
			ui.Text(c, state.accountsText("Master password", "主密码")).FontSize(metrics.FontSizeS).
				Color(pal.muted)
			ui.TextField(c, state.accountField(), state.accountsText("Master password", "主密码"),
				placeholder,
				ui.WithID(hitAccountMaster)).Secure().Height(accountFieldH).FillWidth().
				OnKey(state.accountsUnlockKey)
			if view.missing {
				ui.Text(c, state.accountsText("Confirm master password", "确认主密码")).
					FontSize(metrics.FontSizeS).Color(pal.muted)
				ui.TextField(c, state.accountConfirmField(), state.accountsText("Confirm", "确认主密码"),
					state.accountsText("Type it again", "再输入一次"),
					ui.WithID(hitAccountConfirm)).Secure().Height(accountFieldH).FillWidth().
					OnKey(state.accountsUnlockKey)
			}
			if view.unlockError != "" {
				ui.Wrap(c, view.unlockError).MaxWidth(380).FontSize(metrics.FontSizeS).
					Color(pal.danger).LineHeight(18)
			}
			if view.missing {
				ui.Button(c, state.accountsText("Create vault", "创建保险箱")).Small().Height(36).
					FillWidth().Hit(hitAccountCreate, state.accountsText("Create the local vault", "创建本地保险箱"))
				ui.Wrap(c, state.accountsText(
					"This password is not recoverable. If you forget it, the file cannot be opened.",
					"这个密码无法找回。忘记后，文件无法解密。")).MaxWidth(380).
					FontSize(metrics.FontSizeS).Color(pal.faint).LineHeight(17)
			} else {
				ui.Button(c, state.accountsText("Unlock", "解锁")).Small().Height(36).FillWidth().
					Hit(hitAccountUnlock, state.accountsText("Unlock with the master password", "用主密码解锁"))
				ui.Text(c, state.accountsText("Only this computer holds the encrypted file.", "加密文件只在这台电脑上。")).
					FontSize(metrics.FontSizeS).Color(pal.faint)
			}
		})
	})
}

func (state *State) declareAccountList(c ui.C) {
	view := &state.accounts
	pal := state.pal
	metrics := state.theme.Metrics
	rows := state.visibleAccounts()
	ui.Column(c).Width(accountListWidth).FillHeight().Children(func() {
		ui.Row(c).Height(44).FillWidth().PadSides(16, 12, 0, 10).Items(ui.Center).Children(func() {
			ui.Text(c, state.accountsText("All accounts", "全部账号")).FontSize(metrics.FontSizeS).
				Weight(gfx.WeightMedium).Color(pal.muted).Grow(1)
			ui.Text(c, strconv.Itoa(len(rows))).FontSize(metrics.FontSizeS).Color(pal.faint)
		})
		ui.Slot(c).Height(1).FillWidth().Background(pal.line)
		scroll := ui.Scroll(c).Grow(1).FillWidth().Shrink(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().PadSides(8, 8, 0, 10).Gap(2).Children(func() {
				if len(rows) == 0 {
					empty := state.accountsText("No account matches this search.", "没有匹配的账号。")
					if view.query.String() == "" {
						empty = state.accountsText("No accounts yet. Add the first one.", "还没有账号，先添加一个。")
					}
					ui.Wrap(c, empty).MaxWidth(accountListWidth-32).FontSize(metrics.FontSizeS).
						Color(pal.faint).LineHeight(19).MarginSides(10, 0, 14, 10)
					ui.Button(c, state.accountsText("New account", "新建账号")).Small().Ghost().
						Hit(hitAccountAdd, state.accountsText("Add a local account", "添加一个本地账号")).MarginSides(8, 0, 0, 8)
					return
				}
				for index, entry := range rows {
					state.declareAccountRow(c, index, entry)
				}
			})
		})
	})
}

func accounTitleInitial(title string) string {
	runes := []rune(strings.TrimSpace(title))
	if len(runes) == 0 {
		return "?"
	}
	return strings.ToUpper(string(runes[0]))
}

func (state *State) declareAccountRow(c ui.C, index int, entry accountvault.Entry) {
	pal := state.pal
	metrics := state.theme.Metrics
	selected := entry.ID == state.accounts.selected
	background := gfx.Color{}
	if selected {
		background = pal.surfaceSoft
	}
	ui.Row(c).Height(accountRowHeight).FillWidth().Background(background).
		Hit(hitAccountRow.At(index), entry.Title).Children(func() {
		if selected {
			ui.Row(c).Width(3).FillHeight().Background(pal.accent).Shrink(0).Children(func() {})
		} else {
			ui.Slot(c).Width(3).FillHeight()
		}
		ui.Row(c).Size(34, 34).Radius(17).Background(pal.surfaceHot).Items(ui.Center).
			MarginSides(9, 0, 0, 0).Shrink(0).Children(func() {
			ui.Text(c, accounTitleInitial(entry.Title)).FontSize(13).Weight(gfx.WeightSemibold).Color(pal.text)
		})
		ui.Column(c).Grow(1).Gap(2).Clip().Children(func() {
			weight := gfx.WeightMedium
			if selected {
				weight = gfx.WeightSemibold
			}
			ui.Text(c, entry.Title).FontSize(metrics.FontSizeM).Weight(weight).
				Color(pal.text).Ellipsis()
			label := entry.Username
			if label == "" {
				label = state.accountsText("No username", "未填用户名")
			}
			userColor := pal.faint
			if selected {
				userColor = pal.muted
			}
			ui.Text(c, label).FontSize(metrics.FontSizeS).Color(userColor).Ellipsis()
		})
		chevron := pal.faint
		if selected {
			chevron = pal.muted
		}
		ui.Icon(c, lucideIcons[iconChevronRight]).Size(13, 13).Color(chevron).Shrink(0).
			MarginSides(0, 8, 0, 0)
	})
}

func (state *State) declareAccountDetail(c ui.C) {
	view := &state.accounts
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).Grow(1).FillHeight().Children(func() {
		scroll := ui.Scroll(c).Grow(1).FillWidth().Shrink(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Pad(22).Gap(14).Children(func() {
				if view.editing {
					state.declareAccountEditor(c)
					return
				}
				entry := state.selectedAccount()
				if entry.ID == 0 {
					ui.Column(c).FillWidth().Height(360).Items(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
						ui.Icon(c, lucideIcons[iconKey]).Size(30, 30).Color(pal.faint)
						ui.Text(c, state.accountsText("Choose an account", "选择一个账号")).FontSize(metrics.FontSizeM).
							Weight(gfx.WeightMedium).Color(pal.text)
						ui.Text(c, state.accountsText("Its details appear here without a second unlock.",
							"账号详情会显示在这里，不需要再次解锁。")).FontSize(metrics.FontSizeS).Color(pal.faint)
					})
					return
				}
				state.declareAccountDetailHeader(c, entry)
				state.declareAccountPasswordCard(c, entry)
				state.declareAccountInfo(c, entry)
			})
		})
	})
}

func (state *State) declareAccountDetailHeader(c ui.C, entry accountvault.Entry) {
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Row(c).FillWidth().Gap(12).Items(ui.Center).Children(func() {
		ui.Row(c).Size(46, 46).Radius(23).Background(pal.surfaceHot).Items(ui.Center).Shrink(0).
			Children(func() {
				ui.Text(c, accounTitleInitial(entry.Title)).FontSize(16).Weight(gfx.WeightSemibold).
					Color(pal.accent)
			})
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, entry.Title).FontSize(metrics.FontSizeL).Weight(gfx.WeightSemibold).
				Color(pal.text).Ellipsis()
			if entry.URL != "" {
				ui.Text(c, entry.URL).FontSize(metrics.FontSizeS).Color(pal.info).Ellipsis().
					Hit(hitAccountOpenSite, state.accountsText("Open this site", "打开这个网站"))
			} else {
				ui.Text(c, state.accountsText("Local account", "本地账号")).FontSize(metrics.FontSizeS).Color(pal.faint)
			}
		})
		ui.Row(c).Height(24).PadSides(9, 9, 0, 0).Radius(12).Background(pal.surfaceHot).
			Items(ui.Center).Shrink(0).Children(func() {
			ui.Icon(c, lucideIcons[iconLock]).Size(11, 11).Color(pal.success)
			ui.Text(c, state.accountsText("On this device", "仅本机")).FontSize(10).Color(pal.muted).
				MarginSides(4, 0, 0, 0)
		})
		state.declareIconButton(c, hitAccountEdit, iconPencil,
			state.accountsText("Edit account", "编辑账号"), false, iconButtonQuiet).Size(32, 32).Shrink(0)
		armed := state.accounts.deleteArm
		hint := state.accountsText("Delete account", "删除账号")
		if armed {
			hint = state.accountsText("Press again to delete", "再按一次确认删除")
		}
		state.declareIconButton(c, hitAccountDelete, iconTrash, hint, armed, iconButtonQuiet).
			Size(32, 32).Shrink(0)
	})
}

func (state *State) declareAccountPasswordCard(c ui.C, entry accountvault.Entry) {
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).FillWidth().Pad(16).Gap(8).Background(pal.surface).Border(1, pal.line).
		Radius(radius.popup).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text(c, state.accountsText("Password", "密码")).FontSize(metrics.FontSizeS).
				Weight(gfx.WeightMedium).Color(pal.muted).Grow(1)
			icon, hint := iconEye, state.accountsText("Reveal password", "查看密码")
			if state.accounts.reveal {
				icon, hint = iconEyeOff, state.accountsText("Hide password", "隐藏密码")
			}
			state.declareIconButton(c, hitAccountReveal, icon, hint, state.accounts.reveal, iconButtonQuiet).
				Size(30, 30).Shrink(0)
			state.declareIconButton(c, hitAccountCopyPass, iconCopy,
				state.accountsText("Copy password", "复制密码"), false, iconButtonQuiet).Size(30, 30).Shrink(0)
		})
		value := state.accountsText("No password saved.", "没有保存密码。")
		if entry.Password != "" {
			value = "••••••••••••"
			if state.accounts.reveal {
				value = entry.Password
			}
		}
		valueColor := pal.muted
		if state.accounts.reveal {
			valueColor = pal.text
		}
		ui.Text(c, value).FontSize(18).Weight(gfx.WeightMedium).
			Color(valueColor).Ellipsis()
		ui.Text(c, state.accountsText("Copied values clear from the clipboard automatically.",
			"复制的密码会自动从剪贴板清除。")).FontSize(10).Color(pal.faint)
	})
}

func (state *State) declareAccountInfo(c ui.C, entry accountvault.Entry) {
	pal := state.pal
	metrics := state.theme.Metrics
	ui.Column(c).FillWidth().Pad(16).Gap(10).Background(pal.surface).Border(1, pal.line).
		Radius(radius.popup).Children(func() {
		state.accountInfoHeading(c, state.accountsText("Account", "账号信息"))
		state.accountInfoRow(c, state.accountsText("Username", "用户名"), entry.Username, hitAccountCopyUser)
		state.accountInfoRow(c, state.accountsText("Website", "网站"), entry.URL, hitAccountOpenSite)
		if entry.Notes != "" {
			ui.Slot(c).Height(1).FillWidth().Background(pal.line).MarginSides(0, 0, 4, 0)
			state.accountInfoHeading(c, state.accountsText("Notes", "备注"))
			ui.Wrap(c, entry.Notes).MaxWidth(620).FontSize(metrics.FontSizeS).Color(pal.text).LineHeight(20)
		}
		ui.Slot(c).Height(1).FillWidth().Background(pal.line).MarginSides(0, 0, 4, 0)
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			state.accountInfoHeading(c, state.accountsText("Security", "安全"))
			ui.Spacer(c).Grow(1)
			ui.Text(c, state.accountsText("Argon2id + AES-GCM · local file only",
				"Argon2id + AES-GCM · 只写本地文件")).FontSize(10).Color(pal.faint).Shrink(1).Ellipsis()
		})
		ui.Wrap(c, state.accountsText(
			"The master password is never written down or sent anywhere. Closing the window, locking, or ten idle minutes drops the key and every password from memory.",
			"主密码不写入文件，也不会上传。关闭窗口、手动锁定或十分钟无操作后，密钥和明文密码都会从内存清空。")).
			MaxWidth(620).FontSize(11).Color(pal.muted).LineHeight(17)
	})
}

func (state *State) accountInfoHeading(c ui.C, label string) {
	ui.Text(c, label).FontSize(state.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).
		Color(state.pal.muted)
}

func (state *State) accountFieldLabel(c ui.C, label string) {
	ui.Text(c, label).FontSize(state.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).
		Color(state.pal.muted)
}

func (state *State) accountInfoRow(c ui.C, label, value string, action gfx.ID) {
	pal := state.pal
	metrics := state.theme.Metrics
	if value == "" {
		value = "—"
	}
	ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, label).Width(64).FontSize(metrics.FontSizeS).Color(pal.faint).Shrink(0)
		ui.Text(c, value).Grow(1).FontSize(metrics.FontSizeS).Color(pal.text).Ellipsis()
		if action == hitAccountCopyUser || action == hitAccountOpenSite {
			icon := iconCopy
			hint := state.accountsText("Copy", "复制")
			if action == hitAccountOpenSite {
				icon, hint = iconGlobe, state.accountsText("Open", "打开")
			}
			state.declareIconButton(c, action, icon, hint, false, iconButtonQuiet).Size(28, 28).Shrink(0)
		}
	})
}

func (state *State) declareAccountEditor(c ui.C) {
	view := &state.accounts
	pal := state.pal
	metrics := state.theme.Metrics
	title := state.accountsText("Edit account", "编辑账号")
	if view.editID == 0 {
		title = state.accountsText("New account", "新建账号")
	}
	ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			ui.Text(c, title).FontSize(metrics.FontSizeL).Weight(gfx.WeightSemibold).Color(pal.text)
			ui.Text(c, state.accountsText("Saved encrypted on this computer.", "只在本机加密保存。")).
				FontSize(metrics.FontSizeS).Color(pal.faint)
		})
		ui.Button(c, state.accountsText("Cancel", "取消")).Small().Ghost().Shrink(0).
			Hit(hitAccountCancel, state.accountsText("Discard changes", "放弃修改"))
		ui.Button(c, state.accountsText("Save", "保存")).Small().Shrink(0).
			Hit(hitAccountSave, state.accountsText("Encrypt and save", "加密并保存"))
	})
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		state.accountFieldLabel(c, state.accountsText("Name", "名称"))
		ui.TextField(c, state.accountEditField(), state.accountsText("Name", "名称"),
			state.accountsText("For example GitHub", "例如 GitHub"),
			ui.WithID(hitAccountEditTitle)).Height(accountFieldH).FillWidth()
		state.accountFieldLabel(c, state.accountsText("Username", "用户名"))
		ui.TextField(c, state.accountEditUserField(), state.accountsText("Username", "用户名"),
			state.accountsText("Email or login name", "邮箱或登录名"),
			ui.WithID(hitAccountEditUser)).Height(accountFieldH).FillWidth()
		state.accountFieldLabel(c, state.accountsText("Password", "密码"))
		ui.TextField(c, state.accountEditSecretField(), state.accountsText("Password", "密码"),
			state.accountsText("Leave empty if this login has none", "没有密码可以留空"),
			ui.WithID(hitAccountEditSecret)).Secure().Height(accountFieldH).FillWidth()
		state.accountFieldLabel(c, state.accountsText("Website", "网站"))
		ui.TextField(c, state.accountEditURLField(), state.accountsText("Website", "网站"),
			"https://…", ui.WithID(hitAccountEditURL)).Height(accountFieldH).FillWidth()
		state.accountFieldLabel(c, state.accountsText("Notes", "备注"))
		ui.TextArea(c, state.accountEditNotesField(), state.accountsText("Notes", "备注"),
			state.accountsText("Recovery codes, security questions, anything useful", "恢复码、安全问题等"),
			ui.WithID(hitAccountEditNotes)).Height(110).FillWidth()
	})
	ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(c, state.accountsText("The master password is not stored with the accounts.",
			"主密码不会和账号内容一起保存。")).FontSize(10).Color(pal.faint).Grow(1)
	})
}

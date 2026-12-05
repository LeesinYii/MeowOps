package workbench

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"motty/internal/accountvault"
	"motty/internal/i18n"
)

// accountsPageState is the local account manager. The sealed file is opened
// only after the reader types its master password; rows are a copy of what is
// in memory so a repaint never decrypts or touches the disk.
type accountsPageState struct {
	vault   *accountvault.Vault
	checked bool
	missing bool
	loadErr string
	rows    []accountvault.Entry

	unlockPassword text.Editor
	unlockConfirm  text.Editor
	unlockBox      ui.Field
	confirmBox     ui.Field
	unlockBound    bool
	unlockReveal   bool
	unlockError    string
	focusUnlock    bool

	query       text.Editor
	searchBox   ui.Field
	searchBound bool

	selected  int64
	reveal    bool
	deleteArm bool

	editing       bool
	editID        int64
	editTitle     text.Editor
	editUser      text.Editor
	editSecret    text.Editor
	editURL       text.Editor
	editNotes     text.Editor
	editBound     bool
	editTitleBox  ui.Field
	editUserBox   ui.Field
	editSecretBox ui.Field
	editURLBox    ui.Field
	editNotesBox  ui.Field
	editReveal    bool
	focusEdit     bool

	status string
	tone   wikiTone

	lockStop   func()
	lockSerial uint64
}

// accountsAutoLock is how long the plaintext stays open without a page action.
// It is deliberately short: a password manager left open on a shared desktop
// is the same as a written note.
const accountsAutoLock = 10 * time.Minute

func (state *State) accountsText(english, chinese string) string {
	switch state.language {
	case i18n.Chinese, i18n.TraditionalChinese:
		return chinese
	}
	return english
}

func (state *State) accountsFolder() string {
	return filepath.Join(filepath.Dir(state.options.StatePath), "accounts")
}

func (state *State) accountsVaultPath() string {
	return filepath.Join(state.accountsFolder(), "accounts.vault")
}

func (state *State) setAccountStatus(message string, tone wikiTone) {
	state.accounts.status, state.accounts.tone = message, tone
}

// ensureAccountsLoaded checks for the file once. A missing file shows the
// setup card; an existing file shows the lock card, never an automatic unlock.
func (state *State) ensureAccountsLoaded() {
	view := &state.accounts
	if view.checked {
		return
	}
	view.checked = true
	view.missing = !accountvault.Exists(state.accountsVaultPath())
	view.focusUnlock = true
}

func (state *State) accountsUnlocked() bool {
	return state.accounts.vault != nil && state.accounts.vault.Unlocked()
}

// reloadAccounts copies the unlocked library into rows and keeps the selection
// on an account that still exists.
func (state *State) reloadAccounts() {
	view := &state.accounts
	if !state.accountsUnlocked() {
		view.rows = nil
		view.selected, view.reveal, view.deleteArm = 0, false, false
		return
	}
	view.rows = view.vault.Entries()
	if view.selected != 0 && view.accountByID(view.selected).ID == 0 {
		view.selected = 0
	}
	if view.selected == 0 && len(state.visibleAccounts()) > 0 {
		view.selected = state.visibleAccounts()[0].ID
	}
	view.reveal, view.deleteArm = false, false
}

func (view *accountsPageState) accountByID(id int64) accountvault.Entry {
	for _, entry := range view.rows {
		if entry.ID == id {
			return entry
		}
	}
	return accountvault.Entry{}
}

func (state *State) selectedAccount() accountvault.Entry {
	return state.accounts.accountByID(state.accounts.selected)
}

// visibleAccounts applies the search box. Passwords are deliberately not
// searched: a query typed in the open would otherwise reveal matches.
func (state *State) visibleAccounts() []accountvault.Entry {
	view := &state.accounts
	query := strings.ToLower(strings.TrimSpace(view.query.String()))
	if query == "" {
		return view.rows
	}
	result := make([]accountvault.Entry, 0, len(view.rows))
	for _, entry := range view.rows {
		haystack := strings.ToLower(entry.Title + "\n" + entry.Username + "\n" + entry.URL + "\n" + entry.Notes)
		if strings.Contains(haystack, query) {
			result = append(result, entry)
		}
	}
	return result
}

func (state *State) createAccountsVault() {
	view := &state.accounts
	password := view.unlockPassword.String()
	confirm := view.unlockConfirm.String()
	if len(password) < accountvault.MinPasswordLength {
		view.unlockError = state.accountsText(
			fmt.Sprintf("Use at least %d characters.", accountvault.MinPasswordLength),
			fmt.Sprintf("主密码至少需要 %d 个字符。", accountvault.MinPasswordLength))
		return
	}
	if password != confirm {
		view.unlockError = state.accountsText("The two passwords do not match.", "两次输入的主密码不一致。")
		return
	}
	vault, err := accountvault.Create(state.accountsVaultPath(), password)
	if err != nil {
		view.unlockError = err.Error()
		return
	}
	view.vault, view.missing, view.loadErr, view.unlockError = vault, false, "", ""
	view.unlockPassword, view.unlockConfirm = *text.NewEditor(""), *text.NewEditor("")
	view.reveal, view.editing, view.selected, view.status = false, false, 0, ""
	state.reloadAccounts()
	state.armAccountsAutoLock()
	state.setAccountStatus(state.accountsText("The vault is ready.", "保险箱已创建。"), wikiToneInfo)
}

func (state *State) unlockAccountsVault() {
	view := &state.accounts
	password := view.unlockPassword.String()
	if password == "" {
		view.unlockError = state.accountsText("Type the master password.", "请输入主密码。")
		return
	}
	vault, err := accountvault.Open(state.accountsVaultPath(), password)
	if err != nil {
		if errors.Is(err, accountvault.ErrWrongPassword) {
			view.unlockError = state.accountsText("That password does not open this vault.",
				"主密码不正确，或文件已被改动。")
		} else {
			view.unlockError = err.Error()
		}
		return
	}
	view.vault, view.loadErr, view.unlockError = vault, "", ""
	view.unlockPassword, view.unlockConfirm = *text.NewEditor(""), *text.NewEditor("")
	view.missing = false
	view.editing, view.reveal, view.selected = false, false, 0
	state.reloadAccounts()
	state.armAccountsAutoLock()
}

func (state *State) lockAccounts() {
	view := &state.accounts
	state.stopAccountsAutoLock()
	if view.vault != nil {
		view.vault.Lock()
	}
	view.rows = nil
	view.selected, view.reveal, view.deleteArm = 0, false, false
	view.editing, view.editID = false, 0
	state.clearAccountEdit()
	view.unlockPassword, view.unlockConfirm = *text.NewEditor(""), *text.NewEditor("")
	view.unlockError = ""
	view.status = ""
	view.focusUnlock = true
}

func (state *State) armAccountsAutoLock() {
	view := &state.accounts
	if state.options.PostAfter == nil || !state.accountsUnlocked() {
		return
	}
	state.stopAccountsAutoLock()
	view.lockSerial++
	serial := view.lockSerial
	view.lockStop = state.options.PostAfter(accountsAutoLock, func() {
		if state.accounts.lockSerial != serial || !state.accountsUnlocked() {
			return
		}
		state.lockAccounts()
		state.setAccountStatus(state.accountsText("Locked after inactivity.", "空闲时间过长，已自动锁定。"),
			wikiToneWarning)
	})
}

func (state *State) stopAccountsAutoLock() {
	view := &state.accounts
	view.lockSerial++
	if view.lockStop != nil {
		view.lockStop()
		view.lockStop = nil
	}
}

func (state *State) selectAccount(id int64) {
	view := &state.accounts
	view.selected, view.reveal, view.deleteArm = id, false, false
	view.editing, view.editID = false, 0
	state.clearAccountEdit()
}

func (state *State) openAccountEditor(id int64) {
	view := &state.accounts
	view.editID = id
	view.editReveal = false
	view.deleteArm = false
	entry := view.accountByID(id)
	view.editTitle = *text.NewEditor(entry.Title)
	view.editUser = *text.NewEditor(entry.Username)
	view.editSecret = *text.NewEditor(entry.Password)
	view.editURL = *text.NewEditor(entry.URL)
	view.editNotes = *text.NewEditor(entry.Notes)
	view.editing = true
	view.focusEdit = true
}

func (state *State) clearAccountEdit() {
	view := &state.accounts
	view.editTitle = *text.NewEditor("")
	view.editUser = *text.NewEditor("")
	view.editSecret = *text.NewEditor("")
	view.editURL = *text.NewEditor("")
	view.editNotes = *text.NewEditor("")
}

func (state *State) cancelAccountEditor() {
	state.accounts.editing = false
	state.accounts.editID = 0
	state.accounts.editReveal = false
	state.clearAccountEdit()
	state.setAccountStatus("", wikiToneQuiet)
}

func (state *State) saveAccountEditor() {
	view := &state.accounts
	if !state.accountsUnlocked() {
		return
	}
	input := accountvault.Input{
		Title:    view.editTitle.String(),
		Username: view.editUser.String(),
		Password: view.editSecret.String(),
		URL:      view.editURL.String(),
		Notes:    view.editNotes.String(),
	}
	var (
		entry accountvault.Entry
		err   error
	)
	if view.editID == 0 {
		entry, err = view.vault.Add(input)
	} else {
		entry, err = view.vault.Update(view.editID, input)
	}
	if err != nil {
		if errors.Is(err, accountvault.ErrInvalid) {
			state.setAccountStatus(state.accountsText("Give the account a name first.",
				"先给这个账号起个名称。"), wikiToneWarning)
			return
		}
		state.setAccountStatus(err.Error(), wikiToneDanger)
		return
	}
	view.selected = entry.ID
	view.editing, view.editID, view.editReveal = false, 0, false
	state.clearAccountEdit()
	state.reloadAccounts()
	state.armAccountsAutoLock()
	state.setAccountStatus(state.accountsText("Saved.", "已保存。"), wikiToneInfo)
}

func (state *State) deleteSelectedAccount() {
	view := &state.accounts
	if !state.accountsUnlocked() || view.selected == 0 {
		return
	}
	if !view.deleteArm {
		view.deleteArm = true
		state.setAccountStatus(state.accountsText("Press Delete again to remove this account.",
			"再按一次删除，确认移除这个账号。"), wikiToneWarning)
		return
	}
	if err := view.vault.Delete(view.selected); err != nil {
		state.setAccountStatus(err.Error(), wikiToneDanger)
		return
	}
	view.selected, view.deleteArm, view.reveal, view.editing = 0, false, false, false
	state.clearAccountEdit()
	state.reloadAccounts()
	state.armAccountsAutoLock()
	state.setAccountStatus(state.accountsText("Account removed.", "账号已删除。"), wikiToneInfo)
}

func (state *State) copyAccountField(value, label string, secret bool) {
	if value == "" {
		state.setAccountStatus(state.accountsText("That field is empty.", "这一项是空的。"), wikiToneWarning)
		return
	}
	if secret {
		state.copySecretClipboardText(label, value)
		return
	}
	if state.options.SetClipboardText == nil {
		return
	}
	if err := state.options.SetClipboardText(value); err != nil {
		state.setAccountStatus(err.Error(), wikiToneDanger)
		return
	}
	state.setAccountStatus(fmt.Sprintf(state.accountsText("Copied %s.", "已复制%s。"), label), wikiToneInfo)
}

func (state *State) openAccountSite() {
	entry := state.selectedAccount()
	if entry.URL == "" {
		return
	}
	parsed, err := url.Parse(entry.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		state.setAccountStatus(state.accountsText("This site address is not a web link.",
			"这个网址不是有效的网页链接。"), wikiToneDanger)
		return
	}
	if state.options.OpenURL == nil {
		return
	}
	if err := state.options.OpenURL(parsed.String()); err != nil {
		state.setAccountStatus(err.Error(), wikiToneDanger)
	}
}

func (state *State) clickAccounts(id gfx.ID) {
	state.ensureAccountsLoaded()
	if state.accountsUnlocked() {
		state.armAccountsAutoLock()
	}
	switch {
	case id == hitAccounts:
		state.setActiveSection(sectionAccounts)
	case id == hitAccountLock:
		state.lockAccounts()
	case id == hitAccountAdd:
		state.openAccountEditor(0)
	case id == hitAccountUnlock:
		state.unlockAccountsVault()
	case id == hitAccountCreate:
		state.createAccountsVault()
	case id == hitAccountEdit:
		if state.accounts.selected != 0 {
			state.openAccountEditor(state.accounts.selected)
		}
	case id == hitAccountSave:
		state.saveAccountEditor()
	case id == hitAccountCancel:
		state.cancelAccountEditor()
	case id == hitAccountDelete:
		state.deleteSelectedAccount()
	case id == hitAccountReveal:
		state.accounts.reveal = !state.accounts.reveal
	case id == hitAccountCopyUser:
		state.copyAccountField(state.selectedAccount().Username,
			state.accountsText("username", "用户名"), false)
	case id == hitAccountCopyPass:
		state.copyAccountField(state.selectedAccount().Password,
			state.accountsText("password", "密码"), true)
	case id == hitAccountOpenSite:
		state.openAccountSite()
	case id.Scope() == hitAccountRow:
		index := item(id)
		rows := state.visibleAccounts()
		if index >= 0 && index < len(rows) {
			state.selectAccount(rows[index].ID)
		}
	}
}

func (state *State) isAccountsHit(id gfx.ID) bool {
	switch id {
	case hitAccounts, hitAccountLock, hitAccountAdd, hitAccountUnlock, hitAccountCreate,
		hitAccountEdit, hitAccountSave, hitAccountCancel, hitAccountDelete, hitAccountReveal,
		hitAccountCopyUser, hitAccountCopyPass, hitAccountOpenSite:
		return true
	}
	return id.Scope() == hitAccountRow
}

// accountsUnlockKey submits the setup or unlock card from either password field.
func (state *State) accountsUnlockKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Repeat || event.Key != gfx.KeyEnter {
		return gfx.EventResult{}
	}
	if state.accounts.missing {
		state.createAccountsVault()
	} else {
		state.unlockAccountsVault()
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *State) accountField() *ui.Field {
	view := &state.accounts
	if !view.unlockBound {
		view.unlockBox.Bind(&view.unlockPassword)
		view.confirmBox.Bind(&view.unlockConfirm)
		view.unlockBound = true
	}
	return &view.unlockBox
}

func (state *State) accountConfirmField() *ui.Field {
	state.accountField()
	return &state.accounts.confirmBox
}

func (state *State) accountSearchField() *ui.Field {
	view := &state.accounts
	if !view.searchBound {
		view.searchBox.Bind(&view.query)
		view.searchBound = true
	}
	return &view.searchBox
}

func (state *State) accountEditField() *ui.Field {
	view := &state.accounts
	if !view.editBound {
		view.editTitleBox.Bind(&view.editTitle)
		view.editUserBox.Bind(&view.editUser)
		view.editSecretBox.Bind(&view.editSecret)
		view.editURLBox.Bind(&view.editURL)
		view.editNotesBox.Bind(&view.editNotes)
		view.editBound = true
	}
	return &view.editTitleBox
}

func (state *State) accountEditUserField() *ui.Field {
	state.accountEditField()
	return &state.accounts.editUserBox
}

func (state *State) accountEditSecretField() *ui.Field {
	state.accountEditField()
	return &state.accounts.editSecretBox
}

func (state *State) accountEditURLField() *ui.Field {
	state.accountEditField()
	return &state.accounts.editURLBox
}

func (state *State) accountEditNotesField() *ui.Field {
	state.accountEditField()
	return &state.accounts.editNotesBox
}

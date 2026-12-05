//go:build windows

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"motty/internal/accountvault"
	"motty/internal/i18n"
)

// TestAccountVaultFlow drives the local account manager through the states a
// real reader meets: an empty folder, setting the master password, adding an
// account, locking, a wrong password, and a right one.
func TestAccountVaultFlow(t *testing.T) {
	accountvault.UseCheapKDFForTests()
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.setActiveSection(sectionAccounts)
	if state.accountsVaultPath() == "" {
		t.Fatal("account vault path is empty")
	}
	state.ensureAccountsLoaded()
	if !state.accounts.missing {
		t.Fatal("a fresh state should offer to create the vault")
	}

	state.accounts.unlockPassword = *text.NewEditor("short")
	state.accounts.unlockConfirm = *text.NewEditor("short")
	state.createAccountsVault()
	if state.accounts.vault != nil {
		t.Fatal("a short master password created a vault")
	}
	if !strings.Contains(state.accounts.unlockError, "10") {
		t.Fatalf("short password error = %q, want the minimum length", state.accounts.unlockError)
	}

	const master = "correct horse battery"
	state.accounts.unlockPassword = *text.NewEditor(master)
	state.accounts.unlockConfirm = *text.NewEditor(master)
	state.createAccountsVault()
	if !state.accountsUnlocked() {
		t.Fatalf("vault did not unlock after creation: %q", state.accounts.unlockError)
	}

	state.openAccountEditor(0)
	state.accounts.editTitle = *text.NewEditor("GitHub")
	state.accounts.editUser = *text.NewEditor("donkey@example.com")
	state.accounts.editSecret = *text.NewEditor("S3cret-pass!")
	state.accounts.editURL = *text.NewEditor("https://github.com")
	state.accounts.editNotes = *text.NewEditor("恢复码放在抽屉里")
	state.saveAccountEditor()
	if state.accounts.selected == 0 {
		t.Fatalf("saving did not select the account: %q", state.accounts.status)
	}
	if got := state.selectedAccount(); got.Title != "GitHub" || got.Username != "donkey@example.com" {
		t.Fatalf("saved account = %+v", got)
	}

	raw, err := os.ReadFile(state.accountsVaultPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"GitHub", "donkey@example.com", "S3cret-pass!"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("the vault file holds %q in plain text", secret)
		}
	}

	state.openAccountEditor(state.accounts.selected)
	state.accounts.editSecret = *text.NewEditor("still-in-the-editor")
	state.lockAccounts()
	if state.accountsUnlocked() || len(state.accounts.rows) != 0 {
		t.Fatal("locking left accounts in memory")
	}
	if state.accounts.editSecret.String() != "" || state.accounts.editUser.String() != "" {
		t.Fatal("locking left the account editor's plaintext in memory")
	}
	state.accounts.unlockPassword = *text.NewEditor("wrong password")
	state.unlockAccountsVault()
	if state.accountsUnlocked() {
		t.Fatal("a wrong master password unlocked the vault")
	}
	if !strings.Contains(state.accounts.unlockError, "不正确") {
		t.Fatalf("wrong password error = %q", state.accounts.unlockError)
	}

	state.accounts.unlockPassword = *text.NewEditor(master)
	state.unlockAccountsVault()
	if !state.accountsUnlocked() || len(state.accounts.rows) != 1 {
		t.Fatalf("right password did not reopen the account: %q", state.accounts.unlockError)
	}
	if state.selectedAccount().Password != "S3cret-pass!" {
		t.Fatal("the reopened account lost its password")
	}
}

// TestAccountPageScreenshots renders the setup, lock, unlocked, reveal and edit
// states. It is opt-in because it writes PNGs.
//
//	MOTTY_ACCOUNT_SCREENSHOTS=/tmp/accounts go test ./internal/workbench -run TestAccountPageScreenshots
func TestAccountPageScreenshots(t *testing.T) {
	shots := os.Getenv("MOTTY_ACCOUNT_SCREENSHOTS")
	if shots == "" {
		t.Skip("set MOTTY_ACCOUNT_SCREENSHOTS to render the account page")
	}
	accountvault.UseCheapKDFForTests()
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.setActiveSection(sectionAccounts)
	state.ensureAccountsLoaded()

	if err := os.MkdirAll(shots, 0o755); err != nil {
		t.Fatal(err)
	}
	view, err := headless.Open(app.Config{
		Title: "Accounts", Width: 1280, Height: 820, Tree: Tree(), Paint: state.Paint,
		OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key,
	}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "accounts-setup.png")); err != nil {
		t.Fatal(err)
	}

	state.accounts.unlockPassword = *text.NewEditor("correct horse battery")
	state.accounts.unlockConfirm = *text.NewEditor("correct horse battery")
	state.createAccountsVault()
	const master = "correct horse battery"
	seedAccounts(t, state)
	state.lockAccounts()
	state.accounts.focusUnlock = true
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "accounts-lock.png")); err != nil {
		t.Fatal(err)
	}

	state.accounts.unlockPassword = *text.NewEditor(master)
	state.unlockAccountsVault()
	state.selectAccount(state.accounts.rows[0].ID)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "accounts-open.png")); err != nil {
		t.Fatal(err)
	}

	state.clickAccounts(hitAccountReveal)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "accounts-reveal.png")); err != nil {
		t.Fatal(err)
	}

	state.openAccountEditor(state.accounts.selected)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "accounts-edit.png")); err != nil {
		t.Fatal(err)
	}
	small, err := headless.Open(app.Config{
		Title: "Accounts", Width: 960, Height: 620, Tree: Tree(), Paint: state.Paint,
		OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key,
	}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer small.Close()
	if err := small.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := small.Screenshot(filepath.Join(shots, "accounts-small.png")); err != nil {
		t.Fatal(err)
	}
}

func seedAccounts(t *testing.T, state *State) {
	t.Helper()
	inputs := []accountvault.Input{
		{Title: "GitHub", Username: "donkey@example.com", Password: "S3cret-pass!",
			URL: "https://github.com", Notes: "恢复码在抽屉第二层。"},
		{Title: "Cloudflare", Username: "donkey", Password: "tunnel-of-9-lives",
			URL: "https://dash.cloudflare.com", Notes: "只用于 MeowOps 的域名。"},
		{Title: "PostgreSQL 生产", Username: "postgres", Password: "no-docker-here",
			URL: "", Notes: "本机 5432，trust 认证。"},
		{Title: "微博", Username: "喵特工", Password: "meow-meow-meow",
			URL: "https://weibo.com", Notes: ""},
	}
	for index, input := range inputs {
		if _, err := state.accounts.vault.Add(input); err != nil {
			t.Fatalf("seed account %d: %v", index, err)
		}
	}
	state.reloadAccounts()
	state.selectAccount(state.accounts.rows[0].ID)
}

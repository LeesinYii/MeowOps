//go:build wxhelper

package workbench

import (
	"testing"

	"github.com/vivaui/viva/text"
)

// The reader's own account is a local setting reached by a button on the
// assistant's toolbar. It must never come from a name compiled into the
// program: that would put a personal identifier in a public repository.
func TestTheReaderSetsTheirOwnAccount(t *testing.T) {
	state := newTestState(t, testOptions(t))

	state.Click(hitWeChatSelfAccount)
	if state.modal != modalForm {
		t.Fatal("the self-account button did not open a form")
	}
	fillForm(state, "wxid_reader")
	state.Click(hitFormSubmit)
	if state.modal != modalNone {
		t.Fatalf("the form refused the account: %q", state.form.dialogError)
	}
	if state.wechat.selfWXID != "wxid_reader" {
		t.Fatalf("self account = %q, want wxid_reader", state.wechat.selfWXID)
	}

	// It survives a restart through the same state file as every other setting.
	saved, _, err := loadState(state.options.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.WeChatSelfWXID != "wxid_reader" {
		t.Fatalf("saved self account = %q, want wxid_reader", saved.WeChatSelfWXID)
	}
	restored := newTestState(t, state.options)
	restored.restoreSettings(saved)
	if restored.wechat.selfWXID != "wxid_reader" {
		t.Fatalf("restored self account = %q, want wxid_reader", restored.wechat.selfWXID)
	}
}

func TestClearingTheAccountLeavesItUnset(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.wechat.selfWXID = "wxid_reader"

	state.Click(hitWeChatSelfAccount)
	// The form presets the current value, so clear it the way a reader would
	// before submitting an empty setting.
	state.form.fields[0].editor = text.Editor{}
	state.Click(hitFormSubmit)
	if state.modal != modalNone {
		t.Fatalf("clearing the account failed: %q", state.form.dialogError)
	}
	if state.wechat.selfWXID != "" {
		t.Fatalf("self account = %q, want empty", state.wechat.selfWXID)
	}
	saved, _, err := loadState(state.options.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.WeChatSelfWXID != "" {
		t.Fatalf("saved self account = %q, want empty", saved.WeChatSelfWXID)
	}
}

// A blank setting must reach the exporter as a blank config, so it warns
// instead of attributing messages to whoever happens to be first in contacts.
func TestTheConfiguredAccountReachesTheExporter(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.wechat.selfWXID = "wxid_reader"
	// buildExportConfig is the single place that fills the export Config; it
	// must carry the setting through and never invent a value.
	config := state.weChatExportConfig("/source", "/out", "/data", "wxid_dir")
	if config.SelfWXID != "wxid_reader" {
		t.Fatalf("export SelfWXID = %q, want wxid_reader", config.SelfWXID)
	}
	if config.WXID != "wxid_dir" {
		t.Fatalf("export WXID = %q, want the data directory", config.WXID)
	}
	state.wechat.selfWXID = ""
	if config := state.weChatExportConfig("/source", "/out", "/data", "wxid_dir"); config.SelfWXID != "" {
		t.Fatalf("unset account became %q", config.SelfWXID)
	}
}

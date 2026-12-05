//go:build wxhelper

package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectWeChatSourceUsesConfiguredFilesRoot(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "wxid_first", "db_storage")
	second := filepath.Join(root, "wxid_second", "db_storage")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MOTTY_WECHAT_FILES", root)
	source, ok := detectWeChatSource()
	if !ok {
		t.Fatal("expected a detected WeChat source")
	}
	if filepath.Base(source) != "wxid_first" && filepath.Base(source) != "wxid_second" {
		t.Fatalf("unexpected source: %s", source)
	}
	if got := weChatSyncOutput(source); got != filepath.Join(source, "motty-export") {
		t.Fatalf("unexpected sync output: %s", got)
	}
}

//go:build wxhelper

package workbench

import "testing"

// A build with the tag carries the page: its menu row is on show and the archive
// package is linked in.
func TestWeChatAssistantIsPresentWithItsTag(t *testing.T) {
	if !wechatPageBuilt {
		t.Fatal("the tagged build says it has no WeChat assistant")
	}
	if !navPageAvailable(navPageWechat) {
		t.Fatal("the tagged build does not offer the WeChat page")
	}
	state := newTestState(t, testOptions(t))
	if !state.navPageShown(navPageWechat) {
		t.Fatal("the tagged build shows no row for the WeChat page")
	}
}

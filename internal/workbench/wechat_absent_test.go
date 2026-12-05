//go:build !wxhelper

package workbench

import "testing"

// The shipped build carries no WeChat assistant: the page is not available, so
// the rail, the bar and the palette leave it out, and no archive package is
// linked in.
func TestWeChatAssistantIsAbsentWithoutItsTag(t *testing.T) {
	if wechatPageBuilt {
		t.Fatal("the plain build says it carries the WeChat assistant")
	}
	if navPageAvailable(navPageWechat) {
		t.Fatal("the plain build offers the WeChat page")
	}
	state := newTestState(t, testOptions(t))
	for _, group := range sidebarGroups {
		if group.id != hitWeChat {
			continue
		}
		if state.navGroupShown(&group) {
			t.Fatal("the plain build paints the WeChat menu row")
		}
	}
	if state.navPageShown(navPageWechat) {
		t.Fatal("the plain build shows a row for the WeChat page")
	}
}

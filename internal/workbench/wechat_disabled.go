//go:build !wxhelper

package workbench

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This build carries no WeChat assistant: the page, its export pipeline and its
// archive package are behind the wxhelper tag. What is left here is the least
// the rest of the window has to agree with — the menu page and the two state
// fields the saved window keeps — so a public build compiles, saves and loads
// the same files as a personal one.
//
// Build the assistant in with: go build -tags wxhelper ./cmd/motty

// wechatPageBuilt says this build has no WeChat assistant.
const wechatPageBuilt = false

// wechatTab names the tab a personal build reopens on. Without the page there is
// nothing to reopen, so the type carries no values and the saved name is dropped.
type wechatTab uint8

func (tab wechatTab) name() string { return "" }

func wechatTabFromName(string) (wechatTab, bool) { return 0, false }

// wechatState holds only the fields the saved window still writes for a page
// this build does not have. selfWXID is kept so a personal build's setting
// survives a save made by a public one instead of being dropped.
type wechatState struct {
	importDir     string
	selfWXID      string
	tab           wechatTab
	liveExport    bool
	keepDecrypted bool
}

// weChatPageLabel names the page the menu will not show: nothing reads it while
// wechatPageBuilt is false, but the page's menu row keeps its name.
func (state *State) weChatPageLabel() string { return "" }

// declareWeChatWorkspace has nothing to declare: the page is unreachable.
func (state *State) declareWeChatWorkspace(ui.C) {}

// pumpWeChat has no work in flight.
func (state *State) pumpWeChat() {}

// isWeChatHit is never true: no control of the page is declared in this build.
func (state *State) isWeChatHit(gfx.ID) bool { return false }

// clickWeChat never runs: the page has no row and no button.
func (state *State) clickWeChat(gfx.ID) {}

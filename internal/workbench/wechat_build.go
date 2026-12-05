//go:build wxhelper

package workbench

import "github.com/vivaui/viva/gfx"

// wechatPageBuilt says this build carries the WeChat assistant. The page row,
// the bar button and the command entry ask it, so a build without the tag has
// no way into a page that does not exist.
const wechatPageBuilt = true

// weChatPageLabel is the page's name on the menu.
func (state *State) weChatPageLabel() string {
	return state.wechatText("WeChat Assistant", "微信助手", "微信助手")
}

// clickWeChat opens the page or runs one of its controls.
func (state *State) clickWeChat(id gfx.ID) {
	state.clearBroadcast()
	if id != hitWeChat {
		state.handleWeChatClick(id)
		return
	}
	state.setActiveSection(sectionWechat)
	state.ensureWeChatArchiveLoaded()
}

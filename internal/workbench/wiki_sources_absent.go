//go:build !wxhelper

package workbench

// wikiCanPull says this build has no source tool to pull from. Material arrives
// by dropping Markdown into the bundle's inbox, which is enough: the knowledge
// base does not need the WeChat assistant to exist.
func (state *State) wikiCanPull() bool { return false }

// pullWikiSources has nothing to pull from, so the page declares no button that
// would call it.
func (state *State) pullWikiSources() {}

package workbench

import "github.com/vivaui/viva/gfx"

// tree names every place the workbench can be pointed at. A page or overlay is a
// feature of it, a list on a page is a scope of that feature, and a control is a
// name in one of them. Nothing is numbered: two features cannot answer to the
// same click, a list has as many rows as it has data, and a handler asks which
// place an identity is in rather than comparing it against a range.
//
//	var proxiesHits = tree.Feature("proxies")
//	var hitProxyAdd = tree.ID(proxiesHits, "add")
//	var hitProxyRows = tree.Sub(proxiesHits, tree.Name("rows"))   // hitProxyRows.At(i)
//
// The hand-painted controls of a session pane (a connection page's buttons, a
// remote desktop's controls) keep the application's identities, and a split
// mounts them in the pane that paints them with tree.Mount, so the same controls
// are different identities in different panes. Page-declared elements need no
// mounting: their part names them.
var tree gfx.Tree

// Tree is the identity tree of the workbench's controls, for the window that paints
// them: identities print as paths in logs and in the headless driver.
func Tree() *gfx.Tree { return &tree }

// The pages and overlays whose controls workbench.go declares.
var (
	shellHits      = tree.Feature("shell")
	keysHits       = tree.Feature("keys")
	forwardsHits   = tree.Feature("forwards")
	settingsHits   = tree.Feature("settings")
	proxiesHits    = tree.Feature("proxies")
	knownHostsHits = tree.Feature("known-hosts")
	sftpHits       = tree.Feature("sftp")
	vaultHits      = tree.Feature("vault")

	// connHits holds the controls of the connection page of a tab: the log, the
	// progress, retrying and closing.
	connHits = tree.Sub(shellHits, tree.Name("connection"))
)

// Where the hand-painted controls of a session pane are mounted. The pane's body
// is part of the workbench page, but its buttons keep the application identities
// so the central dispatcher can act on them; mounting makes them that pane's own.
var (
	panesHits    = tree.Feature("panes")
	fileTabsHits = tree.Feature("file-tabs")

	fileTabList      = tree.Sub(fileTabsHits, tree.Name("tab"))
	fileTabCloseList = tree.Sub(fileTabsHits, tree.Name("tab-close"))
)

// Where the vertical sidebar's group headings mount their chevrons: one per
// first-level menu, so the chevron folds that group's pages away.
var navGroupCollapseList = tree.Sub(shellHits, tree.Name("nav-group-collapse"))

// The System tools page is a feature of its own: its tabs, its two tables and the
// file-lock lookup are all named under it.
var systemToolsHits = tree.Feature("system-tools")
var hitSystemTools = tree.ID(shellHits, "system-tools")

// The WeChat assistant page: one first-level entry and the controls of its five
// tabs. Chat, article and voice rows are list rows, so they need no separate IDs.
var wechatHits = tree.Feature("wechat")
var hitWeChat = tree.ID(shellHits, "wechat")

var (
	hitWeChatTabOverview  = tree.ID(wechatHits, "tab-overview")
	hitWeChatTabChat      = tree.ID(wechatHits, "tab-chat")
	hitWeChatTabArticles  = tree.ID(wechatHits, "tab-articles")
	hitWeChatTabVoice     = tree.ID(wechatHits, "tab-voice")
	hitWeChatTabSearch    = tree.ID(wechatHits, "tab-search")
	hitWeChatOnlySelf     = tree.ID(wechatHits, "only-self")
	hitWeChatImport       = tree.ID(wechatHits, "import")
	hitWeChatSync         = tree.ID(wechatHits, "sync")
	hitWeChatChooseSource = tree.ID(wechatHits, "choose-source")
	hitWeChatSelfAccount  = tree.ID(wechatHits, "self-account")
	hitWeChatSettings     = tree.ID(wechatHits, "settings")
	hitWeChatExport       = tree.ID(wechatHits, "export")
	hitWeChatRefresh      = tree.ID(wechatHits, "refresh")
	hitWeChatOpenArticle  = tree.ID(wechatHits, "open-article")
	hitWeChatArticleStar  = tree.ID(wechatHits, "article-star-filter")
	hitWeChatStarToggle   = tree.ID(wechatHits, "article-star-toggle")
	hitWeChatAddTag       = tree.ID(wechatHits, "article-add-tag")
	hitWeChatTagField     = tree.ID(wechatHits, "article-tag-field")
	hitWeChatPlayVoice    = tree.ID(wechatHits, "play-voice")
	hitWeChatStopVoice    = tree.ID(wechatHits, "stop-voice")

	hitWeChatSearchMessages   = tree.Sub(wechatHits, tree.Name("search-message"))
	hitWeChatSearchArticles   = tree.Sub(wechatHits, tree.Name("search-article"))
	hitWeChatSearchVoices     = tree.Sub(wechatHits, tree.Name("search-voice"))
	hitWeChatArticleSource    = tree.Sub(wechatHits, tree.Name("article-source"))
	hitWeChatArticleTagRemove = tree.Sub(wechatHits, tree.Name("article-remove-tag"))
	hitWeChatMessageVoice     = tree.Sub(wechatHits, tree.Name("message-voice"))

	hitWeChatSessionSearch = tree.ID(wechatHits, "session-search")
	hitWeChatMessageSearch = tree.ID(wechatHits, "message-search")
	hitWeChatArticleSearch = tree.ID(wechatHits, "article-search")
	hitWeChatVoiceSearch   = tree.ID(wechatHits, "voice-search")
	hitWeChatSearchField   = tree.ID(wechatHits, "search-field")
)

var (
	hitSystemToolsTabProcesses     = tree.ID(systemToolsHits, "tab-processes")
	hitSystemToolsProcessSearch    = tree.ID(systemToolsHits, "process-search")
	hitSystemToolsViewApplications = tree.ID(systemToolsHits, "process-view-applications")
	hitSystemToolsViewTree         = tree.ID(systemToolsHits, "process-view-tree")
	hitSystemToolsViewList         = tree.ID(systemToolsHits, "process-view-list")
	hitSystemToolsHideSystem       = tree.ID(systemToolsHits, "process-hide-system")
	hitSystemToolsRefreshInterval  = tree.ID(systemToolsHits, "process-refresh-interval")
	hitSystemToolsSortName         = tree.ID(systemToolsHits, "process-sort-name")
	hitSystemToolsSortPID          = tree.ID(systemToolsHits, "process-sort-pid")
	hitSystemToolsSortCPU          = tree.ID(systemToolsHits, "process-sort-cpu")
	hitSystemToolsSortMemory       = tree.ID(systemToolsHits, "process-sort-memory")
	hitSystemToolsSortRead         = tree.ID(systemToolsHits, "process-sort-read")
	hitSystemToolsSortWrite        = tree.ID(systemToolsHits, "process-sort-write")
	hitSystemToolsTabFileLocks     = tree.ID(systemToolsHits, "tab-file-locks")
	hitSystemToolsTabConnections   = tree.ID(systemToolsHits, "tab-connections")
	hitSystemToolsTabServices      = tree.ID(systemToolsHits, "tab-services")
	hitSystemToolsTabStartup       = tree.ID(systemToolsHits, "tab-startup")
	hitSystemToolsTabMemory        = tree.ID(systemToolsHits, "tab-memory")
	hitSystemToolsTabHistory       = tree.ID(systemToolsHits, "tab-history")
	hitSystemToolsServiceSearch    = tree.ID(systemToolsHits, "service-search")
	hitSystemToolsServiceAll       = tree.ID(systemToolsHits, "service-filter-all")
	hitSystemToolsServiceRunning   = tree.ID(systemToolsHits, "service-filter-running")
	hitSystemToolsServiceStopped   = tree.ID(systemToolsHits, "service-filter-stopped")
	hitSystemToolsServiceRow       = tree.Sub(systemToolsHits, tree.Name("service-row"))
	hitSystemToolsServiceStart     = tree.ID(systemToolsHits, "service-start")
	hitSystemToolsServiceStop      = tree.ID(systemToolsHits, "service-stop")
	hitSystemToolsServiceRestart   = tree.ID(systemToolsHits, "service-restart")
	hitSystemToolsServiceAuto      = tree.ID(systemToolsHits, "service-start-auto")
	hitSystemToolsServiceManual    = tree.ID(systemToolsHits, "service-start-manual")
	hitSystemToolsServiceDisabled  = tree.ID(systemToolsHits, "service-start-disabled")
	hitSystemToolsStartupSearch    = tree.ID(systemToolsHits, "startup-search")
	hitSystemToolsStartupAll       = tree.ID(systemToolsHits, "startup-filter-all")
	hitSystemToolsStartupRegistry  = tree.ID(systemToolsHits, "startup-filter-registry")
	hitSystemToolsStartupFolder    = tree.ID(systemToolsHits, "startup-filter-folder")
	hitSystemToolsStartupRow       = tree.Sub(systemToolsHits, tree.Name("startup-row"))
	hitSystemToolsStartupOpen      = tree.ID(systemToolsHits, "startup-open-location")
	hitSystemToolsStartupEnable    = tree.ID(systemToolsHits, "startup-enable")
	hitSystemToolsStartupDisable   = tree.ID(systemToolsHits, "startup-disable")
	hitSystemToolsStartupOpenDir   = tree.ID(systemToolsHits, "startup-open-folder")
	hitSystemToolsHistory5         = tree.ID(systemToolsHits, "history-5m")
	hitSystemToolsHistoryHour      = tree.ID(systemToolsHits, "history-1h")
	hitSystemToolsHistoryDay       = tree.ID(systemToolsHits, "history-1d")
	hitSystemToolsHistoryWeek      = tree.ID(systemToolsHits, "history-7d")
	hitSystemToolsRefresh          = tree.ID(systemToolsHits, "refresh")
	hitSystemToolsKill             = tree.ID(systemToolsHits, "kill")
	hitSystemToolsKillConfirm      = tree.ID(systemToolsHits, "kill-confirm")
	hitSystemToolsKillCancel       = tree.ID(systemToolsHits, "kill-cancel")
	hitSystemToolsChooseFile       = tree.ID(systemToolsHits, "choose-file")
	hitSystemToolsProcessRow       = tree.Sub(systemToolsHits, tree.Name("process-row"))
	hitSystemToolsMenuDismiss      = tree.ID(systemToolsHits, "process-menu-dismiss")
	hitSystemToolsMenuDetails      = tree.ID(systemToolsHits, "process-menu-details")
	hitSystemToolsMenuCopyPID      = tree.ID(systemToolsHits, "process-menu-copy-pid")
	hitSystemToolsMenuKillOne      = tree.ID(systemToolsHits, "process-menu-kill-one")
	hitSystemToolsMenuEfficiency   = tree.ID(systemToolsHits, "process-menu-efficiency")
	hitSystemToolsMenuSuspend      = tree.ID(systemToolsHits, "process-menu-suspend")
	hitSystemToolsMenuOpenLocation = tree.ID(systemToolsHits, "process-menu-open-location")
	hitSystemToolsMenuDump         = tree.ID(systemToolsHits, "process-menu-dump")
	hitSystemToolsMenuRestartShell = tree.ID(systemToolsHits, "process-menu-restart-shell")
	hitSystemToolsMenuPin          = tree.ID(systemToolsHits, "process-menu-pin")
	hitSystemToolsMenuKill         = tree.ID(systemToolsHits, "process-menu-kill")
	hitSystemToolsConnectionRow    = tree.Sub(systemToolsHits, tree.Name("connection-row"))
	hitSystemToolsLockerKill       = tree.Sub(systemToolsHits, tree.Name("locker-kill"))
)

func navGroupCollapseID(index int) gfx.ID {
	return navGroupCollapseList.At(index)
}

func sftpFileTabID(sessionID uint32) gfx.ID {
	return fileTabList.At(int(sessionID))
}

func sftpFileTabCloseID(sessionID uint32) gfx.ID {
	return fileTabCloseList.At(int(sessionID))
}

// paneMount is the place a session pane's hand-painted controls are mounted at
// when its body is painted in one of several panes.
func paneMount(session *Session) gfx.Scope {
	return tree.Sub(panesHits, gfx.Index(int(session.paneSlot)))
}

// contextID is the identity a control of the files panel has in the window. The
// panel is part of the workbench page, so a control's identity is its own: the
// helper stays for the tests that name the panel's controls.
func contextID(id gfx.ID) gfx.ID { return id }

// item is the number of the list item an identity names, or zero for a control.
func item(id gfx.ID) int {
	n, _ := id.Name().Index()
	return n
}

// dialogHits is the place of a modal dialog's focus scope. Only one dialog is
// open at a time, so they share it; the scope is what Tab stays inside.
var (
	dialogHits  = tree.Feature("dialog")
	dialogScope = tree.ID(dialogHits, "scope")
)

// The knowledge base page: one first-level entry, its four controls and the two
// lists it holds. Page rows and kind rows are list rows, so they need no
// separate identities.
var wikiHits = tree.Feature("wiki")
var hitWiki = tree.ID(shellHits, "wiki")

// hitKnowledge is the first-level menu that holds the knowledge base and the
// bookmark library. The pages keep their own identities under it.
var hitKnowledge = tree.ID(shellHits, "knowledge")

var (
	hitWikiIngest  = tree.ID(wikiHits, "ingest")
	hitWikiReindex = tree.ID(wikiHits, "reindex")
	hitWikiCheck   = tree.ID(wikiHits, "check")
	hitWikiRefresh = tree.ID(wikiHits, "refresh")
	hitWikiPull    = tree.ID(wikiHits, "pull")
	hitWikiKind    = tree.Sub(wikiHits, tree.Name("kind"))
	hitWikiPage    = tree.Sub(wikiHits, tree.Name("page"))
	// hitWikiStar is the reader's own mark on the open page. It is a note to
	// oneself, not a review verdict: the maintenance score stays separate.
	hitWikiStar = tree.ID(wikiHits, "star")
	// hitWikiSource is a cited source row under a page. It opens the source in
	// the same reading pane as the concept, so a reader can follow a claim back
	// to its material without leaving the library.
	hitWikiSource = tree.Sub(wikiHits, tree.Name("source"))
	// hitWikiBodyLink is a link label written inside a page's prose. It opens
	// the page the label cites, so a cross-reference is not reduced to plain
	// text by the preview.
	hitWikiBodyLink = tree.Sub(wikiHits, tree.Name("body-link"))
	// The landing page's own controls: the query box the window opens focused,
	// the way back from the results, and the short recent list.
	hitWikiQuery = tree.ID(wikiHits, "query")
	hitWikiHome  = tree.ID(wikiHits, "home")
	// hitWikiVoiceSetup is the button beside a missing recogniser. It is the
	// only failure the reader can fix from where they are standing, so it is the
	// only one that is a button rather than a sentence.
	hitWikiVoiceSetup = tree.ID(wikiHits, "voice-setup")
	hitWikiRecent     = tree.Sub(wikiHits, tree.Name("recent"))
	// hitWikiRound starts a round of the growth loop. While one runs the same
	// control stops it, because a round reads and writes for minutes and the
	// only thing a reader wants in that time is a way out.
	hitWikiRound = tree.ID(wikiHits, "round")
	// hitWikiDrafts opens the pages the loop wrote but did not promote. They
	// are kept out of the index and the search on purpose, so the only way to
	// read one is the list that knows it is a draft.
	hitWikiDrafts = tree.ID(wikiHits, "drafts")
	hitWikiDraft  = tree.Sub(wikiHits, tree.Name("draft"))
	// hitWikiDraftFile opens the draft's file location so a reader can edit the
	// candidate in the editor they already use.
	hitWikiDraftFile = tree.ID(wikiHits, "draft-file")
)

// The account manager: its lock and setup cards, the library rows, and the
// detail rail's password controls. Rows are a scope, so a row carries its index
// into the visible (search-filtered) list.
var accountsHits = tree.Feature("accounts")
var hitAccounts = tree.ID(shellHits, "accounts")

var (
	hitAccountUnlock     = tree.ID(accountsHits, "unlock")
	hitAccountCreate     = tree.ID(accountsHits, "create")
	hitAccountLock       = tree.ID(accountsHits, "lock")
	hitAccountAdd        = tree.ID(accountsHits, "add")
	hitAccountEdit       = tree.ID(accountsHits, "edit")
	hitAccountSave       = tree.ID(accountsHits, "save")
	hitAccountCancel     = tree.ID(accountsHits, "cancel")
	hitAccountDelete     = tree.ID(accountsHits, "delete")
	hitAccountReveal     = tree.ID(accountsHits, "reveal")
	hitAccountCopyUser   = tree.ID(accountsHits, "copy-user")
	hitAccountCopyPass   = tree.ID(accountsHits, "copy-pass")
	hitAccountOpenSite   = tree.ID(accountsHits, "open-site")
	hitAccountSearch     = tree.ID(accountsHits, "search")
	hitAccountMaster     = tree.ID(accountsHits, "master")
	hitAccountConfirm    = tree.ID(accountsHits, "confirm")
	hitAccountEditTitle  = tree.ID(accountsHits, "edit-title")
	hitAccountEditUser   = tree.ID(accountsHits, "edit-user")
	hitAccountEditSecret = tree.ID(accountsHits, "edit-secret")
	hitAccountEditURL    = tree.ID(accountsHits, "edit-url")
	hitAccountEditNotes  = tree.ID(accountsHits, "edit-notes")

	hitAccountRow = tree.Sub(accountsHits, tree.Name("row"))
)

// The bookmark library: the page's toolbar, its filters and the rows of the
// three columns. Rows are scopes, so a row identity carries its index.
var bookmarksHits = tree.Feature("bookmarks")
var hitBookmarks = tree.ID(shellHits, "bookmarks")

var (
	hitBookmarkSearch     = tree.ID(bookmarksHits, "search")
	hitBookmarkImport     = tree.ID(bookmarksHits, "import")
	hitBookmarkCapture    = tree.ID(bookmarksHits, "capture")
	hitBookmarkURL        = tree.ID(bookmarksHits, "url")
	hitBookmarkTitle      = tree.ID(bookmarksHits, "title")
	hitBookmarkSave       = tree.ID(bookmarksHits, "save")
	hitBookmarkOpen       = tree.ID(bookmarksHits, "open")
	hitBookmarkStar       = tree.ID(bookmarksHits, "star")
	hitBookmarkDelete     = tree.ID(bookmarksHits, "delete")
	hitBookmarkReadUnread = tree.ID(bookmarksHits, "read-unread")
	hitBookmarkReadDoing  = tree.ID(bookmarksHits, "read-reading")
	hitBookmarkReadDone   = tree.ID(bookmarksHits, "read-read")
	hitBookmarkViewCards  = tree.ID(bookmarksHits, "view-cards")
	hitBookmarkViewList   = tree.ID(bookmarksHits, "view-list")
	hitBookmarkAll        = tree.ID(bookmarksHits, "filter-all")
	hitBookmarkStarred    = tree.ID(bookmarksHits, "filter-starred")
	hitBookmarkUnread     = tree.ID(bookmarksHits, "filter-unread")
	hitBookmarkRefresh    = tree.ID(bookmarksHits, "refresh")
	hitBookmarkMore       = tree.ID(bookmarksHits, "more")

	hitBookmarkCategory = tree.Sub(bookmarksHits, tree.Name("category"))
	hitBookmarkTag      = tree.Sub(bookmarksHits, tree.Name("tag"))
	hitBookmarkCard     = tree.Sub(bookmarksHits, tree.Name("card"))
	hitBookmarkListRow  = tree.Sub(bookmarksHits, tree.Name("row"))
	hitBookmarkColor    = tree.Sub(bookmarksHits, tree.Name("color"))
)

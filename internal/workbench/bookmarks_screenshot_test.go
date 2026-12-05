//go:build windows

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"motty/internal/bookmarks"
	"motty/internal/i18n"
)

// TestBookmarkPageScreenshots renders the saved-link library over a small
// realistic library. It is opt-in because it writes PNGs.
//
//	MOTTY_BOOKMARK_SCREENSHOTS=/tmp/bookmarks go test ./internal/workbench -run TestBookmarkPageScreenshots
func TestBookmarkPageScreenshots(t *testing.T) {
	shots := os.Getenv("MOTTY_BOOKMARK_SCREENSHOTS")
	if shots == "" {
		t.Skip("set MOTTY_BOOKMARK_SCREENSHOTS to render the bookmark page")
	}
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.setActiveSection(sectionBookmarks)
	state.ensureBookmarksLoaded()
	store := state.bookmarks.store
	if store == nil {
		t.Fatal("bookmark store did not open")
	}
	if os.Getenv("MOTTY_BOOKMARKS_EMPTY") == "1" {
		state.reloadBookmarks()
	} else {
		seedBookmarks(t, store)
		state.reloadBookmarks()
		state.openBookmark(0)
	}

	view, err := headless.Open(app.Config{
		Title: "Bookmarks", Width: 1280, Height: 820, Tree: Tree(), Paint: state.Paint,
		OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key,
	}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()

	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "bookmarks-grid.png")); err != nil {
		t.Fatal(err)
	}

	state.Click(hitBookmarkViewList)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "bookmarks-list.png")); err != nil {
		t.Fatal(err)
	}

	state.Click(hitBookmarkCapture)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(shots, "bookmarks-capture.png")); err != nil {
		t.Fatal(err)
	}
}

// seedBookmarks writes a library with the shapes a real import has: folders,
// tags, starred links, unread and read rows, and descriptions of different lengths.
func seedBookmarks(t *testing.T, store *bookmarks.Store) {
	t.Helper()
	folders := map[string]int64{}
	for _, name := range []string{"AI 工具", "前端", "阅读"} {
		category, err := store.AddCategory(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		folders[name] = category.ID
	}
	inputs := []bookmarks.Input{
		{
			URL: "https://github.com/blue-idea/linkit", Title: "Linkit — 本地书签与知识库",
			Description: "Go + Wails + React 写的本地收藏工具：分类、标签、全文搜索、阅读状态和详情栏。",
			Note:        "先读设计，再决定 Motty 的收藏页要不要跟进链接健康检查。",
			CategoryID:  folders["AI 工具"], Tags: []string{"开源", "Go", "知识管理"},
		},
		{
			URL: "https://mp.weixin.qq.com/s/mc7tiVfqt1NSGPzrDYjSIg", Title: "我把浏览器收藏夹做成了一个知识库",
			Description: "一篇介绍 Linkit 的文章：为什么书签不是导航，收藏应当有自己的阅读状态和检索。",
			CategoryID:  folders["阅读"], Tags: []string{"产品", "阅读"},
		},
		{
			URL: "https://sqlite.org/fts5.html", Title: "SQLite FTS5 全文检索",
			Description: "trigram tokenizer 对中文的切分方式，以及短查询为什么需要回退到 LIKE。",
			Note:        "M1 的搜索实现依据。",
			CategoryID:  folders["AI 工具"], Tags: []string{"SQLite", "搜索"},
		},
		{
			URL: "https://react.dev/learn", Title: "React 官方教程",
			Description: "组件、状态与副作用的心智模型。收藏它是因为每次带新人都要重讲一遍。",
			CategoryID:  folders["前端"], Tags: []string{"React", "前端"},
		},
		{
			URL: "https://go.dev/doc/effective_go", Title: "Effective Go",
			Description: "Go 的命名、接口与并发惯例。写数据层时反复回来查的几节。",
			CategoryID:  folders["AI 工具"], Tags: []string{"Go", "规范"},
		},
		{
			URL: "https://www.w3.org/WAI/ARIA/apg/", Title: "ARIA Authoring Practices",
			Description: "键盘交互模式的权威示例：列表、对话框、工具栏分别该响应哪些键。",
			CategoryID:  folders["前端"], Tags: []string{"可访问性", "键盘"},
		},
		{
			URL: "https://github.com/LeesinYii/MeowOps", Title: "MeowOps — Motty 的主仓库",
			Description: "这个收藏页所在的仓库。构建标签、发布流程和界面截图都从这里出。",
			CategoryID:  folders["AI 工具"], Tags: []string{"Motty", "GitHub"},
		},
		{
			URL: "https://jvns.ca/", Title: "Julia Evans 的博客",
			Description: "把系统知识画成漫画的写法，值得每一个写文档的人学。",
			CategoryID:  folders["阅读"], Tags: []string{"写作", "系统"},
		},
	}
	for index, input := range inputs {
		bookmark, err := store.Add(t.Context(), input)
		if err != nil {
			t.Fatalf("add bookmark %d: %v", index, err)
		}
		switch index {
		case 0, 4:
			if err := store.SetStarred(t.Context(), bookmark.ID, true); err != nil {
				t.Fatal(err)
			}
		case 1:
			if err := store.SetReadState(t.Context(), bookmark.ID, bookmarks.Read); err != nil {
				t.Fatal(err)
			}
		case 3:
			if err := store.SetReadState(t.Context(), bookmark.ID, bookmarks.Reading); err != nil {
				t.Fatal(err)
			}
		}
	}
}

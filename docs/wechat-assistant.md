# The WeChat assistant

The assistant reads the local WeChat client's own files and turns them into one
askable archive: official-account articles from five sources, chat sessions and
messages, pictures and videos, voice messages decoded to WAV with transcripts,
all stored in `%APPDATA%\motty\wechat\archive.db`.

It is a personal feature. Nothing else in the window needs it, and a public
build leaves it out.

## Building it in

Every file the assistant owns is behind the `wxhelper` build tag.

```bash
go build ./cmd/motty                  # no assistant: no page, no menu row
go build -tags wxhelper ./cmd/motty   # with it
make wx                               # the same, written to /tmp/motty-wx
```

`tools/dev.sh` builds with `dev,wxhelper`, so the development window always has
it.

Without the tag the page does not exist: `navPageAvailable(navPageWechat)` is
false, so the rail row, the bar button, the command-palette entry and the
`sectionWechat` body all go away. `internal/workbench/wechat_disabled.go` is the
only file of the feature that is compiled then, and it holds nothing but the two
state fields the saved window keeps and empty handlers.

## What belongs to the feature

- `internal/wechat/` — the archive database and its import
- `internal/wechat/export/` — keys, WCDB decryption, WAL, articles, chats,
  media, voices, SILK decoding, ASR
- `internal/workbench/wechat.go`, `wechat_paint.go`, `wechat_media.go`,
  `wechat_build.go` — the page
- `internal/workbench/wechat_*_test.go` — its tests
- `internal/workbench/wechat_disabled.go` stays in the public tree: the plain
  build needs it

## Keeping it out of a public repository

The tag controls what a build contains, not what git tracks. Three ways to keep
the source out, in order of how well they survive a lost machine:

**1. A personal branch (recommended).** `main` is public and never carries the
feature; `personal` is `main` plus the assistant. Push only `main`.

```bash
git checkout -b personal         # carry the feature here
git push origin main             # the public branch
git checkout main && git merge --ff-only personal   # only when publishing
```

A clone of `main` gets a project that builds and runs without the assistant; a
clone of `personal` gets everything.

**2. A separate private repository, wired in with a workspace.** The feature
lives in its own module and the public `go.mod` never mentions it:

```
go.work          # not committed
  use ./motty
  use ../motty-wxhelper
```

`internal/wechat` then imports the module. A plain clone builds without it; a
machine with the private checkout gets the tagged build. This is more moving
parts than a branch, and worth it only if the feature has its own release
cadence.

**3. Local exclude.** Quick, and it loses the source if the machine dies:

```
# .git/info/exclude
internal/wechat/
internal/workbench/wechat.go
internal/workbench/wechat_paint.go
internal/workbench/wechat_media.go
internal/workbench/wechat_build.go
internal/workbench/wechat_*_test.go
```

`make wx-files` prints the current list, so the exclude file can be regenerated
after a file is added.

## Dependencies

`github.com/klauspost/compress` is used only by the assistant. Without the tag
it looks unused, and `go mod tidy` would drop it, which makes
`go build -tags wxhelper` fail on a missing `go.sum` entry. After a tidy, put it
back:

```bash
go mod tidy && go get github.com/klauspost/compress
```

## Tests

```bash
make wx-check   # vet + the assistant's own tests, both with the tag
go test ./internal/workbench -run TestWeChatAssistant   # the plain build has no page
```

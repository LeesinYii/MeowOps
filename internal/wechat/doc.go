// Package wechat is the local WeChat archive: keys, databases, articles, chats,
// media, voices and the one SQLite database the workbench reads.
//
// It is an optional part of the build. Every file here is behind the wxhelper
// tag, so a public build of the window compiles without it:
//
//	go build ./cmd/motty                 # no WeChat assistant
//	go build -tags wxhelper ./cmd/motty  # with it
//
// This file is the only one without the tag: it keeps the package a package, so
// "go build ./..." and "go vet ./..." walk it in either build.
package wechat

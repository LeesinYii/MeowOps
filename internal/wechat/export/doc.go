// Package export turns the WeChat client's local files into the archive the
// wechat package imports: keys from the running process, decrypted databases,
// articles from five sources, chats, media and voices.
//
// Every file here is behind the wxhelper tag, like its parent. This file is the
// only one without it, so the package stays walkable in a build that leaves the
// assistant out.
package export

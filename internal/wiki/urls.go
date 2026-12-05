package wiki

import (
	"net/url"
	"sort"
	"strings"
)

// trackingParams are query fields that identify how a link was reached, not
// what it points at. Two deliveries of the same article differ only in these,
// so they are dropped before a link is compared.
var trackingParams = map[string]bool{
	"from":             true,
	"isappinstalled":   true,
	"scene":            true,
	"clicktime":        true,
	"enterid":          true,
	"ascene":           true,
	"devicetype":       true,
	"version":          true,
	"nettype":          true,
	"lang":             true,
	"exportkey":        true,
	"pass_ticket":      true,
	"wx_header":        true,
	"sessionid":        true,
	"subscene":         true,
	"chksm":            true,
	"sharer_sharetime": true,
	"sharer_shareid":   true,
	"share_source":     true,
	"share_medium":     true,
	"share_from":       true,
	"utm_source":       true,
	"utm_medium":       true,
	"utm_campaign":     true,
	"utm_term":         true,
	"utm_content":      true,
	"spm":              true,
	"ref":              true,
	"refer":            true,
	"fbclid":           true,
	"gclid":            true,
	"mpshare":          true,
	"srcid":            true,
	"rd2werid":         true,
	"poc_token":        true,
	"key":              true,
	"uin":              true,
	"abtest_cookie":    true,
	"timestamp":        true,
	"session_us":       true,
}

// NormalizeURL reduces a link to what identifies its content, so the same
// article delivered twice — once from a share sheet, once from a page — lands on
// one key.
//
// A WeChat article has two forms, /s/<id> and /s?__biz=…&mid=…&idx=…&sn=…, and
// both describe the same post; the query form is keyed on the four fields that
// do the identifying rather than on the whole query. Everything else keeps its
// path and its non-tracking query, sorted, because plenty of sites put the
// article identity in the query string and dropping it would merge unrelated
// pages.
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	host := strings.ToLower(parsed.Host)
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	pathPart := strings.TrimSuffix(parsed.Path, "/")
	if pathPart == "" {
		pathPart = "/"
	}
	if strings.Contains(host, "mp.weixin.qq.com") || strings.Contains(host, "weixin.qq.com") {
		if key := wechatArticleKey(host, pathPart, parsed.RawQuery); key != "" {
			return key
		}
	}
	query := parsed.Query()
	keys := make([]string, 0, len(query))
	for key := range query {
		if trackingParams[strings.ToLower(key)] {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var buf strings.Builder
	buf.WriteString(host)
	buf.WriteString(pathPart)
	if len(keys) > 0 {
		buf.WriteString("?")
		for index, key := range keys {
			if index > 0 {
				buf.WriteString("&")
			}
			buf.WriteString(key)
			buf.WriteString("=")
			buf.WriteString(strings.Join(query[key], ","))
		}
	}
	return buf.String()
}

// wechatArticleKey keys a WeChat post on its identity fields. The short form
// /s/<id> is its own key: those ids are unique and are what a share sheet sends.
func wechatArticleKey(host, pathPart, rawQuery string) string {
	if strings.HasPrefix(pathPart, "/s/") && len(pathPart) > len("/s/") {
		return host + pathPart
	}
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return ""
	}
	biz := query.Get("__biz")
	mid := query.Get("mid")
	idx := query.Get("idx")
	sn := query.Get("sn")
	if biz == "" || mid == "" {
		return ""
	}
	if idx == "" {
		idx = "1"
	}
	return host + "/s?__biz=" + biz + "&mid=" + mid + "&idx=" + idx + "&sn=" + sn
}

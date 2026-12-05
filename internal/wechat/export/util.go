//go:build wxhelper

package export

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func formatInt(value int) string {
	return strconv.Itoa(value)
}

func formatInt64(value int64) string {
	return strconv.FormatInt(value, 10)
}

func formatFloat1(value float64) string {
	return strconv.FormatFloat(value, 'f', 1, 64)
}

// voiceDuration mirrors Python round(ms / 1000.0, 1) and its string form.
func voiceDuration(ms int64) (float64, string) {
	text := formatFloat1(float64(ms) / 1000.0)
	value, _ := strconv.ParseFloat(text, 64)
	return value, text
}

func htmlEscape(value string) string {
	return html.EscapeString(value)
}

func parentDir(path string) string {
	return filepath.Dir(path)
}

func formatTime(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).Local().Format("2006-01-02 15:04:05")
}

func formatDay(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).Local().Format("2006-01-02")
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func asString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case json.Number:
		return string(typed)
	default:
		return ""
	}
}

func asInt64(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return n
	case json.Number:
		n, _ := strconv.ParseInt(string(typed), 10, 64)
		return n
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(typed)), 10, 64)
		return n
	default:
		return 0
	}
}

func blobBytes(value any) []byte {
	switch typed := value.(type) {
	case []byte:
		return typed
	case string:
		return []byte(typed)
	default:
		return nil
	}
}

func firstText(values ...string) string {
	for _, value := range values {
		if text := strings.TrimSpace(value); text != "" {
			return text
		}
	}
	return ""
}

func humanBytes(value any) string {
	if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
		return ""
	}
	if value == nil {
		return ""
	}
	n := asInt64(value)
	if n <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB"}
	f := float64(n)
	index := 0
	for f >= 1024 && index < len(units)-1 {
		f /= 1024
		index++
	}
	if index == 0 {
		return formatInt64(n) + " B"
	}
	return fmt.Sprintf("%.1f %s", f, units[index])
}

var (
	unsafeNamePattern = regexp.MustCompile(`[\\/:*?"<>|\r\n\t]+`)
	whiteSpacePattern = regexp.MustCompile(`\s+`)
)

func safeName(value string, limit int) string {
	value = unsafeNamePattern.ReplaceAllString(strings.TrimSpace(value), "_")
	value = whiteSpacePattern.ReplaceAllString(value, " ")
	value = strings.Trim(value, ". ")
	if limit > 0 && len([]rune(value)) > limit {
		value = string([]rune(value)[:limit])
	}
	if value == "" {
		return "unknown"
	}
	return value
}

var slugPattern = regexp.MustCompile(`[^\w\x{4e00}-\x{9fa5}-]+`)

func slugify(name, username string) string {
	base := slugPattern.ReplaceAllString(name, "_")
	runes := []rune(base)
	if len(runes) > 40 {
		base = string(runes[:40])
	}
	base = strings.Trim(base, "_")
	if base == "" {
		base = "session"
	}
	suffix := "x"
	if len(username) >= 6 {
		suffix = username[len(username)-6:]
	}
	return base + "_" + suffix + ".html"
}

func copyFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func writeJSON(path string, value any, indent string) error {
	if err := os.MkdirAll(parentDir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", indent)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func timeDateUnix(year, month, day, hour, minute int) int64 {
	return time.Date(year, time.Month(month), day, hour, minute, 0, 0, time.Local).Unix()
}

func containsText(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

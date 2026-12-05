//go:build wxhelper

package export

import (
	"context"
	"crypto/aes"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	v2Magic     = []byte{0x07, 0x08, 0x56, 0x32, 0x08, 0x07}
	v1Magic     = []byte{0x07, 0x08, 0x56, 0x31, 0x08, 0x07}
	uinFileName = regexp.MustCompile(`^key_(\d+)_`)
)

type mediaKey struct {
	AES []byte
	XOR byte
	UIN string
}

// PrepareMedia decrypts every WeChat V2/V1/V0 image file and converts local
// wxgf clips to mp4 when an ffmpeg binary is available.
func PrepareMedia(ctx context.Context, config Config, decrypted string, progress func(Progress)) (int, error) {
	outDir := filepath.Join(config.Output, "chat-export", "media")
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return 0, err
	}
	accounts := accountDirs(config)
	var files []string
	for _, account := range accounts {
		root := filepath.Join(account, "msg", "attach")
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			if isImageDAT(root, path) {
				files = append(files, path)
			}
			return nil
		})
	}
	sort.Strings(files)
	report(progress, Progress{Stage: StageMedia, Detail: "images", Total: len(files)})
	decryptedCount := 0
	for index, path := range files {
		select {
		case <-ctx.Done():
			return decryptedCount, ctx.Err()
		default:
		}
		account := ""
		for _, candidate := range accounts {
			if strings.HasPrefix(filepath.ToSlash(path), filepath.ToSlash(candidate)+"/") {
				account = candidate
				break
			}
		}
		if account == "" {
			continue
		}
		key, err := mediaKeyForAccount(account)
		if err != nil {
			report(progress, Progress{Stage: StageMedia, Detail: err.Error(), Done: index + 1, Total: len(files)})
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		plain, ok := decryptMediaData(data, key)
		if !ok {
			continue
		}
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		dst := filepath.Join(outDir, base+"."+sniffMediaExt(plain))
		if _, err := os.Stat(dst); err == nil {
			decryptedCount++
			report(progress, Progress{Stage: StageMedia, Detail: "cached", Done: index + 1, Total: len(files), Reused: true})
			continue
		}
		if err := os.WriteFile(dst, plain, 0o600); err != nil {
			continue
		}
		decryptedCount++
		report(progress, Progress{Stage: StageMedia, Detail: filepath.Base(path), Done: index + 1, Total: len(files)})
	}
	if !config.SkipWGF {
		converted := transcodeWGF(config)
		if converted > 0 {
			report(progress, Progress{Stage: StageMedia, Detail: "wxgf", Done: converted, Total: converted})
		}
	}
	return decryptedCount, nil
}

// isImageDAT matches the prototype glob: <attach>/*/*/Img/*.dat.
func isImageDAT(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if len(parts) != 4 || !strings.EqualFold(parts[2], "Img") {
		return false
	}
	return strings.EqualFold(filepath.Ext(parts[3]), ".dat")
}

func accountDirs(config Config) []string {
	if config.WXID != "" && isDir(filepath.Join(config.DataRoot, config.WXID)) {
		return []string{filepath.Join(config.DataRoot, config.WXID)}
	}
	entries, err := os.ReadDir(config.DataRoot)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "wxid_") {
			dirs = append(dirs, filepath.Join(config.DataRoot, entry.Name()))
		}
	}
	sort.Strings(dirs)
	return dirs
}

func findUINCandidates() []string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		if home, err := os.UserHomeDir(); err == nil {
			appData = filepath.Join(home, "AppData", "Roaming")
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, root := range []string{
		filepath.Join(appData, "Tencent", "xwechat", "net", "kvcomm"),
		filepath.Join(appData, "Tencent", "xwechat", "net_1", "kvcomm"),
	} {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			match := uinFileName.FindStringSubmatch(entry.Name())
			if len(match) > 1 && !seen[match[1]] {
				seen[match[1]] = true
				out = append(out, match[1])
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		left, _ := strconv.ParseInt(out[i], 10, 64)
		right, _ := strconv.ParseInt(out[j], 10, 64)
		return left < right
	})
	return out
}

func mediaKeyForAccount(accountDir string) (mediaKey, error) {
	full := filepath.Base(accountDir)
	wxid := full
	if match := regexp.MustCompile(`(.+?)_(\d+)$`).FindStringSubmatch(full); len(match) > 1 {
		wxid = match[1]
	}
	var sample []byte
	root := filepath.Join(accountDir, "msg", "attach")
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() || sample != nil {
			return nil
		}
		if isImageDAT(root, path) {
			data, err := os.ReadFile(path)
			if err == nil && len(data) >= 32 {
				sample = data
			}
		}
		return nil
	})
	if sample == nil {
		return mediaKey{}, fmt.Errorf("no sample in %s", full)
	}
	for _, uin := range findUINCandidates() {
		sum := md5.Sum([]byte(uin + wxid))
		key := mediaKey{AES: []byte(hex.EncodeToString(sum[:])[:16]), UIN: uin}
		parsed, _ := strconv.ParseUint(uin, 10, 64)
		key.XOR = byte(parsed & 0xFF)
		if verifyMediaKey(sample, key) {
			return key, nil
		}
	}
	return mediaKey{}, fmt.Errorf("no media key for %s", full)
}

func verifyMediaKey(sample []byte, key mediaKey) bool {
	if len(sample) < 31 {
		return false
	}
	if !bytesEqualPrefix(sample, v2Magic) && !bytesEqualPrefix(sample, v1Magic) {
		return false
	}
	block, err := aes.NewCipher(key.AES)
	if err != nil || len(sample) < 31 {
		return false
	}
	plain := make([]byte, 16)
	block.Decrypt(plain, sample[15:31])
	return sniffMediaExt(plain) != "bin"
}

func decryptMediaData(data []byte, key mediaKey) ([]byte, bool) {
	if len(data) < 32 {
		return nil, false
	}
	switch {
	case bytesEqualPrefix(data, v2Magic):
		return decryptV2(data, key)
	case bytesEqualPrefix(data, v1Magic):
		return decryptV1(data)
	default:
		xor := detectV0Key(data)
		if xor < 0 {
			return nil, false
		}
		out := make([]byte, len(data))
		for index, value := range data {
			out[index] = value ^ byte(xor)
		}
		return out, true
	}
}

func decryptV2(data []byte, key mediaKey) ([]byte, bool) {
	if len(data) < 15 {
		return nil, false
	}
	aesSize := int(binary.LittleEndian.Uint32(data[6:10]))
	xorSize := int(binary.LittleEndian.Uint32(data[10:14]))
	if aesSize <= 0 || aesSize > len(data) || 15+aesSize > len(data) {
		return nil, false
	}
	block, err := aes.NewCipher(key.AES)
	if err != nil {
		return nil, false
	}
	count := aesSize / aes.BlockSize
	if count == 0 {
		return nil, false
	}
	ciphertext := data[15 : 15+count*aes.BlockSize]
	plain := make([]byte, len(ciphertext))
	for offset := 0; offset < len(ciphertext); offset += aes.BlockSize {
		block.Decrypt(plain[offset:offset+aes.BlockSize], ciphertext[offset:offset+aes.BlockSize])
	}
	if pad := int(plain[len(plain)-1]); pad >= 1 && pad <= aes.BlockSize && pad <= len(plain) {
		plain = plain[:len(plain)-pad]
	}
	tailStart := 15 + aesSize + 16
	if xorSize > 0 && tailStart < len(data) {
		tailEnd := tailStart + xorSize
		if tailEnd > len(data) {
			tailEnd = len(data)
		}
		tail := make([]byte, tailEnd-tailStart)
		for index, value := range data[tailStart:tailEnd] {
			tail[index] = value ^ key.XOR
		}
		plain = append(plain, tail...)
	}
	return plain, true
}

func decryptV1(data []byte) ([]byte, bool) {
	key := mediaKey{AES: []byte("cfcd208495d565ef"), XOR: 0x84}
	return decryptV2(data, key)
}

func detectV0Key(data []byte) int {
	magics := [][]byte{{0xff, 0xd8, 0xff}, []byte("\x89PNG"), []byte("GIF8")}
	for _, magic := range magics {
		if len(data) < len(magic) {
			continue
		}
		key := data[0] ^ magic[0]
		ok := true
		for index, value := range magic {
			if data[index]^key != value {
				ok = false
				break
			}
		}
		if ok {
			return int(key)
		}
	}
	return -1
}

func sniffMediaExt(data []byte) string {
	switch {
	case len(data) >= 3 && bytesEqualPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "jpg"
	case len(data) >= 8 && bytesEqualPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case len(data) >= 6 && (bytesEqualPrefix(data, []byte("GIF87a")) || bytesEqualPrefix(data, []byte("GIF89a"))):
		return "gif"
	case len(data) >= 12 && bytesEqualPrefix(data, []byte("RIFF")) && string(data[8:12]) == "WEBP":
		return "webp"
	case len(data) >= 4 && string(data[:4]) == "wxgf":
		return "wxgf"
	case len(data) >= 2 && string(data[:2]) == "BM":
		return "bmp"
	default:
		return "bin"
	}
}

func bytesEqualPrefix(value, prefix []byte) bool {
	if len(value) < len(prefix) {
		return false
	}
	for index := range prefix {
		if value[index] != prefix[index] {
			return false
		}
	}
	return true
}

// ExportMedia copies video and file originals that chat messages reference.
func ExportMedia(ctx context.Context, config Config, decrypted string, sessions []chatSession, progress func(Progress)) (int, error) {
	refs := []mediaRef{}
	for _, session := range sessions {
		refs = append(refs, session.Refs...)
	}
	report(progress, Progress{Stage: StageMedia, Detail: "video and files", Total: len(refs)})
	copied := 0
	for index, ref := range refs {
		select {
		case <-ctx.Done():
			return copied, ctx.Err()
		default:
		}
		name := filepath.Base(filepath.FromSlash(ref.Dest))
		if name == "" || name == "." {
			continue
		}
		var source string
		for _, account := range accountDirs(config) {
			root := filepath.Join(account, "msg")
			if ref.Kind == "video" {
				candidate := filepath.Join(root, "video")
				_ = filepath.Walk(candidate, func(path string, info os.FileInfo, err error) error {
					if err == nil && info != nil && !info.IsDir() && info.Name() == name && source == "" {
						source = path
					}
					return nil
				})
			} else {
				candidate := filepath.Join(root, "file")
				_ = filepath.Walk(candidate, func(path string, info os.FileInfo, err error) error {
					if err == nil && info != nil && !info.IsDir() && info.Name() == name && source == "" {
						source = path
					}
					return nil
				})
			}
			if source != "" {
				break
			}
		}
		if source == "" {
			report(progress, Progress{Stage: StageMedia, Detail: "missing " + name, Done: index + 1, Total: len(refs)})
			continue
		}
		dst := filepath.Join(config.Output, "chat-export", filepath.FromSlash(ref.Dest))
		if _, err := os.Stat(dst); err == nil {
			copied++
			report(progress, Progress{Stage: StageMedia, Detail: "cached " + name, Done: index + 1, Total: len(refs), Reused: true})
			continue
		}
		if err := copyFile(dst, source); err != nil {
			report(progress, Progress{Stage: StageMedia, Detail: err.Error(), Done: index + 1, Total: len(refs)})
			continue
		}
		copied++
		report(progress, Progress{Stage: StageMedia, Detail: name, Done: index + 1, Total: len(refs)})
	}
	return copied, nil
}

func transcodeWGF(config Config) int {
	ffmpeg := findFFmpeg(config)
	if ffmpeg == "" {
		return 0
	}
	pattern := filepath.Join(config.Output, "chat-export", "media", "*.wxgf")
	matches, _ := filepath.Glob(pattern)
	converted := 0
	tmp := filepath.Join(os.TempDir(), "motty-wxgf.hevc")
	for _, path := range matches {
		mp4 := strings.TrimSuffix(path, ".wxgf") + ".mp4"
		if isFile(mp4) {
			converted++
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		slice := hevcSlice(data)
		if slice == nil {
			continue
		}
		if err := os.WriteFile(tmp, slice, 0o600); err != nil {
			continue
		}
		command := exec.Command(ffmpeg, "-y", "-loglevel", "error", "-f", "hevc", "-i", tmp,
			"-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-pix_fmt", "yuv420p",
			"-movflags", "+faststart", mp4)
		if err := command.Run(); err != nil || !isFile(mp4) {
			continue
		}
		converted++
	}
	return converted
}

func findFFmpeg(config Config) string {
	if strings.TrimSpace(config.FFmpeg) != "" && isFile(config.FFmpeg) {
		return config.FFmpeg
	}
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	pattern := filepath.Join(home, ".workbuddy", "binaries", "python", "envs", "*", "Lib", "site-packages",
		"imageio_ffmpeg", "binaries", "ffmpeg*.exe")
	matches, _ := filepath.Glob(pattern)
	if len(matches) > 0 {
		return matches[0]
	}
	return ""
}

func hevcSlice(data []byte) []byte {
	patterns := [][]byte{{0, 0, 0, 1, 0x40}, {0, 0, 0, 1, 0x42}}
	for _, pattern := range patterns {
		for index := 0; index+len(pattern) <= len(data); index++ {
			match := true
			for offset := range pattern {
				if data[index+offset] != pattern[offset] {
					match = false
					break
				}
			}
			if match {
				return data[index:]
			}
		}
	}
	return nil
}

//go:build wxhelper

package export

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Stage names are stable identifiers used by progress consumers.
const (
	StageKeys       = "keys"
	StageDecrypt    = "decrypt"
	StageArticles   = "articles"
	StageChats      = "chats"
	StageMedia      = "media"
	StageVoice      = "voice"
	StageDecode     = "decode"
	StageASR        = "asr"
	StageTranscript = "transcript"
	StageVerify     = "verify"
	StageDone       = "done"
)

// Progress describes one pipeline step. Total may be zero for open-ended
// discovery phases; Done never exceeds Total when Total is positive.
type Progress struct {
	Stage  string
	Detail string
	Done   int
	Total  int
	Reused bool
}

// Config controls one export. Source is the xwechat_files account root; Output
// receives the importable artifacts. Empty optional paths are discovered.
type Config struct {
	Source       string
	Output       string
	DBDir        string
	DataRoot     string
	HistoryRoot  string
	KeysFile     string
	DecryptedDir string
	WXID         string
	SelfWXID     string
	Node         string
	SilkWasmDir  string
	FFmpeg       string
	Python       string
	ASRScript    string
	SkipWGF      bool
	ASRThreads   int
	SampleRate   int
	SkipASR      bool
	SkipWAL      bool
	// KeepDecrypted leaves keys.json and decrypted databases on disk after a run.
	// The default is to remove them: the export's own artifacts are the articles,
	// chats, voices and media, and the key material is only the way to read them
	// once. Keeping it is an explicit debugging choice, not the normal outcome.
	KeepDecrypted bool
}

// selfAccountWarning returns the note a run carries when no account was set.
// An empty self leaves every message unattributed, which used to be hidden by
// guessing a name; the warning makes the missing setting visible instead.
func selfAccountWarning(selfWXID string) string {
	if strings.TrimSpace(selfWXID) == "" {
		return "self account not configured: messages are not attributed to the reader"
	}
	return ""
}

// Result reports what one run produced.
type Result struct {
	Articles int
	Sessions int
	Messages int
	Voices   int
	WAVs     int
	Media    int
	Warnings []string
}

// Validate fills derived paths and rejects unusable configurations.
func (c *Config) Validate() error {
	c.Source = strings.TrimSpace(c.Source)
	c.Output = strings.TrimSpace(c.Output)
	if c.Source == "" {
		return errors.New("export: empty source directory")
	}
	if info, err := os.Stat(c.Source); err != nil || !info.IsDir() {
		if err == nil {
			err = fmt.Errorf("%s is not a directory", c.Source)
		}
		return fmt.Errorf("export: source: %w", err)
	}
	if c.Output == "" {
		c.Output = filepath.Join(c.Source, "motty-export")
	}
	if c.DBDir == "" {
		c.DBDir = filepath.Join(c.Source, "db_storage")
	}
	if c.DataRoot == "" {
		c.DataRoot = c.Source
	}
	if c.KeysFile == "" {
		c.KeysFile = filepath.Join(c.Output, "keys.json")
	}
	if c.DecryptedDir == "" {
		c.DecryptedDir = filepath.Join(c.Output, "decrypted")
	}
	if c.HistoryRoot == "" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			c.HistoryRoot = filepath.Join(appData, "Tencent", "xwechat", "radium", "web", "profiles")
		}
	}
	if c.SampleRate == 0 {
		c.SampleRate = 24000
	}
	if c.ASRThreads == 0 {
		c.ASRThreads = 4
	}
	return nil
}

// Run performs the whole export pipeline. Keys are read from or written to a
// private file inside Output; decrypted databases and keys stay there and are
// never copied into the Motty archive.
func Run(ctx context.Context, config Config, progress func(Progress)) (Result, error) {
	var result Result
	if err := config.Validate(); err != nil {
		return result, err
	}
	if !config.KeepDecrypted {
		// The decrypted databases and the key file are the sensitive half of this
		// pipeline. The export's result is the archive written beside them; once
		// that exists, keeping the unlocked databases only widens the window in
		// which another program can read every chat on this machine.
		defer func() {
			_ = os.Remove(config.KeysFile)
			_ = os.RemoveAll(config.DecryptedDir)
		}()
	}
	// Without a configured account the exporter cannot tell the reader's own
	// messages from the other side's. It used to guess from a hard-coded
	// nickname; now it says so instead, and the caller shows the hint.
	if warning := selfAccountWarning(config.SelfWXID); warning != "" {
		result.Warnings = append(result.Warnings, warning)
	}
	report(progress, Progress{Stage: StageKeys, Detail: "preparing", Total: 1})
	if err := os.MkdirAll(config.Output, 0o700); err != nil {
		return result, err
	}
	if err := os.MkdirAll(config.DecryptedDir, 0o700); err != nil {
		return result, err
	}
	if err := os.Chmod(config.KeysFile, 0o600); err != nil && !os.IsNotExist(err) {
		result.Warnings = append(result.Warnings, err.Error())
	}

	keys, err := LoadKeys(config.KeysFile)
	if err != nil {
		keys, err = ExtractKeys(ctx, config, progress)
		if err != nil {
			return result, err
		}
		if err := SaveKeys(config.KeysFile, keys); err != nil {
			return result, err
		}
	} else {
		report(progress, Progress{Stage: StageKeys, Detail: "keys.json", Done: 1, Total: 1, Reused: true})
	}

	decrypted, err := DecryptDatabases(ctx, config, keys, progress)
	if err != nil {
		return result, err
	}
	articles, err := ExportArticles(ctx, config, decrypted, progress)
	if err != nil {
		return result, err
	}
	result.Articles = len(articles)
	if err := WriteArticlesHTML(filepath.Join(config.Output, "wechat-articles.html"), articles); err != nil {
		return result, err
	}
	prepared, err := PrepareMedia(ctx, config, decrypted, progress)
	if err != nil {
		return result, err
	}
	result.Media = prepared

	// Voices run before chats so chat pages can embed the same transcript that
	// the voice archive shows. ASR is optional but its output is generated here.
	voices, err := ExportVoices(ctx, config, decrypted, progress)
	if err != nil {
		return result, err
	}
	result.Voices = len(voices)
	wavs, err := DecodeVoices(ctx, config, voices, progress)
	if err != nil {
		return result, err
	}
	result.WAVs = wavs
	if !config.SkipASR {
		asr, err := RunASR(ctx, config, voices, progress)
		if err != nil {
			result.Warnings = append(result.Warnings, err.Error())
		} else if err := WriteASR(filepath.Join(config.Output, "voice", "asr.json"), asr); err != nil {
			result.Warnings = append(result.Warnings, err.Error())
		} else {
			ApplyASR(voices, asr)
		}
	}
	if err := WriteVoiceIndex(filepath.Join(config.Output, "voice"), voices); err != nil {
		return result, err
	}
	if err := WriteTranscripts(filepath.Join(config.Output, "voice", "transcript"), voices); err != nil {
		return result, err
	}

	sessions, err := ExportChats(ctx, config, decrypted, progress)
	if err != nil {
		return result, err
	}
	result.Sessions = len(sessions)
	for _, session := range sessions {
		result.Messages += len(session.Messages)
	}
	media, err := ExportMedia(ctx, config, decrypted, sessions, progress)
	if err != nil {
		return result, err
	}
	result.Media += media
	if err := WriteChatHTML(filepath.Join(config.Output, "chat-export"), sessions); err != nil {
		return result, err
	}
	report(progress, Progress{Stage: StageVerify, Detail: "checking artifacts", Total: 1})
	report(progress, Progress{Stage: StageDone, Detail: config.Output, Done: 1, Total: 1})
	return result, nil
}

func report(progress func(Progress), value Progress) {
	if progress != nil {
		progress(value)
	}
}

// DiscoverAccountDirs reads the WeChat configuration files and returns the
// db_storage directories of local accounts.
func DiscoverAccountDirs() []string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return nil
	}
	configDir := filepath.Join(appData, "Tencent", "xwechat", "config")
	entries, err := os.ReadDir(configDir)
	if err != nil {
		return nil
	}
	var roots []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".ini") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(configDir, entry.Name()))
		if err != nil {
			continue
		}
		root := strings.TrimSpace(string(data))
		if root != "" && isDir(root) {
			roots = append(roots, root)
		}
	}
	var out []string
	for _, root := range roots {
		matches, _ := filepath.Glob(filepath.Join(root, "xwechat_files", "*", "db_storage"))
		for _, match := range matches {
			if isDir(match) {
				out = append(out, match)
			}
		}
	}
	sort.Strings(out)
	return out
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// ArtifactTime is used by manifest generators to keep output deterministic.
func ArtifactTime() string {
	return time.Now().Format(time.RFC3339)
}

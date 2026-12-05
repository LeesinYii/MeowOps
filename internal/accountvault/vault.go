// Package accountvault keeps the account manager's logins in one local file
// sealed by a master password the reader chooses. The password is never written
// down, never sent anywhere, and every save derives a fresh nonce from the same
// Argon2id key. The file's readable header is authenticated with the ciphertext,
// so changing the salt or the cost parameters fails to open instead of opening
// something else.
//
// This is deliberately separate from the SSH password vault: that one is opened
// by the machine's secret store on demand, while this one asks the reader for
// its own password and stays locked until they give it.
package accountvault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	format  = "motty-account-vault"
	version = 1
	// MaxSize bounds the sealed file, so a crafted file cannot make Open read
	// unbounded data or ask the KDF for unbounded memory.
	MaxSize = 16 << 20
	// MinPasswordLength is the shortest master password the vault accepts.
	MinPasswordLength = 10
	// MaxEntries keeps a library a person can still scan and keeps saves fast.
	MaxEntries = 2000

	saltSize = 16
	keySize  = 32
)

// Errors callers act on; test with errors.Is.
var (
	ErrExists        = errors.New("accountvault: a vault already exists at this path")
	ErrNotVault      = errors.New("accountvault: not an account vault")
	ErrTooNew        = errors.New("accountvault: made by a newer version")
	ErrWrongPassword = errors.New("accountvault: wrong master password, or the file was changed")
	ErrWeakPassword  = errors.New("accountvault: the master password is too short")
	ErrLocked        = errors.New("accountvault: the vault is locked")
	ErrTooLarge      = errors.New("accountvault: the vault is too large")
	ErrFull          = errors.New("accountvault: the vault holds too many accounts")
	ErrInvalid       = errors.New("accountvault: an account needs a name")
)

// Entry is one login. Password is plaintext only in memory while the vault is
// unlocked; the sealed file holds nothing readable.
type Entry struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Username  string    `json:"username"`
	Password  string    `json:"password"`
	URL       string    `json:"url,omitempty"`
	Notes     string    `json:"notes,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Input is what the editor supplies. Timestamps and identity are the vault's.
type Input struct {
	Title    string
	Username string
	Password string
	URL      string
	Notes    string
}

type kdf struct {
	Name      string `json:"name"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
	Salt      []byte `json:"salt"`
}

type envelope struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	KDF     kdf    `json:"kdf"`
	Nonce   []byte `json:"nonce"`
	Data    []byte `json:"data"`
}

type payload struct {
	Entries []Entry `json:"entries"`
}

var defaultKDF = kdf{Name: "argon2id", Time: 3, MemoryKiB: 64 * 1024, Threads: 4}

// UseCheapKDFForTests makes new vaults cost milliseconds in test binaries. It
// changes only newly written headers; an existing file carries its own cost.
func UseCheapKDFForTests() {
	defaultKDF = kdf{Name: "argon2id", Time: 2, MemoryKiB: 64, Threads: 1}
}

func (params kdf) key(password string) []byte {
	return argon2.IDKey([]byte(password), params.Salt, params.Time, params.MemoryKiB, params.Threads, keySize)
}

func (file envelope) additional() []byte {
	text := fmt.Sprintf("%s/%d/%s/%d/%d/%d/", file.Format, file.Version,
		file.KDF.Name, file.KDF.Time, file.KDF.MemoryKiB, file.KDF.Threads)
	return append([]byte(text), file.KDF.Salt...)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Vault is one local account file and its in-memory state. It is safe for the
// window thread and for a short test goroutine, but no two window threads.
type Vault struct {
	path string

	mu      sync.Mutex
	key     []byte
	kdf     kdf
	entries []Entry
}

// Exists reports whether a vault file is present at path.
func Exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

// Create makes an empty vault under password. It refuses to overwrite a file
// already at path: a wrong path is cheaper to notice than a lost vault.
func Create(path, password string) (*Vault, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("accountvault: database path is empty")
	}
	if Exists(path) {
		return nil, ErrExists
	}
	if len(password) < MinPasswordLength {
		return nil, ErrWeakPassword
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("accountvault: make folder: %w", err)
	}
	params := defaultKDF
	params.Salt = make([]byte, saltSize)
	if _, err := rand.Read(params.Salt); err != nil {
		return nil, fmt.Errorf("accountvault: make salt: %w", err)
	}
	vault := &Vault{path: path, key: params.key(password), kdf: params}
	if err := vault.save(); err != nil {
		vault.Lock()
		return nil, err
	}
	return vault, nil
}

// Open unlocks a vault. The password and the file's readable header are both
// authenticated: a wrong password, a changed salt, and changed ciphertext all
// report ErrWrongPassword, so an attacker learns nothing from the distinction.
func Open(path, password string) (*Vault, error) {
	path = strings.TrimSpace(path)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("accountvault: read vault: %w", err)
	}
	if info.IsDir() {
		return nil, ErrNotVault
	}
	if info.Size() > MaxSize {
		return nil, ErrTooLarge
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("accountvault: read vault: %w", err)
	}
	var file envelope
	if err := json.Unmarshal(data, &file); err != nil || file.Format != format || file.Version < 1 {
		return nil, ErrNotVault
	}
	if file.Version > version {
		return nil, ErrTooNew
	}
	params := file.KDF
	if params.Name != "argon2id" || params.Time == 0 || params.Time > 16 || params.MemoryKiB < 8 ||
		params.MemoryKiB > 1<<20 || params.Threads == 0 || params.Threads > 16 || len(params.Salt) < 8 {
		return nil, ErrNotVault
	}
	key := params.key(password)
	gcm, err := newGCM(key)
	if err != nil || len(file.Nonce) != gcm.NonceSize() {
		return nil, ErrNotVault
	}
	plain, err := gcm.Open(nil, file.Nonce, file.Data, file.additional())
	if err != nil {
		return nil, ErrWrongPassword
	}
	var document payload
	if err := json.Unmarshal(plain, &document); err != nil {
		return nil, ErrNotVault
	}
	vault := &Vault{path: path, key: key, kdf: params, entries: document.Entries}
	vault.entries = normalizeEntries(vault.entries)
	return vault, nil
}

// Path is where the vault lives, for diagnostics.
func (vault *Vault) Path() string {
	if vault == nil {
		return ""
	}
	return vault.path
}

// Unlocked reports whether the key is in memory.
func (vault *Vault) Unlocked() bool {
	if vault == nil {
		return false
	}
	vault.mu.Lock()
	defer vault.mu.Unlock()
	return len(vault.key) > 0
}

// Lock drops the key and the plaintext entries. The file stays sealed.
func (vault *Vault) Lock() {
	if vault == nil {
		return
	}
	vault.mu.Lock()
	defer vault.mu.Unlock()
	for index := range vault.key {
		vault.key[index] = 0
	}
	vault.key = nil
	vault.entries = nil
}

// Entries returns a copy of the library, newest edit first. A locked vault
// returns none rather than pretending it holds an empty library.
func (vault *Vault) Entries() []Entry {
	if vault == nil {
		return nil
	}
	vault.mu.Lock()
	defer vault.mu.Unlock()
	if len(vault.key) == 0 {
		return nil
	}
	result := append([]Entry(nil), vault.entries...)
	sort.SliceStable(result, func(left, right int) bool {
		if !result[left].UpdatedAt.Equal(result[right].UpdatedAt) {
			return result[left].UpdatedAt.After(result[right].UpdatedAt)
		}
		return result[left].ID > result[right].ID
	})
	return result
}

// Add saves one account. The change is visible only after the new file is
// written; a failed disk write leaves the in-memory library as it was.
func (vault *Vault) Add(input Input) (Entry, error) {
	if vault == nil {
		return Entry{}, ErrLocked
	}
	vault.mu.Lock()
	defer vault.mu.Unlock()
	if len(vault.key) == 0 {
		return Entry{}, ErrLocked
	}
	if len(vault.entries) >= MaxEntries {
		return Entry{}, ErrFull
	}
	entry, err := normalizeInput(input)
	if err != nil {
		return Entry{}, err
	}
	now := time.Now()
	entry.ID = vault.nextID()
	entry.CreatedAt, entry.UpdatedAt = now, now
	next := append(append([]Entry(nil), vault.entries...), entry)
	if err := vault.commit(next); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Update rewrites an account's editable fields, keeping its id and creation
// stamp. A missing id is an error rather than a new account.
func (vault *Vault) Update(id int64, input Input) (Entry, error) {
	if vault == nil {
		return Entry{}, ErrLocked
	}
	vault.mu.Lock()
	defer vault.mu.Unlock()
	if len(vault.key) == 0 {
		return Entry{}, ErrLocked
	}
	entry, err := normalizeInput(input)
	if err != nil {
		return Entry{}, err
	}
	next := append([]Entry(nil), vault.entries...)
	for index := range next {
		if next[index].ID != id {
			continue
		}
		entry.ID = next[index].ID
		entry.CreatedAt = next[index].CreatedAt
		entry.UpdatedAt = time.Now()
		next[index] = entry
		if err := vault.commit(next); err != nil {
			return Entry{}, err
		}
		return entry, nil
	}
	return Entry{}, fmt.Errorf("accountvault: account %d is gone", id)
}

// Delete removes one account and writes the smaller file.
func (vault *Vault) Delete(id int64) error {
	if vault == nil {
		return ErrLocked
	}
	vault.mu.Lock()
	defer vault.mu.Unlock()
	if len(vault.key) == 0 {
		return ErrLocked
	}
	next := make([]Entry, 0, len(vault.entries))
	found := false
	for _, entry := range vault.entries {
		if entry.ID == id {
			found = true
			continue
		}
		next = append(next, entry)
	}
	if !found {
		return fmt.Errorf("accountvault: account %d is gone", id)
	}
	return vault.commit(next)
}

// commit replaces the in-memory library and writes it. The caller holds mu.
func (vault *Vault) commit(next []Entry) error {
	previous := vault.entries
	vault.entries = next
	if err := vault.save(); err != nil {
		vault.entries = previous
		return err
	}
	return nil
}

// save seals the current entries under the cached key. The caller holds mu.
func (vault *Vault) save() error {
	plain, err := json.Marshal(payload{Entries: vault.entries})
	if err != nil {
		return fmt.Errorf("accountvault: seal: %w", err)
	}
	if len(plain) > MaxSize {
		return ErrTooLarge
	}
	gcm, err := newGCM(vault.key)
	if err != nil {
		return fmt.Errorf("accountvault: seal: %w", err)
	}
	file := envelope{
		Format:  format,
		Version: version,
		KDF:     vault.kdf,
		Nonce:   make([]byte, gcm.NonceSize()),
	}
	if _, err := rand.Read(file.Nonce); err != nil {
		return fmt.Errorf("accountvault: nonce: %w", err)
	}
	file.Data = gcm.Seal(nil, file.Nonce, plain, file.additional())
	encoded, err := json.Marshal(file)
	if err != nil {
		return fmt.Errorf("accountvault: encode: %w", err)
	}
	if err := writeFile(vault.path, encoded); err != nil {
		return err
	}
	return nil
}

// writeFile writes a sealed file beside its destination, syncs it, and renames
// it into place. A crash leaves the old vault or the new one, never half a file.
func writeFile(path string, data []byte) error {
	folder := filepath.Dir(path)
	file, err := os.CreateTemp(folder, ".account-vault-*")
	if err != nil {
		return fmt.Errorf("accountvault: make temporary file: %w", err)
	}
	name := file.Name()
	defer os.Remove(name)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return fmt.Errorf("accountvault: protect temporary file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("accountvault: write: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("accountvault: sync: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("accountvault: close: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("accountvault: replace vault: %w", err)
	}
	return nil
}

func (vault *Vault) nextID() int64 {
	var highest int64
	for _, entry := range vault.entries {
		if entry.ID > highest {
			highest = entry.ID
		}
	}
	return highest + 1
}

func normalizeInput(input Input) (Entry, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return Entry{}, ErrInvalid
	}
	return Entry{
		Title:    clip(title, 200),
		Username: clip(strings.TrimSpace(input.Username), 200),
		Password: clip(input.Password, 1000),
		URL:      clip(strings.TrimSpace(input.URL), 2000),
		Notes:    clip(strings.TrimSpace(input.Notes), 4000),
	}, nil
}

func normalizeEntries(entries []Entry) []Entry {
	result := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.ID <= 0 || strings.TrimSpace(entry.Title) == "" {
			continue
		}
		entry.Title = clip(strings.TrimSpace(entry.Title), 200)
		entry.Username = clip(strings.TrimSpace(entry.Username), 200)
		entry.Password = clip(entry.Password, 1000)
		entry.URL = clip(strings.TrimSpace(entry.URL), 2000)
		entry.Notes = clip(strings.TrimSpace(entry.Notes), 4000)
		result = append(result, entry)
	}
	return result
}

func clip(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

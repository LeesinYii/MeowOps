//go:build wxhelper

package export

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/crypto/pbkdf2"
)

const (
	pageSize    = 4096
	keySize     = 32
	saltSize    = 16
	ivSize      = 16
	hmacSize    = 64
	reserveSize = 80
)

var sqliteHeader = []byte("SQLite format 3\x00")

// KeyInfo is one database entry in keys.json. EncKey stays hex encoded so
// accidental log output is bounded; callers must still treat it as secret.
type KeyInfo struct {
	EncKey string  `json:"enc_key"`
	Salt   string  `json:"salt,omitempty"`
	SizeMB float64 `json:"size_mb,omitempty"`
	DBDir  string  `json:"_db_dir,omitempty"`
}

type keyFile map[string]KeyInfo

// LoadKeys reads an existing key file. Metadata keys are ignored.
func LoadKeys(path string) (keyFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("export: keys: %w", err)
	}
	out := make(keyFile)
	for name, value := range raw {
		if strings.HasPrefix(name, "_") {
			continue
		}
		var info KeyInfo
		if err := json.Unmarshal(value, &info); err != nil || info.EncKey == "" {
			continue
		}
		out[name] = info
	}
	if len(out) == 0 {
		return nil, errors.New("export: keys file is empty")
	}
	return out, nil
}

// SaveKeys writes keys with owner-only permissions.
func SaveKeys(path string, keys keyFile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func (k keyFile) lookup(rel string) (KeyInfo, bool) {
	want := strings.ToLower(filepath.ToSlash(rel))
	for name, info := range k {
		if strings.ToLower(filepath.ToSlash(name)) == want {
			return info, true
		}
	}
	return KeyInfo{}, false
}

type dbFile struct {
	Rel   string
	Path  string
	Size  int64
	Salt  string
	Page1 []byte
}

func collectDBFiles(dir string) ([]dbFile, map[string][]string, error) {
	var files []dbFile
	bySalt := map[string][]string{}
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() || !strings.EqualFold(filepath.Ext(path), ".db") {
			return nil
		}
		if info.Size() < pageSize {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return nil
		}
		page1 := make([]byte, pageSize)
		_, err = io.ReadFull(file, page1)
		_ = file.Close()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		salt := hex.EncodeToString(page1[:saltSize])
		files = append(files, dbFile{Rel: rel, Path: path, Size: info.Size(), Salt: salt, Page1: page1})
		bySalt[salt] = append(bySalt[salt], rel)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Rel < files[j].Rel })
	return files, bySalt, nil
}

func verifyEncKey(encKey []byte, page1 []byte) bool {
	if len(encKey) != keySize || len(page1) < pageSize {
		return false
	}
	salt := page1[:saltSize]
	macSalt := make([]byte, saltSize)
	for index, value := range salt {
		macSalt[index] = value ^ 0x3A
	}
	macKey := pbkdf2.Key(encKey, macSalt, 2, keySize, sha512.New)
	mac := hmac.New(sha512.New, macKey)
	_, _ = mac.Write(page1[saltSize : pageSize-reserveSize+ivSize])
	_ = binary.Write(mac, binary.LittleEndian, uint32(1))
	return hmac.Equal(mac.Sum(nil), page1[pageSize-hmacSize:pageSize])
}

type sqlCipher4HMAC struct {
	hash.Hash
	key []byte
}

func (h *sqlCipher4HMAC) Sum(in []byte) []byte {
	return h.Hash.Sum(in)
}

func decryptPage(encKey []byte, page []byte, pageNumber uint32) ([]byte, error) {
	if len(page) != pageSize {
		return nil, fmt.Errorf("export: short database page: %d", len(page))
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}
	iv := page[pageSize-reserveSize : pageSize-reserveSize+ivSize]
	out := make([]byte, pageSize)
	if pageNumber == 1 {
		encrypted := page[saltSize : pageSize-reserveSize]
		if len(encrypted)%aes.BlockSize != 0 {
			return nil, errors.New("export: page 1 ciphertext is not block aligned")
		}
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out[saltSize:saltSize+len(encrypted)], encrypted)
		copy(out, sqliteHeader)
		copy(out[pageSize-reserveSize:], make([]byte, reserveSize))
		return out, nil
	}
	encrypted := page[:pageSize-reserveSize]
	if len(encrypted)%aes.BlockSize != 0 {
		return nil, errors.New("export: ciphertext is not block aligned")
	}
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, encrypted)
	copy(out[pageSize-reserveSize:], make([]byte, reserveSize))
	return out, nil
}

func decryptDatabase(src, dst string, encKey []byte) error {
	file, err := os.Open(src)
	if err != nil {
		return err
	}
	defer file.Close()
	page1 := make([]byte, pageSize)
	if _, err := io.ReadFull(file, page1); err != nil {
		return err
	}
	if !verifyEncKey(encKey, page1) {
		return errors.New("export: page 1 HMAC verification failed")
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	pages := int(info.Size() / pageSize)
	if info.Size()%pageSize != 0 {
		pages++
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	page := make([]byte, pageSize)
	for number := 1; number <= pages; number++ {
		read, err := io.ReadFull(file, page)
		if err == io.EOF {
			break
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return err
		}
		if read < pageSize {
			clear(page[read:])
		}
		plain, err := decryptPage(encKey, page, uint32(number))
		if err != nil {
			return err
		}
		if _, err := out.Write(plain); err != nil {
			return err
		}
	}
	return nil
}

// DecryptDatabases decrypts every database with a known key. WAL frames with
// a matching salt are merged into the decrypted copy; stale frames are dropped.
func DecryptDatabases(ctx context.Context, config Config, keys keyFile, progress func(Progress)) (string, error) {
	files, _, err := collectDBFiles(config.DBDir)
	if err != nil {
		return "", err
	}
	report(progress, Progress{Stage: StageDecrypt, Detail: "databases", Total: len(files)})
	done := 0
	for _, file := range files {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}
		info, ok := keys.lookup(file.Rel)
		if !ok || info.EncKey == "" {
			done++
			report(progress, Progress{Stage: StageDecrypt, Detail: "no key: " + file.Rel, Done: done, Total: len(files)})
			continue
		}
		encKey, err := hex.DecodeString(info.EncKey)
		if err != nil || len(encKey) != keySize {
			done++
			report(progress, Progress{Stage: StageDecrypt, Detail: "bad key: " + file.Rel, Done: done, Total: len(files)})
			continue
		}
		out := filepath.Join(config.DecryptedDir, filepath.FromSlash(file.Rel))
		if err := decryptDatabase(file.Path, out, encKey); err != nil {
			done++
			report(progress, Progress{Stage: StageDecrypt, Detail: err.Error(), Done: done, Total: len(files)})
			continue
		}
		if !config.SkipWAL {
			if err := mergeWAL(file.Path, out, encKey); err != nil {
				report(progress, Progress{Stage: StageDecrypt, Detail: "wal: " + err.Error(), Done: done, Total: len(files)})
			}
		}
		done++
		report(progress, Progress{Stage: StageDecrypt, Detail: file.Rel, Done: done, Total: len(files)})
	}
	return config.DecryptedDir, nil
}

func mergeWAL(dbPath, outPath string, encKey []byte) error {
	walPath := dbPath + "-wal"
	data, err := os.ReadFile(walPath)
	if err != nil || len(data) < 32+24+pageSize {
		return nil
	}
	if binary.BigEndian.Uint32(data[8:12]) != pageSize {
		return errors.New("unexpected WAL page size")
	}
	headerSalt := data[16:24]
	plain, err := os.ReadFile(outPath)
	if err != nil {
		return err
	}
	frameSize := 24 + pageSize
	finalSize := 0
	for offset := 32; offset+frameSize <= len(data); offset += frameSize {
		frame := data[offset : offset+frameSize]
		if !hmac.Equal(frame[8:16], headerSalt) {
			continue
		}
		pageNumber := binary.BigEndian.Uint32(frame[0:4])
		if pageNumber == 0 {
			continue
		}
		decrypted, err := decryptPage(encKey, frame[24:], pageNumber)
		if err != nil {
			continue
		}
		need := int(pageNumber) * pageSize
		for len(plain) < need {
			plain = append(plain, 0)
		}
		copy(plain[(int(pageNumber)-1)*pageSize:need], decrypted)
		if size := binary.BigEndian.Uint32(frame[4:8]); size > 0 {
			finalSize = int(size)
		}
	}
	if finalSize > 0 && finalSize*pageSize <= len(plain) {
		plain = plain[:finalSize*pageSize]
	}
	return os.WriteFile(outPath, plain, 0o600)
}

// DeriveKeysFromPassphrase is the fallback when a passphrase was captured by
// an external tool. Every candidate is verified against page 1 before use.
func DeriveKeysFromPassphrase(ctx context.Context, dbDir string, passphrase []byte, progress func(Progress)) (keyFile, error) {
	files, salts, err := collectDBFiles(dbDir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(salts))
	for salt := range salts {
		names = append(names, salt)
	}
	sort.Strings(names)
	keys := make(keyFile)
	for index, saltHex := range names {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		salt, err := hex.DecodeString(saltHex)
		if err != nil {
			continue
		}
		key := pbkdf2.Key(passphrase, salt, 256000, keySize, sha512.New)
		for _, file := range files {
			if file.Salt == saltHex && verifyEncKey(key, file.Page1) {
				keys[file.Rel] = KeyInfo{EncKey: hex.EncodeToString(key), Salt: saltHex, SizeMB: float64(file.Size) / 1024 / 1024}
				break
			}
		}
		report(progress, Progress{Stage: StageKeys, Detail: "PBKDF2", Done: index + 1, Total: len(names)})
	}
	return keys, nil
}

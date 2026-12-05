package accountvault

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	UseCheapKDFForTests()
	os.Exit(m.Run())
}

func TestCreateAddRevealAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.vault")
	vault, err := Create(path, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	first, err := vault.Add(Input{
		Title: "GitHub", Username: "meow@example.com", Password: "s3cret-token",
		URL: "https://github.com", Notes: "work account",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != 1 {
		t.Fatalf("id = %d, want 1", first.ID)
	}
	if entries := vault.Entries(); len(entries) != 1 || entries[0].Password != "s3cret-token" {
		t.Fatalf("entries = %+v", entries)
	}

	// The sealed file must not contain the password or the account name.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("s3cret-token")) || bytes.Contains(raw, []byte("GitHub")) {
		t.Fatal("the sealed file exposes plaintext account material")
	}
	if bytes.Contains(raw, []byte("correct horse battery")) {
		t.Fatal("the sealed file exposes the master password")
	}

	vault.Lock()
	if vault.Unlocked() {
		t.Fatal("Lock left the vault unlocked")
	}
	if entries := vault.Entries(); len(entries) != 0 {
		t.Fatalf("locked vault returned %d entries", len(entries))
	}
	if _, err := vault.Add(Input{Title: "After lock"}); !errors.Is(err, ErrLocked) {
		t.Fatalf("Add after lock = %v, want ErrLocked", err)
	}

	if _, err := Open(path, "wrong password"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password = %v, want ErrWrongPassword", err)
	}
	reopened, err := Open(path, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	entries := reopened.Entries()
	if len(entries) != 1 || entries[0].Password != "s3cret-token" || entries[0].Username != "meow@example.com" {
		t.Fatalf("reopened entries = %+v", entries)
	}

	updated, err := reopened.Update(first.ID, Input{
		Title: "GitHub work", Username: "meow@example.com", Password: "rotated-token",
		URL: "https://github.com", Notes: "rotated",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.CreatedAt.IsZero() || updated.UpdatedAt.Before(updated.CreatedAt) {
		t.Fatalf("timestamps = created %v updated %v", updated.CreatedAt, updated.UpdatedAt)
	}
	if err := reopened.Delete(first.ID); err != nil {
		t.Fatal(err)
	}
	if entries := reopened.Entries(); len(entries) != 0 {
		t.Fatalf("after delete = %+v", entries)
	}
}

func TestCreateRefusesShortPasswordAndOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.vault")
	if _, err := Create(path, "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("short password = %v, want ErrWeakPassword", err)
	}
	if _, err := Create(path, "long enough password"); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(path, "another password"); !errors.Is(err, ErrExists) {
		t.Fatalf("second create = %v, want ErrExists", err)
	}
}

func TestChangingTheHeaderFailsToOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.vault")
	if _, err := Create(path, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file envelope
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	file.KDF.Time++
	changed, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, "correct horse battery"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("changed header = %v, want authentication failure", err)
	}
}

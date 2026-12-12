package credentials

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	store := NewFile(path)

	if _, err := store.Get("token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing = %v, want ErrNotFound", err)
	}
	if err := store.Set("token", "secret-value"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	value, err := store.Get("token")
	if err != nil || value != "secret-value" {
		t.Fatalf("Get() = %q, %v", value, err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}

	reopened := NewFile(path)
	value, err = reopened.Get("token")
	if err != nil || value != "secret-value" {
		t.Fatalf("reopen Get() = %q, %v", value, err)
	}

	if err := reopened.Delete("token"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := reopened.Get("token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete = %v, want ErrNotFound", err)
	}
}

func TestFileStoreKeepsOtherKeys(t *testing.T) {
	store := NewFile(filepath.Join(t.TempDir(), "credentials.json"))
	if err := store.Set("a", "1"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("b", "2"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete("a"); err != nil {
		t.Fatal(err)
	}
	value, err := store.Get("b")
	if err != nil || value != "2" {
		t.Fatalf("Get(b) = %q, %v", value, err)
	}
}

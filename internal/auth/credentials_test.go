package auth

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type failingStore struct{}

func (failingStore) Get(string, string) (string, error) { return "", errors.New("keyring unavailable") }
func (failingStore) Set(string, string, string) error   { return errors.New("keyring unavailable") }
func (failingStore) Delete(string, string) error        { return errors.New("keyring unavailable") }

func newFallbackStore(t *testing.T) (persistentStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nested", "credentials")
	store := persistentStore{
		keyring: failingStore{},
		path:    func() (string, error) { return path, nil },
	}
	return store, path
}

func TestPersistentStoreFallsBackToRestrictedFile(t *testing.T) {
	store, path := newFallbackStore(t)

	if err := store.Set(keyringService, keyringUser, "secret-token"); err != nil {
		t.Fatalf("Set failed: %v", err)
	}

	got, err := store.Get(keyringService, keyringUser)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got != "secret-token" {
		t.Fatalf("Get() = %q, want secret-token", got)
	}

	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("credential file mode = %o, want 600", perm)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0700 {
		t.Fatalf("credential directory mode = %o, want 700", perm)
	}
}

func TestPersistentStorePrefersKeyring(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(path, []byte("file-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := persistentStore{
		keyring: &memoryStore{token: "keyring-token"},
		path:    func() (string, error) { return path, nil },
	}

	got, err := store.Get(keyringService, keyringUser)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got != "keyring-token" {
		t.Fatalf("Get() = %q, want keyring-token", got)
	}

	if err := store.Set(keyringService, keyringUser, "new-token"); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "file-token" {
		t.Fatalf("keyring write leaked to the fallback file: %q", data)
	}
}

func TestPersistentStoreDeletesFallbackFile(t *testing.T) {
	store, path := newFallbackStore(t)
	if err := store.Set(keyringService, keyringUser, "secret-token"); err != nil {
		t.Fatalf("Set failed: %v", err)
	}

	if err := store.Delete(keyringService, keyringUser); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("credential file still present: %v", err)
	}
	// Deleting twice must stay a no-op so logout is idempotent.
	if err := store.Delete(keyringService, keyringUser); err != nil {
		t.Fatalf("second Delete failed: %v", err)
	}
}

func TestPersistentStoreReportsMissingFile(t *testing.T) {
	store, _ := newFallbackStore(t)
	if _, err := store.Get(keyringService, keyringUser); err == nil {
		t.Fatal("expected an error when neither keyring nor file holds a token")
	}
}

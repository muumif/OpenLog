package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/muumif/openlog/internal/secret"
)

// countingStore records calls to a memory store and can refuse writes.
type countingStore struct {
	*secret.Memory
	sets, deletes int
	refuse        bool
}

func (c *countingStore) Set(account, s string) error {
	c.sets++
	if c.refuse {
		return errors.New("keychain locked")
	}
	return c.Memory.Set(account, s)
}

func (c *countingStore) Delete(account string) error {
	c.deletes++
	return c.Memory.Delete(account)
}

// useStore makes a fresh store the credential store for one test.
func useStore(t *testing.T) *countingStore {
	t.Helper()
	st := &countingStore{Memory: secret.NewMemory()}
	old := Secrets
	Secrets = st
	knownMu.Lock()
	known = map[string]string{}
	knownMu.Unlock()
	t.Cleanup(func() { Secrets = old })
	return st
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestPasswordInKeychain checks that the lookup password goes to the
// credential store, never to settings.json, comes back on Load, is only
// written when it changes, and is removed when cleared.
func TestPasswordInKeychain(t *testing.T) {
	st := useStore(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Defaults()
	s.Lookup.Service, s.Lookup.User, s.Lookup.Password = "qrz", "ES5TV", "s3cret-pw"
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if txt := fileText(t, path); strings.Contains(txt, "s3cret-pw") || strings.Contains(txt, `"password"`) {
		t.Errorf("settings.json holds the password:\n%s", txt)
	}
	if pw, _ := st.Get("lookup:qrz:ES5TV"); pw != "s3cret-pw" {
		t.Errorf("keychain holds %q", pw)
	}
	got, err := Load(path)
	if err != nil || got.Lookup.Password != "s3cret-pw" {
		t.Fatalf("Load: password %q, %v", got.Lookup.Password, err)
	}

	// Saving other changes does not touch the keychain.
	got.WorldMap.Zoom = 2
	for range 5 {
		if err := Save(path, got); err != nil {
			t.Fatal(err)
		}
	}
	if st.sets != 1 || st.deletes != 0 {
		t.Errorf("keychain written %d times, deleted %d, for one password", st.sets, st.deletes)
	}

	// A new password replaces the old one; a cleared one is removed.
	got.Lookup.Password = "n3w-pw"
	Save(path, got)
	if pw, _ := st.Get("lookup:qrz:ES5TV"); pw != "n3w-pw" || st.sets != 2 {
		t.Errorf("after a change the keychain holds %q (%d writes)", pw, st.sets)
	}
	got.Lookup.Password = ""
	Save(path, got)
	if _, err := st.Get("lookup:qrz:ES5TV"); !errors.Is(err, secret.ErrNotFound) {
		t.Errorf("cleared password still in the keychain: %v", err)
	}
}

// TestPasswordMovedFromFile checks that a cleartext password written by
// an earlier version is moved to the keychain and removed from the file.
func TestPasswordMovedFromFile(t *testing.T) {
	st := useStore(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"lookup": {"service": "hamqth", "user": "ES5TV", "password": "old-clear"}, "world_map": {"zoom": 1.5}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.Lookup.Password != "old-clear" || s.WorldMap.Zoom != 1.5 {
		t.Fatalf("Load: %+v %v", s.Lookup, err)
	}
	if strings.Contains(fileText(t, path), "old-clear") {
		t.Error("cleartext password left in settings.json")
	}
	if pw, _ := st.Get("lookup:hamqth:ES5TV"); pw != "old-clear" {
		t.Errorf("keychain holds %q", pw)
	}
}

// TestKeychainRefuses checks that a password the keychain does not take
// is never written to the file instead: the other settings are saved and
// the error says so. A cleartext file is then left as it was.
func TestKeychainRefuses(t *testing.T) {
	st := useStore(t)
	st.refuse = true
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Defaults()
	s.Lookup.Service, s.Lookup.User, s.Lookup.Password = "qrz", "ES5TV", "s3cret-pw"
	s.WorldMap.Zoom = 2
	err := Save(path, s)
	if !errors.Is(err, ErrSecretNotStored) {
		t.Errorf("Save error %v, want ErrSecretNotStored", err)
	}
	if txt := fileText(t, path); strings.Contains(txt, "s3cret-pw") || !strings.Contains(txt, `"zoom": 2`) {
		t.Errorf("settings.json after a refused password:\n%s", txt)
	}
	if err := Save(path, s); err != nil {
		t.Errorf("second save reported the refusal again: %v", err)
	}

	legacy := `{"lookup": {"service": "qrz", "user": "ES5TV", "password": "old-clear"}}`
	os.WriteFile(path, []byte(legacy), 0o600)
	if got, err := Load(path); err != nil || got.Lookup.Password != "old-clear" {
		t.Errorf("Load with a refusing keychain: %q %v", got.Lookup.Password, err)
	}
	if !strings.Contains(fileText(t, path), "old-clear") {
		t.Error("file rewritten although the password could not be moved")
	}
}

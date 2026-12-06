// Package secret keeps passwords in the operating system's credential
// store: the macOS Keychain, the Windows Credential Manager or the Secret
// Service (GNOME Keyring, KWallet) on Linux. They are encrypted there and
// never written to OpenLog's own files.
package secret

import (
	"errors"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"
)

// Service is the name OpenLog's entries carry in the credential store.
const Service = "OpenLog"

// ErrNotFound is returned when the store has no entry for an account.
var ErrNotFound = errors.New("no saved password")

// Store keeps one secret per account.
type Store interface {
	Get(account string) (string, error)
	Set(account, secret string) error
	Delete(account string) error
}

// System returns the operating system's credential store. In test
// binaries it returns a fresh in-memory store, so tests never touch the
// user's keychain.
func System() Store {
	if testing.Testing() {
		return NewMemory()
	}
	return keyringStore{}
}

// keyringStore is the operating system's credential store.
type keyringStore struct{}

func (keyringStore) Get(account string) (string, error) {
	s, err := keyring.Get(Service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	return s, err
}

func (keyringStore) Set(account, secret string) error { return keyring.Set(Service, account, secret) }

func (keyringStore) Delete(account string) error {
	if err := keyring.Delete(Service, account); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

// Memory is a Store in memory, for tests.
type Memory struct {
	mu sync.Mutex
	m  map[string]string
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory { return &Memory{m: map[string]string{}} }

func (s *Memory) Get(account string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[account]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (s *Memory) Set(account, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[account] = secret
	return nil
}

func (s *Memory) Delete(account string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, account)
	return nil
}

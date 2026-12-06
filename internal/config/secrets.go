package config

import (
	"errors"
	"fmt"
	"log"
	"sync"

	"github.com/muumif/openlog/internal/secret"
)

// Secrets is where the passwords in Settings are kept instead of
// settings.json: the system's credential store (an in-memory one in
// tests). Settings hold them only in memory.
var Secrets = secret.System()

// ErrSecretNotStored is returned by Save when the settings were written
// but a password could not be put in the credential store; it is then
// not saved anywhere and has to be entered again after a restart.
var ErrSecretNotStored = errors.New("password not saved")

// known is what Secrets holds per account as far as this process has
// read or written it, so that saving settings (which happens often, e.g.
// for every map zoom step) only reaches the credential store when a
// password has changed.
var (
	knownMu sync.Mutex
	known   = map[string]string{}
)

// lookupAccount is the credential store account of the QRZ.com / HamQTH
// password, e.g. "lookup:qrz:ES5TV", or "" without a service or user.
func lookupAccount(s Settings) string {
	if s.Lookup.User == "" || s.Lookup.Service == "" || s.Lookup.Service == "none" {
		return ""
	}
	return "lookup:" + s.Lookup.Service + ":" + s.Lookup.User
}

// loadSecrets fills the passwords of s from the credential store. A
// password still in the file (written by an earlier version) is moved
// there; moved reports that, so the file can be rewritten without it.
func loadSecrets(s *Settings) (moved bool) {
	acct := lookupAccount(*s)
	if acct == "" {
		return false
	}
	if pw := s.Lookup.Password; pw != "" {
		if err := Secrets.Set(acct, pw); err != nil {
			log.Printf("settings: the lookup password stays in settings.json, the credential store is not available: %v", err)
			return false
		}
		remember(acct, pw)
		return true
	}
	pw, err := Secrets.Get(acct)
	switch {
	case err == nil:
		s.Lookup.Password = pw
		remember(acct, pw)
	case errors.Is(err, secret.ErrNotFound):
		remember(acct, "")
	default:
		log.Printf("settings: reading the lookup password: %v", err)
	}
	return false
}

// saveSecrets puts changed passwords of s in the credential store and
// removes cleared ones.
func saveSecrets(s Settings) error {
	acct := lookupAccount(s)
	if acct == "" {
		return nil
	}
	pw := s.Lookup.Password
	knownMu.Lock()
	old, seen := known[acct]
	knownMu.Unlock()
	switch {
	case seen && pw == old, !seen && pw == "":
		return nil // unchanged, or nothing to store and nothing known to remove
	case pw == "":
		remember(acct, "")
		return Secrets.Delete(acct)
	}
	remember(acct, pw) // also on failure: the error is reported once, not on every save
	if err := Secrets.Set(acct, pw); err != nil {
		return fmt.Errorf("%w: the system keychain did not accept the QRZ.com / HamQTH password (%v); it is used until OpenLog closes", ErrSecretNotStored, err)
	}
	return nil
}

func remember(acct, pw string) {
	knownMu.Lock()
	known[acct] = pw
	knownMu.Unlock()
}

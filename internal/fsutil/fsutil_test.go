package fsutil

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteAndCopy(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := WriteFileAt(a, []byte("one"), 0o600, at); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(a, []byte("two"), 0o600); err != nil { // replaces
		t.Fatal(err)
	}
	if err := CopyFile(a, b, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(b)
	if err != nil || string(got) != "two" {
		t.Fatalf("copy %q, %v", got, err)
	}
	if fi, _ := os.Stat(a); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if err := WriteFileAt(b, []byte("x"), 0o644, at); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(b); !fi.ModTime().Equal(at) {
		t.Errorf("mod time %v", fi.ModTime())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("temporary files left: %v", entries)
	}
	if err := WriteFile(filepath.Join(dir, "missing", "c"), nil, 0o644); err == nil {
		t.Error("write into a missing folder succeeded")
	}
}

package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLogOfPreviousRunKept: a start keeps the log of the run before.
func TestLogOfPreviousRunKept(t *testing.T) {
	dir := t.TempDir()
	defer log.SetOutput(log.Writer())
	for _, run := range []string{"first", "second", "third"} {
		logToFile(filepath.Join(dir, "server.json"))
		log.Print(run)
		log.Writer().(*os.File).Close()
	}
	for name, want := range map[string]string{"openlog-server.log": "third", "openlog-server.old.log": "second"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.HasSuffix(strings.TrimSpace(string(b)), want) {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
}

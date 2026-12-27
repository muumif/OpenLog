package web

import (
	"os"
	"regexp"
	"testing"
)

// TestPageEscapesValues: a value put straight between tags in app.js goes
// through esc; other stations choose their operator names, for example.
func TestPageEscapesValues(t *testing.T) {
	js, err := os.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`<(td|th|b|span|option|label)[^<>]*>\$\{[a-zA-Z_.]+\}`).FindAll(js, -1) {
		t.Errorf("not escaped: %s", m)
	}
}

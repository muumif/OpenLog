package desktop

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/update"
)

// TestUpdateNotice shows a newer release on the log chooser, also on a
// chooser built after the check, and the Help → Check for updates answers.
func TestUpdateNotice(t *testing.T) {
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme()) // the test theme lacks bold monospace
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }

	noteText := func() string {
		if u.chooser == nil || len(u.chooser.updateNote.Objects) == 0 {
			return ""
		}
		return u.chooser.updateNote.Objects[0].(*fyne.Container).Objects[0].(*widget.Label).Text
	}
	u.showChooser()
	if noteText() != "" {
		t.Fatal("update note before any check")
	}
	u.announceUpdate(update.Release{Version: "99.0.0", URL: "https://example.org"})
	if !strings.Contains(noteText(), "99.0.0 is available") {
		t.Errorf("chooser note %q", noteText())
	}
	u.showChooser() // rebuilt: the note stays
	if !strings.Contains(noteText(), "99.0.0") {
		t.Errorf("rebuilt chooser note %q", noteText())
	}

	for _, tc := range []struct {
		res update.Result
		err error
	}{
		{update.Result{Current: "1.0.0", Latest: update.Release{Version: "1.0.0"}}, nil},
		{update.Result{Current: "1.0.0", Latest: update.Release{Version: "1.1.0", Notes: strings.Repeat("x", 3000)}, Newer: true}, nil},
		{update.Result{}, errors.New("offline")},
	} {
		u.showUpdateResult(tc.res, tc.err)
		if u.Window.Canvas().Overlays().Top() == nil {
			t.Errorf("%+v %v: no dialog", tc.res, tc.err)
		}
		u.Window.Canvas().Overlays().Remove(u.Window.Canvas().Overlays().Top())
	}
}

// TestReleaseNotes renders release notes as written by
// scripts/release-notes.sh: headings and commit links, not raw Markdown,
// and long notes cut at a line break.
func TestReleaseNotes(t *testing.T) {
	test.NewTempApp(t)
	line := "- feat: add the Baltic Contest ([72f5f14](https://github.com/muumif/openlog/commit/72f5f14))\n"
	notes := "## Features\n\n" + line + "\n## Other changes\n\n- ci: release notes\n"
	r := releaseNotes(notes)
	text := r.String()
	if strings.Contains(text, "##") || strings.Contains(text, "](") || !strings.Contains(text, "Features") {
		t.Errorf("raw Markdown shown: %q", text)
	}
	links := 0
	var walk func([]widget.RichTextSegment)
	walk = func(segs []widget.RichTextSegment) {
		for _, s := range segs {
			switch s := s.(type) {
			case *widget.HyperlinkSegment:
				if s.Text == "72f5f14" {
					links++
				}
			case *widget.ListSegment:
				walk(s.Items)
			case *widget.ParagraphSegment:
				walk(s.Texts)
			}
		}
	}
	walk(r.Segments)
	if links != 1 {
		t.Errorf("commit link not rendered: %#v", r.Segments)
	}

	long := releaseNotes("## Features\n\n" + strings.Repeat(line, 40)).String()
	if !strings.HasSuffix(long, "…") || strings.Contains(long, "](") || strings.Count(long, "Baltic") >= 40 {
		t.Errorf("long notes not cut at a line: %q", long[max(0, len(long)-200):])
	}
	if got := releaseNotes("  ").String(); got != "No release notes." {
		t.Errorf("empty notes: %q", got)
	}
}

package desktop

import (
	"context"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/update"
)

// updateTimeout bounds one update check.
const updateTimeout = 20 * time.Second

// checkUpdateAtStart asks in the background whether a newer release is
// out (setting check_updates) and announces one without interrupting
// logging: a notice on the log chooser, the status line in the log view.
// Failures (offline) are only logged.
func (u *UI) checkUpdateAtStart() {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	res, err := u.Manager.CheckUpdate(ctx, false)
	if err != nil {
		log.Print(err)
		return
	}
	if res.Newer {
		fyne.Do(func() { u.announceUpdate(res.Latest) })
	}
}

// announceUpdate remembers the newer release and shows it in the
// current screen.
func (u *UI) announceUpdate(rel update.Release) {
	u.release = &rel
	switch {
	case u.chooser != nil:
		u.chooser.showUpdateNote(rel)
	case u.view != nil:
		u.view.entry.setStatus(AppName + " " + rel.Version + " is available: Help → Check for updates")
	}
}

// showUpdateNote puts the newer release, with a download button, at the
// top of the log chooser.
func (c *chooser) showUpdateNote(rel update.Release) {
	msg := widget.NewLabel(AppName + " " + rel.Version + " is available (this is " + export.ProgramVersion + ").")
	get := widget.NewButton("Download…", func() { c.u.openURL(rel.URL) })
	get.Importance = widget.HighImportance
	c.updateNote.Objects = []fyne.CanvasObject{container.NewHBox(msg, get)}
	c.updateNote.Refresh()
}

// checkUpdates is Help → Check for updates: asks GitHub now and says
// whether a newer release is out, with its notes and a download button.
func (u *UI) checkUpdates() {
	u.runTask(func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
		defer cancel()
		res, err := u.Manager.CheckUpdate(ctx, true)
		fyne.Do(func() { u.showUpdateResult(res, err) })
	})
}

// maxNotes bounds the release notes shown in the update dialog.
const maxNotes = 2000

// releaseNotes renders a release's Markdown notes (headings, lists,
// links to the commits), cut at a line break after maxNotes bytes.
func releaseNotes(notes string) *widget.RichText {
	notes = strings.TrimSpace(notes)
	if len(notes) > maxNotes {
		cut := strings.LastIndexByte(notes[:maxNotes], '\n')
		if cut <= 0 {
			cut = maxNotes
			for cut > 0 && !utf8.RuneStart(notes[cut]) {
				cut--
			}
		}
		notes = strings.TrimSpace(notes[:cut]) + "\n\n…"
	}
	if notes == "" {
		notes = "No release notes."
	}
	body := widget.NewRichTextFromMarkdown(notes)
	body.Wrapping = fyne.TextWrapWord
	return body
}

func (u *UI) showUpdateResult(res update.Result, err error) {
	if err != nil {
		u.showError(err)
		return
	}
	refocus := func() {
		if u.view != nil {
			u.view.entry.focusCall()
		}
	}
	if !res.Newer {
		d := dialog.NewInformation("Check for updates", AppName+" "+res.Current+" is the latest version.", u.Window)
		d.SetOnClosed(refocus)
		d.Show()
		return
	}
	u.announceUpdate(res.Latest)
	head := widget.NewLabelWithStyle(AppName+" "+res.Latest.Version+" is available. This is "+res.Current+".",
		fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	scroll := container.NewVScroll(releaseNotes(res.Latest.Notes))
	scroll.SetMinSize(fyne.NewSize(520, 260))
	dialog.ShowCustomConfirm("Check for updates", "Download…", "Later", container.NewBorder(head, nil, nil, nil, scroll),
		func(ok bool) {
			if ok {
				u.openURL(res.Latest.URL)
			}
			refocus()
		}, u.Window)
}

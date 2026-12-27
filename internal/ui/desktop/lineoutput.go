package desktop

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// LineOutput shows a feed of text lines, such as a cluster node's
// output, scrolled to the newest. Only the visible lines are laid out: a
// label lays out all of them at every change, which takes longer than
// the lines of a skimmer feed (RBN) are apart. Callers with a fast feed
// also coalesce their updates.
type LineOutput struct{ widget.TextGrid }

// NewLineOutput makes an empty output.
func NewLineOutput() *LineOutput {
	o := &LineOutput{}
	o.Scroll = fyne.ScrollBoth
	o.ExtendBaseWidget(o)
	return o
}

// SetLines shows lines and scrolls to the last one.
func (o *LineOutput) SetLines(lines []string) {
	o.MinSize() // makes the renderer, without which ScrollToBottom panics
	o.SetText(strings.Join(lines, "\n"))
	o.ScrollToBottom()
}

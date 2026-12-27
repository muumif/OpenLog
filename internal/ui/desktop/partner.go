package desktop

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
)

// partnerLine is the line between the log and the entry line that shows
// the call being typed at each partner station, the stations the network
// server paired with this one: "P: RUN2 W1AW". It is hidden when there is
// no partner.
type partnerLine struct {
	v    *logView
	text *widget.RichText
	list func() []app.PartnerCall // the partners now; a hook for tests
}

func newPartnerLine(v *logView) *partnerLine {
	p := &partnerLine{v: v, text: widget.NewRichText(), list: v.st.Partners}
	p.text.Hide()
	return p
}

// refresh shows what the partners are typing now.
func (p *partnerLine) refresh() {
	partners := p.list()
	if len(partners) == 0 {
		if p.text.Visible() {
			p.text.Hide()
			p.v.logArea.Refresh()
		}
		return
	}
	style := func(c fyne.ThemeColorName, ts fyne.TextStyle) widget.RichTextStyle {
		st := widget.RichTextStyleInline
		st.ColorName, st.TextStyle = c, ts
		return st
	}
	segs := []widget.RichTextSegment{&widget.TextSegment{Text: "P:", Style: style(theme.ColorNamePrimary, fyne.TextStyle{Bold: true})}}
	for _, pc := range partners {
		segs = append(segs, &widget.TextSegment{Text: "  " + pc.Station + " ", Style: style(theme.ColorNamePlaceHolder, fyne.TextStyle{Monospace: true})})
		switch {
		case !pc.Online:
			segs = append(segs, &widget.TextSegment{Text: "offline", Style: style(theme.ColorNamePlaceHolder, fyne.TextStyle{Italic: true})})
		case pc.Call == "":
			segs = append(segs, &widget.TextSegment{Text: "—", Style: style(theme.ColorNamePlaceHolder, fyne.TextStyle{Monospace: true})})
		default:
			segs = append(segs, &widget.TextSegment{Text: pc.Call, Style: style(theme.ColorNameForeground, fyne.TextStyle{Monospace: true, Bold: true})})
		}
	}
	p.text.Segments = segs
	shown := p.text.Visible()
	p.text.Show()
	p.text.Refresh()
	if !shown {
		p.v.logArea.Refresh()
	}
}

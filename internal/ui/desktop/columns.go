package desktop

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/qso"
)

// column is one column of the log and of the entry line beneath it.
type column struct {
	ID    string // qso, freq, band, mode, period, time, call, sent, nr, rcv, RCVD…RECINFO3, pts, mult, az
	Title string
	Width float32
	Gap   float32 // extra space before the column, separating column groups
}

// Gaps between the column groups: call | exchange | score.
const (
	exchangeGap = 28
	scoreGap    = 14
)

// logColumns lays out the log and entry line in three groups: Band, Time, Callsign | Snt, Nr, Rcv and the received
// exchange | Pts and Mult. The contest decides Nr, the reports, Pts and
// Mult (FIELD_*_VISIBLE, multiplier rules); QSO number, frequency, mode,
// period and heading are optional log fields; with two entry lines
// (lines) frequency is always shown, each line its radio's.
func logColumns(ses *app.Session, opt config.Settings, lines int) []column {
	d := ses.Def
	visible := func(name string, def bool) bool { return d.Bool("FIELD_"+name+"_VISIBLE", def) }
	f := opt.LogFields
	if lines == 2 { // each entry line shows its radio's frequency
		f.Freq = true
	}
	var cols []column
	add := func(on bool, c column) {
		if on {
			cols = append(cols, c)
		}
	}
	add(f.QSO, column{ID: "qso", Title: "QSO", Width: 52})
	add(f.Freq, column{ID: "freq", Title: "Freq", Width: 82})
	add(true, column{ID: "band", Title: "Band", Width: 50})
	add(f.Mode, column{ID: "mode", Title: "Mode", Width: 72})
	add(f.Period, column{ID: "period", Title: "P", Width: 30})
	add(true, column{ID: "time", Title: "Time", Width: 58})
	add(true, column{ID: "call", Title: "Callsign", Width: 136})

	exchange := len(cols)
	rst := visible("RST", true) && visible("SENT", true)
	add(rst, column{ID: "sent", Title: "Snt", Width: 50})
	add(visible("NR", false), column{ID: "nr", Title: "Nr", Width: 56})
	add(rst, column{ID: "rcv", Title: "Rcv", Width: 50})
	for _, name := range exchangeFields {
		if fr := ses.Rules.Fields[name]; fr != nil && fr.Visible {
			add(true, column{ID: name, Title: fr.Label, Width: max(64, float32(fr.MaxLength)*12+28)})
		}
	}
	if exchange < len(cols) {
		cols[exchange].Gap = exchangeGap
	}

	score := len(cols)
	add(visible("PTS", true), column{ID: "pts", Title: "Pts", Width: 46})
	add(len(ses.Rules.Mults) > 0 && visible("MULT", true), column{ID: "mult", Title: "Mult", Width: 96})
	add(f.Az, column{ID: "az", Title: "Az.", Width: 46})
	if score < len(cols) {
		cols[score].Gap = scoreGap
	}
	return cols
}

// hasColumn reports whether the layout includes a column.
func hasColumn(cols []column, id string) bool {
	for _, c := range cols {
		if c.ID == id {
			return true
		}
	}
	return false
}

// cellText is a logged QSO's text in a column, and whether it marks a new
// multiplier. az looks up the beam heading for the Az. column.
func cellText(c column, q *qso.QSO, az func(*qso.QSO) string) (string, bool) {
	switch c.ID {
	case "qso":
		return strconv.Itoa(q.ID), false
	case "freq":
		return strconv.FormatFloat(q.FreqKHz, 'f', 1, 64), false
	case "band":
		return q.Band, false
	case "mode":
		return q.Mode, false
	case "period":
		return strconv.Itoa(q.Period), false
	case "time":
		return q.Time.UTC().Format("15:04"), false
	case "call":
		return q.Call, false
	case "sent":
		return q.RST, false
	case "nr":
		return fmt.Sprintf("%03d", q.Nr), false
	case "rcv":
		return q.RSTRcvd, false
	case "RCVD", "RECINFO", "RECINFO2", "RECINFO3":
		return q.Exchange(c.ID), false
	case "pts":
		return strconv.FormatFloat(q.Calc.Points, 'f', -1, 64), false
	case "mult":
		var mults []string
		for i, m := range q.Calc.Mults {
			if q.Calc.IsNewMult(i + 1) {
				mults = append(mults, m)
			}
		}
		return strings.Join(mults, " "), len(mults) > 0
	case "az":
		return az(q), false
	}
	return "", false
}

// columnLayout places one object per column, so the header, every log
// row and the entry line line up.
type columnLayout struct{ cols []column }

func (l columnLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	pad := theme.Padding()
	x := pad
	for i, o := range objs {
		if i >= len(l.cols) {
			break
		}
		x += l.cols[i].Gap
		h := o.MinSize().Height
		o.Resize(fyne.NewSize(l.cols[i].Width, h))
		o.Move(fyne.NewPos(x, (size.Height-h)/2))
		x += l.cols[i].Width + pad
	}
}

func (l columnLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	pad := theme.Padding()
	w, h := pad, float32(0)
	for i, o := range objs {
		if i < len(l.cols) {
			w += l.cols[i].Gap + l.cols[i].Width + pad
			h = max(h, o.MinSize().Height)
		}
	}
	return fyne.NewSize(w, h)
}

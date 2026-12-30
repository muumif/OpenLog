// Package livescore builds and posts real-time score reports in the
// <dynamicresults> XML format (LiveScoreSchema.xsd) used by contest
// scoreboards such as contestonlinescore.com.
package livescore

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/httpx"
	"github.com/muumif/openlog/internal/scoring"
)

// DefaultURL is the default score posting endpoint.
const DefaultURL = "https://contestonlinescore.com/post/"

// Report is the <dynamicresults> document.
type Report struct {
	XMLName   xml.Name  `xml:"dynamicresults"`
	Contest   string    `xml:"contest"`
	Call      string    `xml:"call"`
	Ops       string    `xml:"ops"`
	Soft      string    `xml:"soft"`
	Version   string    `xml:"version"`
	Class     Class     `xml:"class"`
	QTH       QTH       `xml:"qth"`
	Breakdown Breakdown `xml:"breakdown"`
	Score     int64     `xml:"score"`
	Timestamp string    `xml:"timestamp"`
}

// Class is the entry category.
type Class struct {
	Power       string `xml:"power,attr"`
	Assisted    string `xml:"assisted,attr"`
	Transmitter string `xml:"transmitter,attr"`
	Ops         string `xml:"ops,attr"`
	Bands       string `xml:"bands,attr"`
	Mode        string `xml:"mode,attr"`
	Overlay     string `xml:"overlay,attr,omitempty"`
}

// QTH carries location fields.
type QTH struct {
	DXCCCountry string `xml:"dxcccountry,omitempty"`
	CQZone      string `xml:"cqzone,omitempty"`
	ITUZone     string `xml:"ituzone,omitempty"`
	ARRLSection string `xml:"arrlsection,omitempty"`
	StPrvn      string `xml:"stprvn,omitempty"`
	Grid6       string `xml:"grid6,omitempty"`
}

// Breakdown lists qso/point/mult totals per band and mode.
type Breakdown struct {
	Items []Item
}

// Item is one <qso>, <point> or <mult> element.
type Item struct {
	XMLName xml.Name
	Band    string `xml:"band,attr"`
	Mode    string `xml:"mode,attr"`
	Type    string `xml:"type,attr,omitempty"`
	Value   int64  `xml:",chardata"`
}

// Build makes a report from the current engine state.
func Build(d *contest.Definition, e *scoring.Engine, now time.Time) Report {
	st := e.Station()
	s := e.Summary()
	r := Report{
		Contest: d.GetDefault("LIVESCORE_CONTEST_NAME", strings.ReplaceAll(d.Get("CABRILLO_CONTEST_NAME"), "-{MODE}", "")),
		Call:    strings.ToUpper(st.Call), Ops: strings.ToUpper(st.Operators),
		Soft: export.ProgramName, Version: export.ProgramVersion,
		Class: Class{Power: cmp.Or(st.Power, "HIGH"), Assisted: cmp.Or(st.Assisted, "NON-ASSISTED"),
			Transmitter: cmp.Or(st.Transmitter, "ONE"), Ops: cmp.Or(st.Category, "SINGLE-OP"),
			Bands: cmp.Or(st.Band, "ALL"), Mode: cmp.Or(st.Mode, "MIXED"), Overlay: st.Overlay},
		QTH:       QTH{CQZone: st.CQZone, ITUZone: st.ITUZone, StPrvn: st.State, Grid6: st.Grid},
		Score:     int64(s.Score),
		Timestamp: now.UTC().Format("2006-01-02 15:04:05"),
	}
	types := d.List("LIVESCORE_MULT")
	for _, row := range s.Rows {
		bandName, mode := splitKey(row.Key)
		lb := bandName
		r.Breakdown.Items = append(r.Breakdown.Items,
			Item{XMLName: xml.Name{Local: "qso"}, Band: lb, Mode: mode, Value: int64(row.QSOs)},
			Item{XMLName: xml.Name{Local: "point"}, Band: lb, Mode: mode, Value: int64(row.Points)})
		for i, m := range row.Mults {
			t := "COUNTRY"
			if i < len(types) {
				t = types[i]
			}
			if strings.EqualFold(t, "NONE") {
				continue
			}
			r.Breakdown.Items = append(r.Breakdown.Items, Item{XMLName: xml.Name{Local: "mult"}, Band: lb, Mode: mode, Type: strings.ToLower(t), Value: int64(m)})
		}
	}
	r.Breakdown.Items = append(r.Breakdown.Items,
		Item{XMLName: xml.Name{Local: "qso"}, Band: "total", Mode: "ALL", Value: int64(s.Total.QSOs)},
		Item{XMLName: xml.Name{Local: "point"}, Band: "total", Mode: "ALL", Value: int64(s.Total.Points)})
	return r
}

func (b Breakdown) MarshalXML(enc *xml.Encoder, start xml.StartElement) error {
	if err := enc.EncodeToken(start); err != nil {
		return err
	}
	for _, it := range b.Items {
		if err := enc.Encode(it); err != nil {
			return err
		}
	}
	return enc.EncodeToken(start.End())
}

func splitKey(k string) (string, string) {
	b, m, ok := strings.Cut(k, " ")
	if !ok {
		return k, "ALL"
	}
	return b, m
}

// Post sends the report as a form field "xml" to endpoint ("" is
// DefaultURL).
func Post(ctx context.Context, endpoint string, r Report) error {
	endpoint = cmp.Or(endpoint, DefaultURL)
	body, err := xml.Marshal(r)
	if err != nil {
		return err
	}
	form := url.Values{"xml": {xml.Header + string(body)}}
	if _, err := (httpx.Request{Timeout: 30 * time.Second}).PostForm(ctx, endpoint, form); err != nil {
		return fmt.Errorf("live score post: %w", err)
	}
	return nil
}

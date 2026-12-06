package export

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/geo"
	"github.com/muumif/openlog/internal/qso"
)

// ediBandNames are the PBand values of the REG1TEST format.
var ediBandNames = map[string]string{
	"10": "28 MHz", "6": "50 MHz", "4": "70 MHz", "2": "144 MHz", "222": "222 MHz", "70": "432 MHz",
	"902": "902 MHz", "23": "1,3 GHz", "13": "2,3 GHz", "9": "3,4 GHz", "6CM": "5,7 GHz", "3CM": "10 GHz", "24G": "24 GHz",
}

// EDIOptions holds the station details asked for by the EDI export dialog.
type EDIOptions struct {
	Band      string // export a single band (EDI is one file per band)
	Section   string
	TXEquip   string
	RXEquip   string
	Antenna   string
	AntHeight string
	PowerW    string
}

// WriteEDI writes a REG1TEST (EDI) log for one band.
func WriteEDI(w io.Writer, c *Context, opt EDIOptions) error {
	st := c.Engine.Station()
	bw := bufio.NewWriter(w)
	var qsos []*qso.QSO
	for _, q := range c.sorted() {
		if opt.Band == "" || strings.EqualFold(q.Band, opt.Band) {
			qsos = append(qsos, q)
		}
	}
	first, last := c.now(), c.now()
	if len(qsos) > 0 {
		first, last = qsos[0].Time, qsos[len(qsos)-1].Time
	}
	p := func(f string, a ...any) { fmt.Fprintf(bw, f+"\r\n", a...) }
	p("[REG1TEST;1]")
	p("TName=%s", c.Def.Name())
	p("TDate=%s;%s", first.Format("20060102"), last.Format("20060102"))
	p("PCall=%s", strings.ToUpper(st.Call))
	p("PWWLo=%s", strings.ToUpper(st.Grid))
	p("PExch=%s", st.Exchange)
	p("PAdr1=%s", st.Address[0])
	p("PAdr2=%s", st.Address[1])
	p("PSect=%s", opt.Section)
	p("PBand=%s", ediBandNames[opt.Band])
	p("PClub=%s", st.Club)
	p("RName=%s", st.Name)
	p("RCall=%s", strings.ToUpper(st.Call))
	p("RAdr1=%s", st.Address[0])
	p("RAdr2=%s", st.Address[1])
	p("RPoCo=%s", st.Zip)
	p("RCity=%s", st.City)
	p("RCoun=%s", st.Country)
	p("RPhon=")
	p("RHBBS=%s", st.Email)
	ops := strings.Fields(strings.ReplaceAll(st.Operators, ",", " "))
	p("MOpe1=%s", strings.Join(ops, ";"))
	p("MOpe2=")
	p("STXEq=%s", opt.TXEquip)
	p("SPowe=%s", opt.PowerW)
	p("SRXEq=%s", opt.RXEquip)
	p("SAnte=%s", opt.Antenna)
	p("SAntH=%s", opt.AntHeight)

	var points float64
	locs := map[string]bool{}
	bestKm, bestCall, bestLoc := 0.0, "", ""
	valid := 0
	for _, q := range qsos {
		if !q.Counted() {
			continue
		}
		valid++
		points += q.Calc.Points
		loc := strings.ToUpper(q.Rcvd)
		if len(loc) >= 4 {
			locs[loc[:4]] = true
		}
		if km, _, err := geo.QRB(st.Grid, loc); err == nil && km > bestKm {
			bestKm, bestCall, bestLoc = km, q.Call, loc
		}
	}
	p("CQSOs=%d;1", valid)
	p("CQSOP=%.0f", points)
	p("CWWLs=%d;0;1", len(locs))
	p("CWWLB=0")
	p("CExcs=0;0;1")
	p("CExcB=0")
	p("CDXCs=0;0;1")
	p("CDXCB=0")
	p("CToSc=%.0f", points)
	if bestCall != "" {
		p("CODXC=%s;%s;%.0f", bestCall, bestLoc, bestKm)
	} else {
		p("CODXC=;;")
	}
	p("[Remarks]")
	p("[QSORecords;%d]", len(qsos))
	for _, q := range qsos {
		// Date;Time;Call;Mode;SentRST;SentNr;RcvdRST;RcvdNr;RcvdExch;WWL;Points;NewExch;NewWWL;NewDXCC;Dupe
		mode := "1" // SSB
		if strings.EqualFold(q.Mode, "CW") {
			mode = "2"
		} else if strings.EqualFold(q.Mode, "FM") {
			mode = "6"
		}
		vars := c.Engine.Vars(q)
		rst, _ := vars("rst")
		rstRcvd, _ := vars("rst_rcvd")
		dupe := ""
		if q.Calc.Dupe {
			dupe = "D"
		}
		newWWL := ""
		if q.Calc.IsNewMult(1) {
			newWWL = "N"
		}
		km, _, _ := geo.QRB(st.Grid, q.Rcvd)
		p("%s;%s;%s;%s;%s;%03d;%s;%s;%s;%s;%.0f;;%s;;%s",
			q.Time.UTC().Format("060102"), q.Time.UTC().Format("1504"), strings.ToUpper(q.Call), mode,
			rst, q.Nr, rstRcvd, q.RecInfo, "", strings.ToUpper(q.Rcvd), km, newWWL, dupe)
	}
	return bw.Flush()
}

// EDIBands lists the bands present in the log that EDI can export.
func EDIBands(c *Context) []string {
	seen := map[string]bool{}
	var out []string
	for _, b := range band.All {
		for _, q := range c.QSOs {
			if q.Band == b.Name && !seen[b.Name] && ediBandNames[b.Name] != "" {
				seen[b.Name] = true
				out = append(out, b.Name)
			}
		}
	}
	return out
}

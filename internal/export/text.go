package export

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/scoring"
)

var textHeader = []string{"IDQSO", "QSOTime", "Callsign", "Band", "Freq", "Mode", "SRST", "Nr", "RRST", "Rcvd",
	"Rec1", "Rec2", "Rec3", "Stn", "Operator", "StnID", "Points", "Mult1", "Mult2", "Mult3", "WPX", "DXCC", "CQZ", "ITUZ"}

func textRow(c *Context, i int) []string {
	q := c.QSOs[i]
	vars := c.Engine.Vars(q)
	rst, _ := vars("rst")
	rstRcvd, _ := vars("rst_rcvd")
	return []string{
		strconv.Itoa(q.ID), q.Time.UTC().Format("2006-01-02 15:04:05"), q.Call, q.Band,
		strconv.FormatFloat(q.FreqKHz, 'f', 1, 64), q.Mode, rst, strconv.Itoa(q.Nr), rstRcvd, q.Rcvd,
		q.RecInfo, q.RecInfo2, q.RecInfo3, q.Stn, q.Operator, q.OriginStnID,
		strconv.FormatFloat(q.Calc.Points, 'f', -1, 64), q.Calc.Mults[0], q.Calc.Mults[1], q.Calc.Mults[2],
		q.Calc.WPX, q.Calc.DXCC, q.Calc.CQZone, q.Calc.ITUZone,
	}
}

// WriteText writes the tab-delimited export.
func WriteText(w io.Writer, c *Context) error {
	bw := bufio.NewWriter(w)
	st := c.Engine.Station()
	name := ""
	if c.Def != nil {
		name = c.Def.Name()
	}
	fmt.Fprintf(bw, "Log for %s exported from %s v%s in tab delimited format (%s)\r\n", st.Call, ProgramName, ProgramVersion, name)
	bw.WriteString(strings.Join(textHeader, "\t") + "\r\n")
	for i := range c.QSOs {
		bw.WriteString(strings.Join(textRow(c, i), "\t") + "\r\n")
	}
	return bw.Flush()
}

// WriteCSV writes the same columns as comma separated values.
func WriteCSV(w io.Writer, c *Context) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(textHeader); err != nil {
		return err
	}
	for i := range c.QSOs {
		if err := cw.Write(textRow(c, i)); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteSummary writes the score summary as plain text.
func WriteSummary(w io.Writer, c *Context) error {
	s := c.Engine.Summary()
	bw := bufio.NewWriter(w)
	fmt.Fprintf(bw, "%-10s %6s %5s %5s", "Band", "QSO", "Dup", "Inv")
	for _, n := range s.MultNames {
		fmt.Fprintf(bw, " %6s", n)
	}
	fmt.Fprintf(bw, " %8s %6s\r\n", "Points", "Avg")
	row := func(key string, r scoring.SummaryRow) {
		fmt.Fprintf(bw, "%-10s %6d %5d %5d", key, r.QSOs, r.Dupes, r.Invalid)
		for _, m := range r.Mults {
			fmt.Fprintf(bw, " %6.0f", m)
		}
		fmt.Fprintf(bw, " %8.0f %6.2f\r\n", r.Points, r.AveragePoints())
	}
	for _, r := range s.Rows {
		row(r.Key, r)
	}
	row("Total", s.Total)
	fmt.Fprintf(bw, "\r\nScore: %.0f\r\n", s.Score)
	return bw.Flush()
}

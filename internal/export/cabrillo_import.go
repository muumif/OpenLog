package export

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/qso"
)

// CabrilloLog is the result of reading a Cabrillo file.
type CabrilloLog struct {
	Header map[string][]string
	QSOs   []*qso.QSO
}

// ReadCabrillo parses a Cabrillo file using the contest's CABRILLO_LINE to
// map columns back to fields. Fields after CALL map, in order, to the
// received RST, Rcvd, RecInfo, RecInfo2, RecInfo3; FREQ/MODE/DATE/TIME/NR are recognised
// from the line definition names.
func ReadCabrillo(r io.Reader, lineSpec string) (*CabrilloLog, []string, error) {
	terms := parseCabLine(lineSpec)
	names := make([]string, 0, len(terms))
	for _, t := range terms {
		n := t.name
		if t.cond != nil {
			n = t.then.name
		}
		names = append(names, strings.ToUpper(n))
	}
	log := &CabrilloLog{Header: map[string][]string{}}
	var problems []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToUpper(strings.TrimSpace(key))
		if key != "QSO" && key != "X-QSO" {
			log.Header[key] = append(log.Header[key], strings.TrimSpace(val))
			continue
		}
		q, err := cabrilloQSO(strings.Fields(val), names)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%v\nProblem line:\n%s", err, line))
			continue
		}
		q.XQSO = key == "X-QSO"
		log.QSOs = append(log.QSOs, q)
	}
	return log, problems, sc.Err()
}

func cabrilloQSO(cols, names []string) (*qso.QSO, error) {
	q := &qso.QSO{}
	var date, tm string
	afterCall := false
	rcvd := []*string{&q.RSTRcvd, &q.Rcvd, &q.RecInfo, &q.RecInfo2, &q.RecInfo3}
	ri := 0
	for i, c := range cols {
		name := ""
		if i < len(names) {
			name = names[i]
		}
		switch name {
		case "FREQ":
			f, _ := strconv.ParseFloat(c, 64)
			q.FreqKHz = f
			if b, ok := band.FromKHz(f); ok {
				q.Band = b.Name
			} else if b, ok := band.ByName(c); ok {
				q.Band = b.Name
				q.FreqKHz = b.LowerKHz
			}
			continue
		case "MODE":
			q.Mode = map[string]string{"PH": "SSB", "RY": "RTTY", "DG": "FT8"}[c]
			if q.Mode == "" {
				q.Mode = c
			}
			continue
		case "DATE":
			date = c
			continue
		case "TIME":
			tm = c
			continue
		case "CALL":
			q.Call = strings.ToUpper(c)
			afterCall = true
			continue
		case "STN", "(STN)":
			q.Stn = c
			continue
		}
		if !afterCall {
			switch name {
			case "NR":
				q.Nr, _ = strconv.Atoi(c)
			case "SENT":
				q.RST = c
			}
			continue
		}
		if ri < len(rcvd) {
			*rcvd[ri] = c
			ri++
		}
	}
	if q.Call == "" {
		return nil, fmt.Errorf("missing callsign")
	}
	t, err := time.Parse("2006-01-02 1504", date+" "+tm)
	if err != nil {
		return nil, fmt.Errorf("%s: bad date/time %q %q", q.Call, date, tm)
	}
	q.Time = t.UTC()
	return q, nil
}

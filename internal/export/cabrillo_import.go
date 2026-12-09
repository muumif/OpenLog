package export

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"slices"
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

// cabrilloQSO maps one QSO line's columns to fields by the line
// definition's names. Loggers leave out empty columns (a sent exchange
// only some stations have, a missing received section), so the worked
// call is looked for near its column: the columns before it map to the
// definition from the left, the ones after it from the call on.
func cabrilloQSO(cols, names []string) (*qso.QSO, error) {
	q := &qso.QSO{}
	var date, tm string
	afterCall := false
	rcvd := []*string{&q.RSTRcvd, &q.Rcvd, &q.RecInfo, &q.RecInfo2, &q.RecInfo3}
	ri := 0
	callName, callCol := slices.Index(names, "CALL"), -1
	if callName >= 0 {
		callCol = findCallColumn(cols, callName)
	}
	for i, c := range cols {
		j := i
		if callCol >= 0 && i >= callCol {
			j = callName + i - callCol
		}
		name := ""
		if j < len(names) {
			name = names[j]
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
			q.Stn = stationOf(c)
			continue
		}
		if !afterCall {
			switch name {
			case "NR":
				q.Nr, _ = strconv.Atoi(c)
			case "EXCHORSERIAL": // the serial when the station sends no exchange
				if n, err := strconv.Atoi(c); err == nil {
					q.Nr = n
				}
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

// firstSentColumn is the first column after FREQ, MODE, DATE, TIME and
// the own call: the worked call is never before it.
const firstSentColumn = 5

// findCallColumn is the column of the worked call: want, the definition's
// column, when it looks like a callsign, else the nearest one that does
// (within three columns), else want.
func findCallColumn(cols []string, want int) int {
	for d := 0; d <= 3; d++ {
		for _, i := range []int{want - d, want + d} {
			if i >= firstSentColumn && i < len(cols) && looksLikeCall(cols[i]) {
				return i
			}
		}
	}
	return want
}

// callBaseRe is a callsign without its /prefix or /suffix: a prefix with
// a digit, ending in a letter (not a report, serial, section or grid).
var callBaseRe = regexp.MustCompile(`^[A-Z0-9]{1,3}[0-9][A-Z0-9]*[A-Z]$`)

// looksLikeCall reports whether a column can be a callsign.
func looksLikeCall(s string) bool {
	for _, part := range strings.Split(strings.ToUpper(s), "/") {
		if callBaseRe.MatchString(part) {
			return true
		}
	}
	return false
}

// stationOf is the station a Cabrillo transmitter column names:
// transmitters count from 0, stations from STN1 (transmitterID backwards).
func stationOf(t string) string {
	if n, err := strconv.Atoi(t); err == nil && n >= 0 {
		return "STN" + strconv.Itoa(n+1)
	}
	return t
}

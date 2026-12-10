package app

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/muumif/openlog/internal/scoring"
)

// TestCabrilloReferenceLogs compares OpenLog's Cabrillo export with logs
// written by other loggers. Put them in testdata/cabrillo (git-ignored:
// real logs are not committed). A file named <contest id>[_<station
// exchange>].log (iaru-hf_ERAU.log, yota_17.log) is that contest; any
// other name is the contest whose Cabrillo name is the log's CONTEST line
// (CQ-WW-CW). The station call is the log's CALLSIGN; the station exchange
// the file name's, else the one the first QSO line sends (sentExchange). Each log is imported, exported again and compared: every QSO
// and X-QSO line column by column, numbers without leading zeros (0001 and
// 1 are the same serial). A different CONTEST line or claimed score is only
// logged (-v): loggers disagree where the sponsor gives no name, and
// scores depend on the rules each logger had.
func TestCabrilloReferenceLogs(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "cabrillo", "*.log"))
	if len(files) == 0 {
		t.Skip("no reference logs in testdata/cabrillo")
	}
	d := loadTestData(t)
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			ref, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			want := cabrilloLines(ref)
			if len(want["CALLSIGN"]) == 0 {
				t.Fatal("no CALLSIGN line")
			}
			id, exchange, _ := strings.Cut(strings.TrimSuffix(filepath.Base(file), ".log"), "_")
			if def := d.Contests.Find(id); def == nil || def.ID != id {
				id, exchange = cabrilloContestID(d, strings.Join(want["CONTEST"], "")), ""
				if id == "" {
					t.Fatalf("no contest for CONTEST %q: name the file <contest id>.log", want["CONTEST"])
				}
			}
			if exchange == "" {
				exchange = sentExchange(d.Contests.Find(id).Get("CABRILLO_LINE"), want["QSO"])
			}
			st := scoring.Station{Call: want["CALLSIGN"][0], Exchange: exchange}
			s, err := NewLog(d, filepath.Join(t.TempDir(), "ref.opl"), id, st)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if _, problems, err := s.ImportCabrillo(bytes.NewReader(ref)); err != nil || len(problems) > 0 {
				t.Fatalf("import: %v %v", err, problems)
			}
			var out bytes.Buffer
			if err := s.Export(&out, "cabrillo"); err != nil {
				t.Fatal(err)
			}
			got := cabrilloLines(out.Bytes())
			if g, w := strings.Join(got["CONTEST"], ","), strings.Join(want["CONTEST"], ","); g != w {
				t.Logf("CONTEST: OpenLog writes %q, the reference %q", g, w)
			}
			if w := strings.Join(want["CLAIMED-SCORE"], ""); w != "" && s.Summary().Score != parseScore(w) {
				t.Logf("CLAIMED-SCORE: OpenLog %.0f, the reference %s", s.Summary().Score, w)
			}
			bad := 0
			for _, key := range []string{"QSO", "X-QSO"} {
				w, g := want[key], got[key]
				if len(w) != len(g) {
					t.Errorf("%s lines: %d, want %d", key, len(g), len(w))
					continue
				}
				for i := range w {
					if cabrilloColumns(w[i]) != cabrilloColumns(g[i]) {
						if bad++; bad <= 5 {
							t.Errorf("%s line %d:\n got  %s\n want %s", key, i+1, g[i], w[i])
						}
					}
				}
			}
			if bad > 5 {
				t.Errorf("… %d lines differ", bad)
			}
		})
	}
}

// sentExchange is the station exchange a reference log sends: its first
// QSO line's column that the line definition fills with the exchange,
// unless the column is the exchange or a serial or zone and holds a
// number. Only a line with the definition's columns (the transmitter may
// be left out) is read: one that leaves a column out says nothing.
func sentExchange(lineSpec string, qsos []string) string {
	if len(qsos) == 0 {
		return ""
	}
	cols, terms := strings.Fields(qsos[0]), strings.Split(lineSpec, ";")
	if len(cols) != len(terms) && !(len(cols) == len(terms)-1 && strings.HasPrefix(terms[len(terms)-1], "(")) {
		return ""
	}
	for i, term := range terms {
		term, _, _ = strings.Cut(strings.Trim(term, "()"), "{")
		number := strings.Trim(cols[i], "0123456789") == ""
		switch strings.ToUpper(term) {
		case "CALL":
			return ""
		case "EXCHANGE":
			return cols[i]
		case "EXCHORSERIAL", "EXCHORITUZONE":
			if number {
				return ""
			}
			return cols[i]
		}
	}
	return ""
}

// cabrilloContestID is the contest whose Cabrillo name is name, else the
// one whose name is name in one of its modes: CQ-WPX-RTTY is the RTTY
// contest, not CQ-WPX-{MODE}.
func cabrilloContestID(d *Data, name string) string {
	for _, def := range d.Contests.Definitions {
		if strings.EqualFold(def.Get("CABRILLO_CONTEST_NAME"), name) {
			return def.ID
		}
	}
	for _, def := range d.Contests.Definitions {
		for _, mode := range []string{"CW", "SSB", "RTTY", "DIGI", "FM", "MIXED"} {
			if n := def.Get("CABRILLO_CONTEST_NAME"); n != "" && strings.EqualFold(strings.ReplaceAll(n, "{MODE}", mode), name) {
				return def.ID
			}
		}
	}
	return ""
}

// parseScore reads a CLAIMED-SCORE value; 0 when it is not a number.
func parseScore(s string) float64 {
	f, _ := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	return f
}

// cabrilloLines groups a Cabrillo file's lines by their key (QSO,
// CONTEST, …), values trimmed.
func cabrilloLines(b []byte) map[string][]string {
	out := map[string][]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if key, val, ok := strings.Cut(sc.Text(), ":"); ok {
			out[strings.TrimSpace(key)] = append(out[strings.TrimSpace(key)], strings.TrimSpace(val))
		}
	}
	return out
}

// cabrilloColumns is a QSO line's columns single spaced, numbers without
// leading zeros.
func cabrilloColumns(line string) string {
	cols := strings.Fields(line)
	for i, c := range cols {
		if strings.Trim(c, "0123456789") == "" {
			if c = strings.TrimLeft(c, "0"); c == "" {
				c = "0"
			}
			cols[i] = c
		}
	}
	return strings.Join(cols, " ")
}

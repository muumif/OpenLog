package app

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/muumif/openlog/internal/scoring"
)

// TestCabrilloReferenceLogs compares OpenLog's Cabrillo export with logs
// written by other loggers. Put them in testdata/cabrillo (git-ignored:
// real logs are not committed) named <contest id>[_<station exchange>].log,
// e.g. iaru-hf_ERAU.log or ubadx.log; the station call is the log's
// CALLSIGN. Each log is imported, exported again and compared: every QSO
// and X-QSO line column by column, numbers without leading zeros (0001 and
// 1 are the same serial). A different CONTEST line is only logged (-v), as
// loggers disagree where the sponsor gives no name.
func TestCabrilloReferenceLogs(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "cabrillo", "*.log"))
	if len(files) == 0 {
		t.Skip("no reference logs in testdata/cabrillo")
	}
	d := loadTestData(t)
	for _, file := range files {
		id, exchange, _ := strings.Cut(strings.TrimSuffix(filepath.Base(file), ".log"), "_")
		t.Run(filepath.Base(file), func(t *testing.T) {
			ref, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			want := cabrilloLines(ref)
			if len(want["CALLSIGN"]) == 0 {
				t.Fatal("no CALLSIGN line")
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

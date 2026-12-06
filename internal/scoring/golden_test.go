package scoring

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/muumif/openlog/contests"
	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/cty"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scp"
)

// TestCalcGolden guards refactors of the scoring engine: it scores a
// synthetic log for every built-in contest and compares each QSO's Calc
// and the score with a snapshot. The snapshot depends on the downloaded
// country files, so it is not kept in the repository:
//
//	OPENLOG_CALC_GOLDEN=/tmp/calc.golden go test ./internal/scoring -run CalcGolden
//
// writes the snapshot when the file does not exist and compares with it
// when it does. Without the variable or the data folder the test skips.
func TestCalcGolden(t *testing.T) {
	path := os.Getenv("OPENLOG_CALC_GOLDEN")
	if path == "" {
		t.Skip("OPENLOG_CALC_GOLDEN not set")
	}
	cqDB, err := cty.LoadFile("../../data/cty_wt_mod.dat")
	if err != nil {
		t.Skip("reference data not downloaded")
	}
	arrlDB, err := cty.LoadFile("../../data/cty.dat")
	if err != nil {
		t.Skip("reference data not downloaded")
	}
	calls, err := scp.LoadFile("../../data/master.scp")
	if err != nil {
		t.Skip("reference data not downloaded")
	}
	lib, err := contest.LoadLibraries(contests.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range lib.Definitions {
		got = append(got, goldenContest(t, d, cqDB, arrlDB, calls.Calls())...)
	}
	want, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err := os.WriteFile(path, []byte(strings.Join(got, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d lines to %s", len(got), path)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(strings.NewReader(string(want)))
	sc.Buffer(nil, 1<<20)
	i, bad := 0, 0
	for sc.Scan() {
		switch {
		case i >= len(got):
			t.Errorf("missing line %d: %s", i+1, sc.Text())
			bad++
		case got[i] != sc.Text():
			t.Errorf("line %d\n got %s\nwant %s", i+1, got[i], sc.Text())
			bad++
		}
		i++
		if bad > 20 {
			t.Fatal("too many differences")
		}
	}
	if i != len(got) {
		t.Errorf("%d lines, snapshot has %d", len(got), i)
	}
}

// goldenContest scores 600 pseudo-random QSOs (with repeats, missing and
// malformed exchanges) for one contest and formats every Calc.
func goldenContest(t testing.TB, d *contest.Definition, cqDB, arrlDB *cty.Database, calls []string) []string {
	e, qsos := goldenLog(t, d, cqDB, arrlDB, calls)
	e.EvaluateAll(qsos)
	bands, modes := e.Rules.Bands, e.Rules.Modes
	if len(bands) == 0 {
		bands = []string{"20"}
	}
	if len(modes) == 0 {
		modes = []string{"CW"}
	}
	base := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	out := make([]string, 0, len(qsos)+2)
	for _, q := range qsos {
		c := q.Calc
		out = append(out, fmt.Sprintf("%s %d %s %s %s|%s|%s|%s %v %s %s %s %v %v %d %q", d.ID, q.ID, q.Call,
			formatFloat(c.Points), c.Mults[0], c.Mults[1], c.Mults[2], c.DXCC, c.CQZone, c.ITUZone, c.WPX, c.Cont,
			c.Invalid, c.Dupe, c.MultKey, c.Reason))
	}
	probe := &qso.QSO{Call: "DL1ABC", Band: bands[0], Mode: modes[0], Time: base.Add(31 * time.Hour), Period: 4, Rcvd: "14"}
	pc := e.Preview(probe)
	out = append(out, fmt.Sprintf("%s preview %+v", d.ID, pc))
	s := e.Summary()
	out = append(out, fmt.Sprintf("%s score %s qsos %d dupes %d invalid %d mults %v", d.ID, formatFloat(s.Score),
		s.Total.QSOs, s.Total.Dupes, s.Total.Invalid, s.Total.Mults))
	return out
}

// goldenLog builds the engine and the synthetic log of goldenContest.
func goldenLog(t testing.TB, d *contest.Definition, cqDB, arrlDB *cty.Database, calls []string) (*Engine, []*qso.QSO) {
	r, err := Compile(d)
	if err != nil {
		t.Fatalf("%s: %v", d.ID, err)
	}
	db := cqDB
	if d.Bool("DXCC_DB_USE_ARRL_LIST", false) {
		db = arrlDB
	}
	e := NewEngine(r, db, Station{Call: "SM7IUN", Grid: "JO65AB", Exchange: "MA", State: "MA", CQZone: "14", ITUZone: "18"})
	rng := rand.New(rand.NewPCG(1, uint64(len(d.ID))))
	bands, modes := d.Bands(), d.Modes()
	if len(bands) == 0 {
		bands = []string{"20"}
	}
	if len(modes) == 0 {
		modes = []string{"CW"}
	}
	base := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	var qsos []*qso.QSO
	for i := 0; i < 600; i++ {
		call := calls[rng.IntN(len(calls))]
		if i > 10 && rng.IntN(5) == 0 {
			call = qsos[rng.IntN(len(qsos))].Call // repeats: dupes and new bands
		}
		bn := bands[rng.IntN(len(bands))]
		khz := 0.0
		if b, ok := band.ByName(bn); ok {
			khz = b.LowerKHz + 25
		}
		q := &qso.QSO{ID: i + 1, Call: call, Band: bn, FreqKHz: khz, Mode: modes[rng.IntN(len(modes))],
			Time: base.Add(time.Duration(i) * 3 * time.Minute), Period: 1 + i/150, Nr: i + 1, RST: "599", RSTRcvd: "599"}
		for _, name := range []string{"RCVD", "RECINFO", "RECINFO2", "RECINFO3"} {
			v := goldenValue(rng, r, name)
			switch name {
			case "RCVD":
				q.Rcvd = v
			case "RECINFO":
				q.RecInfo = v
			case "RECINFO2":
				q.RecInfo2 = v
			case "RECINFO3":
				q.RecInfo3 = v
			}
		}
		qsos = append(qsos, q)
	}
	return e, qsos
}

// BenchmarkEvaluateAll scores the synthetic logs of every built-in
// contest (13,200 QSOs).
func BenchmarkEvaluateAll(b *testing.B) {
	cqDB, err1 := cty.LoadFile("../../data/cty_wt_mod.dat")
	arrlDB, err2 := cty.LoadFile("../../data/cty.dat")
	calls, err3 := scp.LoadFile("../../data/master.scp")
	if err1 != nil || err2 != nil || err3 != nil {
		b.Skip("reference data not downloaded")
	}
	lib, err := contest.LoadLibraries(contests.FS, "")
	if err != nil {
		b.Fatal(err)
	}
	type log struct {
		e    *Engine
		qsos []*qso.QSO
	}
	var logs []log
	for _, d := range lib.Definitions {
		e, qsos := goldenLog(b, d, cqDB, arrlDB, calls.Calls())
		logs = append(logs, log{e, qsos})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, l := range logs {
			l.e.EvaluateAll(l.qsos)
		}
	}
}

// goldenValue makes an exchange value for a field: usually well formed
// for its type, sometimes empty or malformed.
func goldenValue(rng *rand.Rand, r *Rules, name string) string {
	fr := r.Fields[name]
	if fr == nil {
		return ""
	}
	switch rng.IntN(12) {
	case 0:
		return ""
	case 1:
		return "X9"
	}
	switch fr.Type {
	case "CQZONE":
		return fmt.Sprint(1 + rng.IntN(40))
	case "ITUZONE":
		return fmt.Sprint(1 + rng.IntN(90))
	case "GRID", "GRID4":
		g := string(rune('A'+rng.IntN(18))) + string(rune('A'+rng.IntN(18))) + fmt.Sprint(rng.IntN(10)) + fmt.Sprint(rng.IntN(10))
		if fr.Type == "GRID" && rng.IntN(2) == 0 {
			g += string(rune('A'+rng.IntN(24))) + string(rune('A'+rng.IntN(24)))
		}
		return g
	case "NR":
		return fmt.Sprint(1 + rng.IntN(2000))
	}
	if !r.MultList.Empty() && rng.IntN(4) != 0 {
		return r.MultList.Entries[rng.IntN(len(r.MultList.Entries))].ID
	}
	pool := []string{"MA", "ON", "QC", "TX", "HQ", "14", "28", "001", "ABC", "K", "EU", "DL", "R1", "45"}
	return pool[rng.IntN(len(pool))]
}

func formatFloat(v float64) string { return fmt.Sprintf("%g", v) }

package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/qso"
	"github.com/muumif/openlog/internal/scoring"
)

// benchView opens a CQWW log of n QSOs (master.scp calls) in the log
// view with the four check windows open.
func benchView(b testing.TB, n int) *logView {
	b.Helper()
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		b.Skip("reference data not downloaded")
	}
	dir := b.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { m.Close() })
	a := test.NewTempApp(b)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))
	if err := m.Create(filepath.Join(dir, "big.opl"), "CQWW", scoring.Station{Call: "SM7IUN", Grid: "JO65"}); err != nil {
		b.Fatal(err)
	}
	u.showLog()
	v := u.view
	calls := v.ses.SCP.Calls()
	base := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	bands := []struct {
		b string
		f float64
	}{{"80", 3525}, {"40", 7025}, {"20", 14025}, {"15", 21025}, {"10", 28025}}
	var in []*qso.QSO
	for i := 0; i < n; i++ {
		bd := bands[i%5]
		in = append(in, &qso.QSO{Call: calls[(i*37)%len(calls)], Band: bd.b, FreqKHz: bd.f, Mode: "CW",
			RST: "599", RSTRcvd: "599", Rcvd: fmt.Sprint(1 + i%40), Time: base.Add(time.Duration(i) * 20 * time.Second), Nr: i + 1})
	}
	if _, err := v.ses.Merge(in); err != nil {
		b.Fatal(err)
	}
	v.refreshAll()
	for _, id := range []string{winPartials, winNPlusOne, winCheckCall, winCheckMults} {
		v.wm.show(id)
	}
	v.entry.freq.SetText("14025.0")
	return v
}

// BenchmarkCheckDraw splits one keystroke's check into the session check,
// the widget updates of the entry line and check windows, and a software
// repaint of the whole window (the test driver's painter: no GPU, so it
// is an upper bound on the draw work, not the real frame time).
func BenchmarkCheckDraw(b *testing.B) {
	for _, n := range []int{3000, 10000} {
		v := benchView(b, n)
		c := v.u.Window.Canvas()
		for _, call := range []string{"DL", "DL1AB", "Z9ZZZ"} {
			v.entry.call.SetText(call)
			e := v.entry.entry()
			r := v.ses.Check(e)
			b.Run(fmt.Sprintf("%d/%s/check", n, call), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					v.ses.Check(e)
				}
			})
			b.Run(fmt.Sprintf("%d/%s/widgets", n, call), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					v.entry.showCheck(r)
				}
			})
			b.Run(fmt.Sprintf("%d/%s/windows", n, call), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					v.showCheck(r)
				}
			})
			b.Run(fmt.Sprintf("%d/%s/partials+n1", n, call), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					v.partials.show(partialCalls(r), r.CallStatus)
					v.nplusone.show(r.NPlusOne, r.CallStatus)
				}
			})
			b.Run(fmt.Sprintf("%d/%s/checkcall+mults", n, call), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					v.checkCall.show(e)
					v.checkMults.show(e)
				}
			})
			b.Run(fmt.Sprintf("%d/%s/repaint", n, call), func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					c.Capture()
				}
			})
		}
	}
}

// TestCheckWindowsSkipRedraw: drawing the same check result again keeps
// the windows' widgets; a different call or an edited QSO draws anew.
func TestCheckWindowsSkipRedraw(t *testing.T) {
	v := benchView(t, 300)
	worked := v.ses.QSOs()[3]
	check := func(call string) {
		v.entry.call.SetText(call)
		v.entry.showCheck(v.ses.Check(v.entry.entry()))
	}
	check(worked.Call)
	partials, grid, mults := v.partials.grid.Objects, v.checkCall.body.Objects[0], v.checkMults.body.Objects[0]
	check(worked.Call)
	if &v.partials.grid.Objects[0] != &partials[0] || v.checkCall.body.Objects[0] != grid || v.checkMults.body.Objects[0] != mults {
		t.Error("the same result was drawn again")
	}
	q := *worked
	q.Time = q.Time.Add(time.Minute)
	if err := v.ses.Update(&q); err != nil {
		t.Fatal(err)
	}
	check(worked.Call)
	if v.checkCall.body.Objects[0] == grid {
		t.Error("an edited QSO's time was not drawn")
	}
	check("ZZ9ZZZ")
	if len(v.partials.grid.Objects) > 0 && &v.partials.grid.Objects[0] == &partials[0] {
		t.Error("another call's partials were not drawn")
	}
}

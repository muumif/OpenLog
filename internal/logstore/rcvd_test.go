package logstore

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/qso"
)

func TestRcvdLayout(t *testing.T) {
	for _, tc := range []struct{ stored, rst, exch string }{
		{"599 004", "599", "004"}, // ES Open, from a .dxn log
		{"59  59", "59", "59"},    // YOTA, phone
		{"599 ", "599", ""},
		{"599 14 EU", "599", "14 EU"},
	} {
		rst, exch := splitRcvd(tc.stored)
		if rst != tc.rst || exch != tc.exch {
			t.Errorf("splitRcvd(%q) = %q, %q", tc.stored, rst, exch)
		}
		if got := joinRcvd(tc.rst, tc.exch); got != tc.stored {
			t.Errorf("joinRcvd(%q, %q) = %q, want %q", tc.rst, tc.exch, got, tc.stored)
		}
	}
}

// TestMigrateRSTRcvd opens a log as earlier OpenLog versions wrote it
// (exchange only in rcvd, report in rstrcvd) next to rows in the shared
// layout.
func TestMigrateRSTRcvd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.opl")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 4, 18, 5, 0, 0, 0, time.UTC)
	for i := 1; i <= 4; i++ {
		if err := s.Save(&qso.QSO{ID: i, Band: "80", Mode: "CW", Time: when, Call: "ES1TP"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range []string{
		"alter table qsodata add column rstrcvd varchar(5)",
		"update qsodata set mode='CW', rcvd='599 004', rstrcvd=null where idqso=1", // shared layout
		"update qsodata set mode='CW', rcvd='5', rstrcvd='579' where idqso=2",      // OpenLog
		"update qsodata set mode='SSB', rcvd='14', rstrcvd='' where idqso=3",       // OpenLog, before rstrcvd
		"update qsodata set mode='USB', rcvd='59  59', rstrcvd='' where idqso=4",   // shared layout, phone
	} {
		if _, err := s.db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	qs, err := s.QSOs()
	if err != nil {
		t.Fatal(err)
	}
	want := map[int][2]string{1: {"599", "004"}, 2: {"579", "5"}, 3: {"59", "14"}, 4: {"59", "59"}}
	for _, q := range qs {
		if w := want[q.ID]; q.RSTRcvd != w[0] || q.Rcvd != w[1] {
			t.Errorf("QSO %d: RST %q exchange %q, want %q %q", q.ID, q.RSTRcvd, q.Rcvd, w[0], w[1])
		}
	}
	var n int
	if err := s.db.QueryRow("select count(*) from pragma_table_info('qsodata') where name='rstrcvd'").Scan(&n); err != nil || n != 0 {
		t.Errorf("rstrcvd column still there (%d, %v)", n, err)
	}
	var raw string
	if err := s.db.QueryRow("select rcvd from qsodata where idqso=2").Scan(&raw); err != nil || raw != "579 5" {
		t.Errorf("stored rcvd %q (%v), want \"579 5\"", raw, err)
	}
}

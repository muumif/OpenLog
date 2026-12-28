package server

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/cluster"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/fsutil"
	"github.com/muumif/openlog/internal/logstore"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/secret"
)

var (
	dataOnce sync.Once
	testData *app.Data
	dataErr  error
)

// refData loads the reference data once, skipping without it.
func refData(t testing.TB) *app.Data {
	t.Helper()
	if _, err := os.Stat("../../data/cty_wt_mod.dat"); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dataOnce.Do(func() { testData, dataErr = app.LoadData("../../data", "") })
	if dataErr != nil {
		t.Fatal(dataErr)
	}
	return testData
}

// newTestServer serves a new CQ WPX log on loopback.
func newTestServer(t testing.TB, password string) *Server {
	t.Helper()
	data := refData(t)
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "server.json")
	s, err := New(cfgPath, data)
	if err != nil {
		t.Fatal(err)
	}
	s.discoveryAddr = "127.0.0.1:0"
	cfg := s.Config()
	cfg.Listen, cfg.Password, cfg.Name = "127.0.0.1:0", password, "Test server"
	if err := s.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateLog(filepath.Join(dir, "master.opl"), "CQWPX", scoring.Station{Call: "K1ABC"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	// Keep the port the system chose, so a restart serves on it again.
	cfg = s.Config()
	cfg.Listen = s.Addr().String()
	if err := s.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return s
}

// station is one operating position in the test: a Manager with its own
// settings folder, joined to the server.
type station struct {
	m   *app.Manager
	dir string
}

func (st *station) ses() *app.Session { s, _ := st.m.Current(); return s }
func (st *station) net() *app.NetLink { _, s := st.m.Current(); return s.Net }
func (st *station) st() *app.Station  { _, s := st.m.Current(); return s }

func join(t testing.TB, srv *Server, id, password string) *station {
	t.Helper()
	dir := t.TempDir()
	m, err := app.NewManagerData(filepath.Join(dir, "settings.json"), refData(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateSettings(func(c *config.Settings) { c.LogDir, c.Network.StationID = dir, id }); err != nil {
		t.Fatal(err)
	}
	if err := m.Join(context.Background(), srv.Addr().String(), password); err != nil {
		t.Fatal(err)
	}
	st := &station{m: m, dir: dir}
	t.Cleanup(m.Close)
	st.waitOnline(t)
	return st
}

func (st *station) waitOnline(t testing.TB) {
	t.Helper()
	waitFor(t, "station online", func() bool { return st.net().Status().State == app.NetOnline })
}

// waitFor polls cond for up to 5 s.
func waitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// calls lists a log's QSOs as "CALL/RCVD" in id order.
func calls(s *app.Session) string {
	var out []string
	for _, q := range s.QSOs() {
		out = append(out, q.Call+"/"+q.Rcvd)
	}
	return strings.Join(out, " ")
}

func serverCalls(s *Server) string { return calls(s.Session()) }

func logQSO(t testing.TB, st *station, call, nr string) {
	t.Helper()
	if _, err := st.ses().Log(app.Entry{Call: call, FreqKHz: 14025, Mode: "CW", Rcvd: nr}); err != nil {
		t.Fatal(err)
	}
}

func sameEverywhere(t *testing.T, srv *Server, sts ...*station) {
	t.Helper()
	waitFor(t, "the same log everywhere", func() bool {
		want := sortedCalls(serverCalls(srv))
		for _, st := range sts {
			if sortedCalls(calls(st.ses())) != want || st.net().Status().Pending != 0 {
				return false
			}
		}
		return true
	})
}

func sortedCalls(s string) string {
	f := strings.Fields(s)
	sort.Strings(f)
	return strings.Join(f, " ")
}

func TestSyncBothWays(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")

	logQSO(t, a, "DL1ABC", "1")
	logQSO(t, b, "G4XYZ", "7")
	sameEverywhere(t, srv, a, b)
	if got := sortedCalls(serverCalls(srv)); got != "DL1ABC/1 G4XYZ/7" {
		t.Fatalf("server log %q", got)
	}

	// An edit at B reaches A; the station that logged it is kept.
	q := *b.ses().QSOs()[0]
	if q.Call != "DL1ABC" {
		q = *b.ses().QSOs()[1]
	}
	q.Rcvd = "5"
	if err := b.ses().Update(&q); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "edit at A", func() bool { return strings.Contains(calls(a.ses()), "DL1ABC/5") })
	if got, _ := srv.Session().QSOByGUID(q.GUID); got.OriginStnID != "RUN" {
		t.Errorf("origin %q, want RUN", got.OriginStnID)
	}

	// A delete at A reaches B and the server.
	if err := a.ses().DeleteGUID(q.GUID); err != nil {
		t.Fatal(err)
	}
	sameEverywhere(t, srv, a, b)
	if got := serverCalls(srv); got != "G4XYZ/7" {
		t.Fatalf("after delete: server %q", got)
	}
}

func TestOfflineThenResume(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a, b)
	digests := srv.digestCount()

	a.net().SetOnline(false)
	waitFor(t, "A offline", func() bool { return a.net().Status().State == app.NetOffline })
	logQSO(t, a, "OH2AB", "2") // logged while away
	gone := a.ses().QSOs()[0].GUID
	if err := a.ses().DeleteGUID(gone); err != nil { // and a delete while away
		t.Fatal(err)
	}
	logQSO(t, b, "SM5XY", "3") // meanwhile at B

	a.net().SetOnline(true)
	a.waitOnline(t)
	sameEverywhere(t, srv, a, b)
	if got := sortedCalls(serverCalls(srv)); got != "OH2AB/2 SM5XY/3" {
		t.Errorf("server log %q", got)
	}
	if d := srv.digestCount(); d != digests {
		t.Errorf("reconnect used %d full digests; resume should do", d-digests)
	}
}

func TestConflictAndReapply(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a, b)

	// B edits from its copy while away; A's edit reaches the server first.
	b.net().SetOnline(false)
	waitFor(t, "B offline", func() bool { return b.net().Status().State == app.NetOffline })
	qb := *b.ses().QSOs()[0]
	qb.Rcvd = "22"
	if err := b.ses().Update(&qb); err != nil {
		t.Fatal(err)
	}
	qa := *a.ses().QSOs()[0]
	qa.Rcvd = "11"
	if err := a.ses().Update(&qa); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "A's edit on the server", func() bool { return serverCalls(srv) == "DL1ABC/11" })

	b.net().SetOnline(true)
	b.waitOnline(t)
	waitFor(t, "the conflict at B", func() bool { return len(b.net().Conflicts()) == 1 })
	sameEverywhere(t, srv, a, b)
	if got := calls(b.ses()); got != "DL1ABC/11" {
		t.Fatalf("B keeps %q; the server's version should win", got)
	}
	c := b.net().Conflicts()[0]
	if c.By != "RUN" || c.Mine == nil || c.Mine.Rcvd != "22" {
		t.Errorf("conflict %+v", c)
	}

	// Re-apply sends B's version again, now based on the current one.
	if err := b.net().Reapply(c.GUID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "B's version everywhere", func() bool {
		return serverCalls(srv) == "DL1ABC/22" && calls(a.ses()) == "DL1ABC/22"
	})
}

func TestDigestRepairAfterLostSyncState(t *testing.T) {
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	logQSO(t, a, "DL1ABC", "1")
	logQSO(t, a, "OH2AB", "2")
	sameEverywhere(t, srv, a)
	path := a.ses().Store.Path()
	a.m.Close()
	if err := os.Remove(app.SyncPath(path)); err != nil {
		t.Fatal(err)
	}
	b := join(t, srv, "MULT", "") // another station adds one meanwhile
	logQSO(t, b, "SM5XY", "3")
	sameEverywhere(t, srv, b)

	digests := srv.digestCount()
	if err := a.m.Join(context.Background(), srv.Addr().String(), ""); err != nil {
		t.Fatal(err)
	}
	a.waitOnline(t)
	sameEverywhere(t, srv, a, b)
	if srv.digestCount() == digests {
		t.Error("a copy without sync state should be repaired with a full digest")
	}
	if n := len(srv.Session().QSOs()); n != 3 {
		t.Errorf("server has %d QSOs, want 3 (no duplicates)", n)
	}
}

func TestJournalSurvivesRestart(t *testing.T) {
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	logQSO(t, a, "DL1ABC", "1")
	logQSO(t, a, "OH2AB", "2")
	sameEverywhere(t, srv, a)
	if err := a.ses().DeleteGUID(a.ses().QSOs()[0].GUID); err != nil {
		t.Fatal(err)
	}
	sameEverywhere(t, srv, a)
	before := srv.Status()
	logPath := before.Log

	if err := srv.OpenLog(logPath); err != nil { // reopen: the journal is read and compacted
		t.Fatal(err)
	}
	after := srv.Status()
	if after.Epoch != before.Epoch || after.Seq != before.Seq {
		t.Fatalf("epoch/seq %s/%d, was %s/%d", after.Epoch, after.Seq, before.Epoch, before.Seq)
	}
	srv.mu.Lock()
	tomb := 0
	for _, r := range srv.jr.revs {
		if r.Del {
			tomb++
		}
	}
	srv.mu.Unlock()
	if tomb != 1 {
		t.Errorf("%d tombstones after restart, want 1", tomb)
	}
	// The station reconnects by itself and carries on.
	a.waitOnline(t)
	logQSO(t, a, "SM5XY", "3")
	sameEverywhere(t, srv, a)
}

func TestPasswordAndRawProtocol(t *testing.T) {
	srv := newTestServer(t, "s3cret")
	addr := srv.Addr().String()
	ctx := context.Background()
	if _, _, err := network.Dial(ctx, addr, network.Hello{Station: "X1"}); err != network.ErrPasswordNeeded {
		t.Fatalf("no password: %v", err)
	}
	_, _, err := network.Dial(ctx, addr, network.Hello{Station: "X1", Password: "wrong"})
	if rej, ok := err.(*network.RejectError); !ok || rej.Reason != network.ReasonPassword {
		t.Fatalf("wrong password: %v", err)
	}
	c, w, err := network.Dial(ctx, addr, network.Hello{Station: "X1", Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if w.Header["ContestName"] == "" || w.Server.Epoch == "" {
		t.Fatalf("welcome %+v", w)
	}
	c.Send(network.Message{Kind: network.KindResume, Epoch: w.Server.Epoch, Seq: 0})
	next := func(kind network.Kind) network.Message {
		t.Helper()
		for {
			m, err := c.Read(3 * time.Second)
			if err != nil {
				t.Fatalf("waiting for %s: %v", kind, err)
			}
			if m.Kind == kind {
				return m
			}
		}
	}
	if m := next(network.KindCatchUp); m.Seq != 0 || len(m.Changes) != 0 {
		t.Fatalf("catch-up %+v", m)
	}
	q := &network.WireQSO{GUID: "11111111-2222-4333-8444-555555555555", Time: time.Now().UTC().Truncate(time.Second),
		Call: "DL1ABC", Band: "20", FreqHz: 14025300, Mode: "CW", Rcvd: "1", Origin: "X1"}
	c.Send(network.Message{Kind: network.KindPut, QSO: q})
	ack := next(network.KindAck)
	if ack.Seq != 1 || ack.Rev != 1 {
		t.Fatalf("ack %+v", ack)
	}
	// The frequency arrives as exactly the Hz sent.
	if got, _ := srv.Session().QSOByGUID(q.GUID); network.HzOf(got.FreqKHz) != 14025300 {
		t.Errorf("stored %v kHz", got.FreqKHz)
	}
	// Sent again (lost ack): acknowledged without a new change.
	c.Send(network.Message{Kind: network.KindPut, QSO: q})
	if again := next(network.KindAck); again.Seq != 0 || again.Rev != 1 {
		t.Errorf("repeat ack %+v", again)
	}
	// An edit based on an old revision is refused with the current version.
	q2 := *q
	q2.Rcvd = "9"
	c.Send(network.Message{Kind: network.KindPut, QSO: &q2, BaseRev: 0})
	if cf := next(network.KindConflict); cf.Rev != 1 || cf.Change == nil || cf.Change.QSO.Rcvd != "1" {
		t.Errorf("conflict %+v", cf)
	}
	c.Send(network.Message{Kind: network.KindPut, QSO: &q2, BaseRev: 1})
	if ack := next(network.KindAck); ack.Seq != 2 {
		t.Errorf("edit ack %+v", ack)
	}
	// The same station ID from another computer is refused; from the
	// same one it replaces the old link.
	c2, _, err := network.Dial(ctx, addr, network.Hello{Station: "X1", Password: "s3cret"})
	if err != nil {
		t.Fatalf("reconnect from the same host: %v", err)
	}
	c2.Close()
}

func TestSerialNumbersUnique(t *testing.T) {
	srv := newTestServer(t, "")
	addr := srv.Addr().String()
	got := make(chan int, 100)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, _, err := network.Dial(context.Background(), addr, network.Hello{Station: fmt.Sprintf("S%d", i)})
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			for j := 0; j < 10; j++ {
				c.Send(network.Message{Kind: network.KindNumberReq, Band: "20", Mode: "CW", ReqID: int64(j + 1)})
			}
			for n := 0; n < 10; {
				m, err := c.Read(3 * time.Second)
				if err != nil {
					t.Error(err)
					return
				}
				if m.Kind == network.KindNumber {
					got <- m.Nr
					n++
				}
			}
		}(i)
	}
	wg.Wait()
	close(got)
	seen := map[int]bool{}
	for n := range got {
		if seen[n] {
			t.Errorf("number %d handed out twice", n)
		}
		seen[n] = true
	}
	if len(seen) != 40 {
		t.Errorf("%d numbers", len(seen))
	}
}

func TestStationsSendUniqueSerials(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	// Each station waits for its reserved number, as an operator would
	// between QSOs; two stations log at the same time.
	reserved := func(st *station) {
		t.Helper()
		_, stn := st.m.Current()
		waitFor(t, "a reserved number", func() bool {
			stn.Session.NextSerial("20", "CW")
			return stn.Net.HasSerial("20", "CW")
		})
	}
	var wg sync.WaitGroup
	for _, st := range []*station{a, b} {
		wg.Add(1)
		go func(st *station) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				reserved(st)
				if _, err := st.ses().Log(app.Entry{Call: fmt.Sprintf("DL%dA%s", i, st.m.StationID()[:1]), FreqKHz: 14025, Mode: "CW", Rcvd: "1"}); err != nil {
					t.Error(err)
				}
			}
		}(st)
	}
	wg.Wait()
	sameEverywhere(t, srv, a, b)
	seen := map[int]string{}
	for _, q := range srv.Session().QSOs() {
		if other, dup := seen[q.Nr]; dup {
			t.Errorf("serial %d sent by %s and %s", q.Nr, other, q.OriginStnID)
		}
		seen[q.Nr] = q.OriginStnID
	}
	if len(seen) != 20 {
		t.Errorf("%d different serials, want 20", len(seen))
	}
}

func TestDiscovery(t *testing.T) {
	srv := newTestServer(t, "pw")
	srv.mu.Lock()
	udp := srv.udp.LocalAddr().String()
	srv.mu.Unlock()
	found, err := network.DiscoverAt(context.Background(), 300*time.Millisecond, []string{udp})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Name != "Test server" || !found[0].Auth || found[0].Contest == "" {
		t.Fatalf("found %+v", found)
	}
	if found[0].Addr != srv.Addr().String() {
		t.Errorf("address %s, want %s", found[0].Addr, srv.Addr())
	}
}

func TestClustersSpotsReachStations(t *testing.T) {
	// Two fake cluster nodes spot the same call; stations get it once.
	node := func(line string) string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					defer c.Close()
					fmt.Fprint(c, "login: ")
					bufio.NewReader(c).ReadString('\n')
					fmt.Fprint(c, "\r\nHello K1ABC\r\n"+line+"\r\n")
					time.Sleep(5 * time.Second)
				}()
			}
		}()
		return ln.Addr().String()
	}
	n1 := node("DX de SM7IUN:     14025.0  JA1XYZ       CW 25 dB 29 WPM CQ        1234Z")
	n2 := node("DX de OH8X:       14025.1  JA1XYZ       CW 18 dB 28 WPM CQ        1234Z")
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	_, st := a.m.Current()
	if got, want := st.ClusterVia(), "Spots come from the network server, which has no cluster set up"; got != want {
		t.Errorf("RUN's Cluster window before: %q, want %q", got, want)
	}
	if err := st.ConnectCluster(n1); !errors.Is(err, app.ErrClusterOnServer) {
		t.Errorf("a station on the server connected to a cluster itself: %v", err)
	}
	cfg := srv.Config()
	cfg.Clusters = []ClusterConfig{{Node: n1, Enabled: true}, {Node: n2, Enabled: true}}
	if err := srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both clusters connected", func() bool {
		cs := srv.Clusters()
		return len(cs) == 2 && cs[0].State == ClusterConnected && cs[1].State == ClusterConnected
	})
	// The stations are told the state, also one joining later.
	want := "Via the network server: " + n1 + " connected · " + n2 + " connected"
	waitFor(t, "the clusters' state at RUN", func() bool { return st.ClusterVia() == want })
	if got := join(t, srv, "MULT", "").st().ClusterVia(); got != want {
		t.Errorf("a station joining later: %q, want %q", got, want)
	}
	waitFor(t, "the spot in A's band map", func() bool { return len(st.BandMap.Band("20", 0)) == 1 })
	if e := st.BandMap.Band("20", 0)[0]; e.Call != "JA1XYZ" || e.Count != 1 {
		t.Errorf("band map entry %+v (spotted on two nodes, passed on once)", e)
	}
}

func TestChatKeptAndSent(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	if err := a.net().SendChat("", "need a 10m mult"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "chat at B", func() bool {
		ch := b.net().Chat()
		return len(ch) == 1 && ch[0].From == "RUN" && ch[0].Text == "need a 10m mult"
	})
	if err := srv.SendChat("RUN", "only for RUN"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "private chat at A", func() bool { return len(a.net().Chat()) == 2 })
	time.Sleep(50 * time.Millisecond)
	if len(b.net().Chat()) != 1 {
		t.Error("a line to RUN reached MULT")
	}
	// A station joining later gets the history.
	c := join(t, srv, "STN3", "")
	if len(c.net().Chat()) != 1 { // the public line; the private one is the server's and RUN's
		t.Logf("history at a new station: %+v", c.net().Chat())
	}
}

func TestSlowStationIsDisconnected(t *testing.T) {
	srv := newTestServer(t, "")
	slow, w, err := network.Dial(context.Background(), srv.Addr().String(), network.Hello{Station: "SLOW"})
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	slow.Send(network.Message{Kind: network.KindResume, Epoch: w.Server.Epoch})
	// SLOW never reads; the server must not wait for it.
	text := strings.Repeat("x", 1000)
	start := time.Now()
	for i := 0; i < 20000 && srv.clientByID("SLOW") != nil; i++ {
		srv.SendChat("", text)
	}
	if srv.clientByID("SLOW") != nil {
		t.Fatal("a station that does not read is still connected")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("sending took %v", d)
	}
}

func TestLatencyLoopback(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	for i := 0; i < 5; i++ {
		logQSO(t, a, fmt.Sprintf("DL%dABC", i), "1")
	}
	sameEverywhere(t, srv, a, b)
	ch := b.ses().Events.Subscribe()
	defer b.ses().Events.Unsubscribe(ch)
	start := time.Now()
	logQSO(t, a, "JA1XYZ", "2")
	for time.Since(start) < 2*time.Second {
		select {
		case ev := <-ch:
			if ev.Type == app.EventRescore && strings.Contains(calls(b.ses()), "JA1XYZ") {
				d := time.Since(start)
				t.Logf("logged at A, scored at B after %v", d)
				if d > 50*time.Millisecond {
					t.Errorf("took %v", d)
				}
				return
			}
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatal("never arrived")
}

func (s *Server) digestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.digests
}

// stationIDs lists the server's stations as "ID" or "ID(off)".
func stationIDs(s *Server) string {
	var out []string
	for _, in := range s.Stations() {
		id := in.ID
		if !in.Online {
			id += "(off)"
		}
		out = append(out, id)
	}
	return strings.Join(out, " ")
}

func TestStationRenameListedOnce(t *testing.T) {
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	join(t, srv, "MULT", "")
	waitFor(t, "two stations", func() bool { return stationIDs(srv) == "MULT RUN" })

	// A changes its station ID: the station restarts and reconnects
	// under the new one, which replaces the old entry.
	cfg := a.m.Settings()
	cfg.Network.StationID = "RUN2"
	if err := a.m.SetSettings(cfg); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "RUN renamed to RUN2", func() bool { return stationIDs(srv) == "MULT RUN2" })
	a.waitOnline(t)
	waitFor(t, "the stations' list", func() bool {
		var ids []string
		for _, in := range a.net().Stations() {
			ids = append(ids, in.ID)
		}
		return strings.Join(ids, " ") == "MULT RUN2"
	})

	// Another station taking a connected station's ID is still refused.
	_, _, err := network.Dial(t.Context(), srv.Addr().String(), network.Hello{Station: "MULT", Client: "someoneelse"})
	if re, ok := err.(*network.RejectError); !ok || re.Reason != network.ReasonStationID {
		t.Errorf("duplicate station ID: %v", err)
	}
}

func TestRecentSpotsSentOnConnect(t *testing.T) {
	srv := newTestServer(t, "")
	now := time.Now().UTC()
	srv.clusters.spot(cluster.Spot{Call: "JA1XYZ", FreqKHz: 14025.0, Spotter: "SM7IUN", Source: "RBN", Time: now.Add(-10 * time.Minute)}, nil)
	srv.clusters.spot(cluster.Spot{Call: "VK2ABC", FreqKHz: 7012.5, Spotter: "OH8X", Source: "VE7CC", Time: now}, nil)
	// One passed on 40 minutes ago is no longer replayed.
	srv.clusters.mu.Lock()
	srv.clusters.sent["15|ZS1A"] = sentSpot{Spot: network.Spot{Call: "ZS1A", FreqHz: 21010000, Time: now.Add(-40 * time.Minute)},
		Sent: time.Now().Add(-40 * time.Minute)}
	srv.clusters.mu.Unlock()
	if got := len(srv.RecentSpots()); got != 2 {
		t.Fatalf("%d recent spots, want 2", got)
	}

	a := join(t, srv, "RUN", "")
	_, st := a.m.Current()
	waitFor(t, "the recent spots in the band map", func() bool { return len(st.BandMap.All()) == 2 })
	if e := st.BandMap.Band("20", 0); len(e) != 1 || e[0].Call != "JA1XYZ" || e[0].FreqKHz != 14025.0 ||
		!e[0].Time.Equal(now.Add(-10*time.Minute)) || e[0].Source != "RBN" {
		t.Errorf("20 m band map %+v", e)
	}

	// The spots outlast a server restart.
	cfgPath := srv.cfgPath
	srv.Close()
	again, err := New(cfgPath, refData(t))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got := again.RecentSpots(); len(got) != 2 || got[0].Call != "JA1XYZ" || got[1].Call != "VK2ABC" {
		t.Errorf("spots after a restart: %+v", got)
	}
}

func TestSpotModeFilter(t *testing.T) {
	srv := newTestServer(t, "")
	now := time.Now().UTC()
	srv.clusters.spot(cluster.Spot{Call: "JA1XYZ", FreqKHz: 14074, Comment: "FT8 -10 dB", Time: now}, nil)
	cfg := srv.Config()
	cfg.HideSpotModes = []string{"dg", "PH", "nonsense"}
	if err := srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if got := srv.Config().HideSpotModes; !slices.Equal(got, []string{cluster.ModePhone, cluster.ModeDigital}) {
		t.Errorf("saved filter %v", got)
	}
	srv.clusters.spot(cluster.Spot{Call: "K1XM", FreqKHz: 14025, Comment: "CW 20 dB 28 WPM", Time: now}, nil)
	srv.clusters.spot(cluster.Spot{Call: "W1AW", FreqKHz: 14250, Time: now}, nil)                  // phone by the band plan
	srv.clusters.spot(cluster.Spot{Call: "VK2ABC", FreqKHz: 7074, Comment: "FT4", Time: now}, nil) // digital
	// The FT8 spot passed on before the filter is no longer replayed either.
	got := srv.RecentSpots()
	if len(got) != 1 || got[0].Call != "K1XM" {
		t.Errorf("spots passed on: %+v", got)
	}
	again, err := LoadConfig(srv.cfgPath)
	if err != nil || !slices.Equal(again.HideSpotModes, []string{cluster.ModePhone, cluster.ModeDigital}) {
		t.Errorf("server.json filter %v %v", again.HideSpotModes, err)
	}
}

// lockLog locks the master log as another program would.
func lockLog(t *testing.T, srv *Server) (unlock func()) { return lockFile(t, srv.Status().Log) }

func lockFile(t *testing.T, path string) (unlock func()) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("begin immediate"); err != nil {
		t.Fatal(err)
	}
	return func() { db.Exec("rollback"); db.Close() }
}

// TestUnsavedChangeIsKept: a QSO the server cannot save is not
// acknowledged; the station keeps it and it arrives later, everywhere.
func TestUnsavedChangeIsKept(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a, b)
	warned, atA := srv.Events.Subscribe(), a.ses().Events.Subscribe()

	unlock := lockLog(t, srv)
	logQSO(t, a, "OH2AB", "2")
	for i, ch := range []chan app.Event{warned, atA} {
		timeout := time.After(5 * time.Second)
		for ev := (app.Event{}); ev.Type != EventWarning; { // both buses call it "warning"
			select {
			case ev = <-ch:
			case <-timeout:
				t.Fatalf("no warning at %s", []string{"the server", "the station"}[i])
			}
		}
	}
	if got := serverCalls(srv); got != "DL1ABC/1" || a.net().Status().Pending != 1 || calls(b.ses()) != "DL1ABC/1" {
		t.Errorf("unsaved: server %q, A pending %d, B %q", got, a.net().Status().Pending, calls(b.ses()))
	}
	unlock()
	waitFor(t, "the QSO sent again", func() bool { return a.net().Status().Pending == 0 })
	sameEverywhere(t, srv, a, b)

	if err := srv.OpenLog(srv.Status().Log); err != nil { // and it is still there after a restart
		t.Fatal(err)
	}
	a.waitOnline(t)
	sameEverywhere(t, srv, a, b)
	if got := calls(a.ses()); got != "DL1ABC/1 OH2AB/2" {
		t.Errorf("A has %q", got)
	}
}

// TestJournalWriteFails: a QSO stored but not journalled is refused, and
// sending it again completes it.
func TestJournalWriteFails(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a, b)
	srv.mu.Lock()
	f := srv.jr.f
	srv.jr.f, _ = os.Open(srv.jr.path) // read-only: writes fail
	srv.mu.Unlock()
	q := a.ses().QSOs()[0]
	q.Rcvd = "7"
	if err := a.ses().Update(q); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the edit in the log", func() bool { return serverCalls(srv) == "DL1ABC/7" })
	if calls(b.ses()) != "DL1ABC/1" || a.net().Status().Pending != 1 {
		t.Errorf("B %q, A pending %d", calls(b.ses()), a.net().Status().Pending)
	}
	srv.mu.Lock()
	srv.jr.f.Close()
	srv.jr.f = f
	srv.mu.Unlock()
	sameEverywhere(t, srv, a, b)
}

// TestJournalTailLost: the disk lost the journal's last lines in a power
// cut. The stations have seen those seqs; they must still take the
// changes that follow.
func TestJournalTailLost(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a, b)
	for i := range 4 {
		q := a.ses().QSOs()[0]
		q.Rcvd = fmt.Sprint(10 + i)
		if err := a.ses().Update(q); err != nil {
			t.Fatal(err)
		}
		sameEverywhere(t, srv, a, b)
	}
	path := srv.Status().Log
	srv.Stop()
	srv.closeLog()
	j, err := os.ReadFile(path + JournalExt)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(j), "\n")
	if err := os.WriteFile(path+JournalExt, []byte(lines[0]+lines[1]), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := srv.OpenLog(path); err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	a.waitOnline(t)
	b.waitOnline(t)
	logQSO(t, b, "SM5XY", "2")
	sameEverywhere(t, srv, a, b)

	// The skipped seqs stay skipped after a restart without changes.
	seq := srv.Status().Seq
	for range 2 {
		if err := srv.OpenLog(path); err != nil {
			t.Fatal(err)
		}
	}
	if got := srv.Status().Seq; got != seq {
		t.Errorf("seq %d after clean restarts, was %d", got, seq)
	}
}

// TestJournalTornLine: half a line left by a failed write spoils no other.
func TestJournalTornLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j")
	j, _, err := openJournal(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	j.f.WriteString(`{"guid":"half`)
	j.torn = true
	if err := j.add([]journalLine{{GUID: "B", rev: rev{By: "RUN"}}}); err != nil {
		t.Fatal(err)
	}
	j.close()
	j, _, err = openJournal(path, []string{"B"})
	if err != nil {
		t.Fatal(err)
	}
	defer j.close()
	if r := j.revs["B"]; len(j.revs) != 1 || r.Seq != 1 || j.seq != 1 {
		t.Errorf("revs %v, seq %d", j.revs, j.seq)
	}
}

// TestForeignLogUnchanged: a .dxn is served from an .opl copy.
func TestForeignLogUnchanged(t *testing.T) {
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a)
	own := srv.Status().Log
	srv.Stop()
	srv.closeLog()

	// A log served by an earlier version: the .dxn has a journal, and an
	// unrelated .opl of the same name is there too.
	dxn := filepath.Join(t.TempDir(), "old.dxn")
	for from, to := range map[string]string{own: dxn, own + JournalExt: dxn + JournalExt} {
		if err := fsutil.CopyFile(from, to, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opl := strings.TrimSuffix(dxn, ".dxn") + ".opl"
	if err := os.WriteFile(opl, []byte("another log"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(dxn)
	var used string
	for range 2 { // the second time opens the same copy
		if err := srv.OpenLog(dxn); err != nil {
			t.Fatal(err)
		}
		if used == "" {
			used = srv.Status().Log
			if err := srv.Start(); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the station back", func() bool { return srv.Status().Stations == 1 }) // the epoch is the same
			a.waitOnline(t)
			logQSO(t, a, "OH2AB", "2")
			sameEverywhere(t, srv, a)
		}
	}
	if srv.Status().Log != used || filepath.Base(used) != "old-server.opl" || serverCalls(srv) != "DL1ABC/1 OH2AB/2" {
		t.Errorf("serves %s (first %s): %q", srv.Status().Log, used, serverCalls(srv))
	}
	if after, _ := os.ReadFile(dxn); !bytes.Equal(before, after) {
		t.Error("the .dxn was written")
	}

	// Without a journal it is the plain copy.
	dxl := filepath.Join(t.TempDir(), "x.dxl")
	if err := fsutil.CopyFile(dxn, dxl, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := srv.OpenLog(dxl); err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(srv.Status().Log); got != "x.opl" {
		t.Errorf("serves %s", got)
	}
}

// TestBadLogKeepsServing: a log that cannot be opened leaves the one
// being served, and its stations, alone.
func TestBadLogKeepsServing(t *testing.T) {
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	bad := filepath.Join(t.TempDir(), "bad.opl")
	if err := os.WriteFile(bad, []byte(strings.Repeat("not a log ", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	want := srv.Status().Log
	if err := srv.OpenLog(bad); err == nil {
		t.Fatal("a file that is no log was opened")
	}
	if err := srv.CreateLog(filepath.Join(t.TempDir(), "x.opl"), "NOCONTEST", scoring.Station{Call: "K1ABC"}); err == nil {
		t.Fatal("a log of an unknown contest was made")
	}
	if st := srv.Status(); !st.Running || st.Log != want || st.Stations != 1 {
		t.Errorf("status %+v", st)
	}
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a)
}

// TestStopDuringHandshake: a station that was joining when the server
// stopped does not get in.
func TestStopDuringHandshake(t *testing.T) {
	srv := newTestServer(t, "")
	nc, err := net.Dial("tcp", srv.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c := network.NewConn(nc)
	defer c.Close()
	if m, err := c.Read(5 * time.Second); err != nil || m.Kind != network.KindChallenge {
		t.Fatalf("%q, %v", m.Kind, err)
	}
	srv.Stop()
	c.Send(network.Message{Kind: network.KindHello, Proto: network.Proto, Station: "LATE"})
	if m, err := c.Read(5 * time.Second); err == nil {
		t.Errorf("answered %q after Stop", m.Kind)
	}
	if n := srv.Status().Stations; n != 0 {
		t.Errorf("%d stations on a stopped server", n)
	}
}

// TestLongChatLine: a long line is cut and hides no other, also in a chat
// file written before lines were cut.
func TestLongChatLine(t *testing.T) {
	srv := newTestServer(t, "")
	srv.SendChat("", "before")
	srv.SendChat("", strings.Repeat("é", 70000))
	if c := srv.Chat(); len([]rune(c[1].Text)) != maxChatText+1 {
		t.Errorf("%d characters kept", len([]rune(c[1].Text)))
	}
	path := srv.Status().Log
	f, err := os.OpenFile(path+ChatExt, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, `{"from":"RUN","text":"%s"}`+"\n"+`{"from":"RUN","te`, strings.Repeat("x", 100000)) // the last one torn
	f.Close()
	if err := srv.OpenLog(path); err != nil {
		t.Fatal(err)
	}
	srv.SendChat("", "after")
	for range 2 {
		c := srv.Chat()
		if len(c) != 4 || c[0].Text != "before" || c[3].Text != "after" {
			t.Fatalf("%d chat lines", len(c))
		}
		if err := srv.OpenLog(path); err != nil {
			t.Fatal(err)
		}
	}
}

// heldStore is a credential store that waits for the operator.
type heldStore struct {
	secret.Store
	asked, answer chan struct{}
	sets          atomic.Int32
}

func (h *heldStore) Set(account, value string) error {
	h.sets.Add(1)
	h.asked <- struct{}{}
	<-h.answer
	return errors.New("refused")
}

// TestPasswordStoreDoesNotBlock: while the credential store waits, the
// server goes on; it is asked only when the password changes.
func TestPasswordStoreDoesNotBlock(t *testing.T) {
	srv := newTestServer(t, "")
	held := &heldStore{Store: Secrets, asked: make(chan struct{}, 1), answer: make(chan struct{})}
	old := Secrets
	Secrets = held
	defer func() { Secrets = old }()

	srv.Stop() // a changed password restarts a running server
	cfg := srv.Config()
	cfg.Password = "secret"
	done := make(chan error)
	go func() { done <- srv.SetConfig(cfg) }()
	<-held.asked
	status := make(chan Status, 1)
	go func() { status <- srv.Status() }()
	select {
	case <-status:
	case <-time.After(5 * time.Second):
		t.Error("the server waits for the credential store")
	}
	close(held.answer)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The store refused it: it is in the file, and stays there.
	cfg.Name = "Renamed"
	if err := srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if n := held.sets.Load(); n != 1 {
		t.Errorf("the store was asked %d times for one change", n)
	}
	b, _ := os.ReadFile(srv.cfgPath)
	if !strings.Contains(string(b), `"password": "secret"`) || !strings.Contains(string(b), "Renamed") {
		t.Errorf("configuration file: %s", b)
	}
}

func TestClusterReconnectPause(t *testing.T) {
	for _, tt := range []struct{ last, up, want time.Duration }{
		{0, 0, firstWait},
		{firstWait, 0, 2 * firstWait},
		{firstWait, time.Second, 2 * firstWait}, // connected and dropped at once
		{40 * time.Second, time.Second, maxWait},
		{maxWait, 0, maxWait},
		{maxWait, time.Hour, firstWait},
	} {
		if got := nextWait(tt.last, tt.up); got != tt.want {
			t.Errorf("after %v and %v connected: %v, want %v", tt.last, tt.up, got, tt.want)
		}
	}
}

// TestCatchUpInParts: a long catch-up comes in several messages.
func TestCatchUpInParts(t *testing.T) {
	srv := newTestServer(t, "")
	srv.mu.Lock()
	srv.part = 2
	srv.mu.Unlock()
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	b.net().SetOnline(false)
	waitFor(t, "B offline", func() bool { return b.net().Status().State == app.NetOffline })
	for i := range 7 {
		logQSO(t, a, fmt.Sprintf("DL%dABC", i), "1")
	}
	logQSO(t, b, "OH2AB", "2")
	sameEverywhere(t, srv, a)
	b.net().SetOnline(true) // a resume
	b.waitOnline(t)
	c := join(t, srv, "NEW", "") // a digest
	sameEverywhere(t, srv, a, b, c)
	if n := len(c.ses().QSOs()); n != 8 {
		t.Errorf("%d QSOs, want 8", n)
	}
	if n := len(b.net().Conflicts()) + len(c.net().Conflicts()); n != 0 {
		t.Errorf("%d conflicts", n)
	}
}

// rawStation joins srv as a bare connection that has caught up.
func rawStation(t testing.TB, srv *Server, id string) *network.Conn {
	t.Helper()
	c, _, err := network.Dial(context.Background(), srv.Addr().String(), network.Hello{Station: id, Client: id})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.Send(network.Message{Kind: network.KindDigest})
	for {
		m, err := c.Read(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if m.Kind == network.KindCatchUp && !m.More {
			return c
		}
	}
}

// wireQSO is the i-th of a series of different QSOs.
func wireQSO(i int) *network.WireQSO {
	return &network.WireQSO{GUID: logstore.NewGUID(), Time: time.Date(2026, 5, 30, 0, 0, i, 0, time.UTC),
		Call: fmt.Sprintf("DL%d%c%c%c", i%10, 'A'+rune(i/6760%26), 'A'+rune(i/260%26), 'A'+rune(i/10%26)),
		Band: "20", FreqHz: 14025000, Mode: "CW", RST: "599", RSTRcvd: "599", Nr: i + 1, Rcvd: fmt.Sprint(i + 1), Origin: "RAW"}
}

// TestCloseWhileUploading: QSOs of a station that are still being read
// when the log is closed or another one opened neither crash the server
// nor end up in the other log.
func TestCloseWhileUploading(t *testing.T) {
	for _, other := range []bool{true, false} {
		srv := newTestServer(t, "")
		c := rawStation(t, srv, "RAW")
		for i := range 2000 {
			c.Send(network.Message{Kind: network.KindPut, QSO: wireQSO(i)})
		}
		waitFor(t, "the first QSOs", func() bool { return srv.Status().QSOs > 10 })
		if !other {
			srv.Close()
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if err := srv.CreateLog(filepath.Join(t.TempDir(), "other.opl"), "CQWPX", scoring.Station{Call: "K2NEW"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if n := srv.Status().QSOs; n != 0 {
			t.Errorf("%d QSOs of the old log in the new one", n)
		}
	}
}

// TestStationCannotStore: changes that arrive while the station's own log
// cannot be written come again when it can: new QSOs, edits and deletes.
func TestStationCannotStore(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	logQSO(t, a, "DL1ABC", "1")
	logQSO(t, a, "OH2AB", "2")
	sameEverywhere(t, srv, a, b)
	warned := b.ses().Events.Subscribe()
	unlock := lockFile(t, b.ses().Store.Path())
	qs := a.ses().QSOs()
	qs[0].Rcvd = "777"
	if err := a.ses().Update(qs[0]); err != nil {
		t.Fatal(err)
	}
	if err := a.ses().Delete(qs[1].ID); err != nil {
		t.Fatal(err)
	}
	logQSO(t, a, "G4XYZ", "3")
	for ev := range warned {
		if ev.Type == app.EventWarning {
			break
		}
	}
	unlock()
	sameEverywhere(t, srv, a, b)
	if got := sortedCalls(calls(b.ses())); got != "DL1ABC/777 G4XYZ/3" {
		t.Errorf("B has %q", got)
	}
}

// forward is another address of srv; each connection waits delay first.
func forward(t *testing.T, srv *Server, delay *atomic.Int64) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	to := srv.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				time.Sleep(time.Duration(delay.Load()))
				d, err := net.Dial("tcp", to)
				if err != nil {
					return
				}
				defer d.Close()
				go func() { io.Copy(d, c); d.Close() }()
				io.Copy(c, d)
			}()
		}
	}()
	return ln.Addr().String()
}

// TestJoinAtNewAddress: the server moved, and the operator connects to
// its new address with the log open.
func TestJoinAtNewAddress(t *testing.T) {
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a)
	addr := forward(t, srv, new(atomic.Int64))
	if err := a.m.Join(context.Background(), addr, ""); err != nil {
		t.Fatal(err)
	}
	if got := a.net().Status().Addr; got != addr {
		t.Errorf("the link uses %s, joined %s", got, addr)
	}
	a.waitOnline(t)
	sameEverywhere(t, srv, a)
}

// TestOfflineWhileConnecting: OFFLINE ends a connection attempt.
func TestOfflineWhileConnecting(t *testing.T) {
	srv := newTestServer(t, "")
	var delay atomic.Int64
	addr := forward(t, srv, &delay)
	a := join(t, srv, "RUN", "")
	if err := a.m.Join(context.Background(), addr, ""); err != nil {
		t.Fatal(err)
	}
	a.waitOnline(t)
	a.net().SetOnline(false)
	waitFor(t, "offline", func() bool { return !a.net().Connected() && a.net().Status().State == app.NetOffline })
	delay.Store(int64(500 * time.Millisecond))
	a.net().SetOnline(true)
	waitFor(t, "connecting", func() bool { return a.net().Status().State == app.NetConnecting })
	a.net().SetOnline(false)
	waitFor(t, "offline at once", func() bool { return a.net().Status().State == app.NetOffline })
	time.Sleep(time.Second)
	if st := a.net().Status(); st.State != app.NetOffline || srv.Status().Stations != 0 {
		t.Errorf("OFFLINE, but %q with %d stations on the server", st.State, srv.Status().Stations)
	}
	delay.Store(0)
	a.net().SetOnline(true)
	a.waitOnline(t)
}

// TestRefusedStationStops: after the password was changed a station tells
// its operator and stops trying, and gets in by joining again.
func TestRefusedStationStops(t *testing.T) {
	srv := newTestServer(t, "one")
	a := join(t, srv, "RUN", "one")
	events := a.ses().Events.Subscribe()
	cfg := srv.Config()
	cfg.Password = "two"
	if err := srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	warnings, tries, end := 0, 0, time.After(5*time.Second)
	for done := false; !done; {
		select {
		case ev := <-events:
			if ev.Type == app.EventWarning {
				warnings++
			}
			if m, ok := ev.Data.(network.Message); ok && m.Text == app.NetConnecting {
				tries++
			}
		case <-end:
			done = true
		}
	}
	if st := a.net().Status(); warnings != 1 || tries > 2 || !strings.Contains(st.Err, network.ReasonPassword) {
		t.Errorf("%d warnings, %d attempts, %+v", warnings, tries, st)
	}
	if err := a.m.Join(context.Background(), srv.Addr().String(), "two"); err != nil {
		t.Fatal(err)
	}
	a.waitOnline(t)
}

// TestPrivateChatStaysPrivate: a station that connects gets its own
// private chat, not that of others.
func TestPrivateChatStaysPrivate(t *testing.T) {
	srv := newTestServer(t, "")
	a := join(t, srv, "RUN", "")
	b := join(t, srv, "MULT", "")
	a.net().SendChat("", "to all")
	a.net().SendChat("mult", "to MULT")
	waitFor(t, "chat", func() bool { return len(srv.Chat()) == 2 && len(b.net().Chat()) == 2 })
	for _, st := range []*station{a, b} { // both see it again after reconnecting
		st.net().SetOnline(false)
		waitFor(t, "offline", func() bool { return !st.net().Connected() })
		st.net().SetOnline(true)
		st.waitOnline(t)
		if n := len(st.net().Chat()); n != 2 {
			t.Errorf("%d lines", n)
		}
	}
	if c := join(t, srv, "THIRD", "").net().Chat(); len(c) != 1 || c[0].Text != "to all" {
		t.Errorf("THIRD got %+v", c)
	}
}

// TestQSOsWithoutGUID: QSOs of a log without GUIDs reach the stations,
// and keep the GUID they get.
func TestQSOsWithoutGUID(t *testing.T) {
	srv := newTestServer(t, "")
	path := filepath.Join(t.TempDir(), "old.opl")
	old, err := app.NewLog(refData(t), path, "CQWPX", scoring.Station{Call: "K1ABC"})
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range []string{"DL1ABC", "OH2AB"} {
		if _, err := old.Log(app.Entry{Call: call, FreqKHz: 14025, Mode: "CW", Rcvd: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("update qsodata set qsoguid=null"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := srv.OpenLog(path); err != nil {
		t.Fatal(err)
	}
	guids := srv.Session().GUIDs()
	a := join(t, srv, "RUN", "")
	if got := calls(a.ses()); got != "DL1ABC/1 OH2AB/1" {
		t.Errorf("station has %q", got)
	}
	if err := srv.OpenLog(path); err != nil {
		t.Fatal(err)
	}
	if got := srv.Session().GUIDs(); !slices.Equal(got, guids) || got[0] == "" {
		t.Errorf("GUIDs %q, then %q", guids, got)
	}
}

// failingListener fails the first Accept calls.
type failingListener struct {
	net.Listener
	fail atomic.Int32
}

func (l *failingListener) Accept() (net.Conn, error) {
	if l.fail.Add(-1) >= 0 {
		return nil, errors.New("too many open files")
	}
	return l.Listener.Accept()
}

// TestAcceptGoesOn: the server takes connections again after failing to,
// warns once, and ends with its listener.
func TestAcceptGoesOn(t *testing.T) {
	srv := newTestServer(t, "")
	events := srv.Events.Subscribe()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fl := &failingListener{Listener: ln}
	fl.fail.Store(3)
	done := make(chan struct{})
	go func() { srv.accept(fl); close(done) }()
	c, _, err := network.Dial(context.Background(), ln.Addr().String(), network.Hello{Station: "RUN"})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	ln.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("still accepting")
	}
	warnings := 0
	for len(events) > 0 {
		if ev := <-events; ev.Type == EventWarning {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings", warnings)
	}
}

// TestSentSerialIsLogged: a QSO is logged with the number that was sent,
// also when the link drops in between.
func TestSentSerialIsLogged(t *testing.T) {
	srv := newTestServer(t, "")
	b := join(t, srv, "MULT", "")
	rawStation(t, srv, "RUN").Send(network.Message{Kind: network.KindNumberReq, Band: "20", Mode: "CW", ReqID: 1})
	waitFor(t, "RUN's number", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return srv.numbers[""] == 1 })
	b.ses().NextSerial("20", "CW")
	waitFor(t, "MULT's number", func() bool { return b.net().HasSerial("20", "CW") })
	e := app.Entry{Call: "DL1ABC", FreqKHz: 14025, Mode: "CW", Rcvd: "5"}
	e.Sent = b.ses().SerialFor(e)
	if text := b.ses().Message("2", false, e); e.Sent.Nr != 2 || !strings.Contains(text, "2") {
		t.Fatalf("number %d, message %q", e.Sent.Nr, text)
	}
	srv.Stop()
	waitFor(t, "the drop", func() bool { return !b.net().HasSerial("20", "CW") })
	if q, err := b.ses().Log(e); err != nil || q.Nr != 2 {
		t.Errorf("logged %d, %v", q.Nr, err)
	}
	e.Sent.Key = "another sequence" // the band changed where each has its own
	if got := b.ses().SerialFor(e).Nr; got != 3 {
		t.Errorf("next number %d", got)
	}
}

// TestEditOpenedBeforeAChange: an edit opened before another station's
// change arrived does not overwrite it unseen.
func TestEditOpenedBeforeAChange(t *testing.T) {
	srv := newTestServer(t, "")
	a, b := join(t, srv, "RUN", ""), join(t, srv, "MULT", "")
	logQSO(t, a, "DL1ABC", "1")
	sameEverywhere(t, srv, a, b)
	base := b.ses().QSOs()[0] // B opens the edit window
	theirs := a.ses().QSOs()[0]
	theirs.Rcvd = "111"
	if err := a.ses().Update(theirs); err != nil {
		t.Fatal(err)
	}
	sameEverywhere(t, srv, a, b)
	mine := *base
	mine.Call = "DL1ABD"
	var c *app.EditConflict
	if err := b.ses().UpdateFrom(base, &mine); !errors.As(err, &c) || c.Now.Rcvd != "111" {
		t.Fatalf("overwrote A's change: %v", err)
	}
	if err := b.ses().UpdateFrom(&c.Now, &mine); err != nil {
		t.Fatal(err)
	}
	sameEverywhere(t, srv, a, b)
	if got := calls(a.ses()); got != "DL1ABD/1" {
		t.Errorf("A has %q", got)
	}
}

// TestSecondServerIsRefused: two servers cannot serve one log.
func TestSecondServerIsRefused(t *testing.T) {
	srv := newTestServer(t, "")
	path := srv.Status().Log
	other, err := New(filepath.Join(t.TempDir(), "server.json"), refData(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	if err := other.OpenLog(path); err == nil || !strings.Contains(err.Error(), "another OpenLog server") {
		t.Fatalf("second server: %v", err)
	}
	if err := srv.OpenLog(path); err != nil { // the same server may, again
		t.Fatal(err)
	}
	srv.Close()
	if err := other.OpenLog(path); err != nil {
		t.Errorf("after the first closed: %v", err)
	}
}

// TestChangesStoredTogether: changes that arrive together, with several of
// one QSO, a conflict, a delete and a repeat among them, end as if they
// had come one by one, with the acks in order.
func TestChangesStoredTogether(t *testing.T) {
	srv := newTestServer(t, "")
	b := join(t, srv, "MULT", "")
	c := rawStation(t, srv, "RAW")
	var ms []network.Message
	put := func(guid string, nr int, call string, base int64) {
		w := wireQSO(nr)
		w.GUID, w.Call = guid, call
		ms = append(ms, network.Message{Kind: network.KindPut, QSO: w, BaseRev: base})
	}
	put("a", 1, "DL1A", 0)                                                         // 1
	put("b", 2, "DL1B", 0)                                                         // 2
	put("c", 3, "DL1C", 0)                                                         // 3
	put("a", 1, "DL2A", 1)                                                         // 4: an edit based on the first
	put("b", 2, "DL2B", 7)                                                         // a conflict
	put("c", 3, "DL1C", 0)                                                         // sent again
	ms = append(ms, network.Message{Kind: network.KindDel, GUID: "c", BaseRev: 3}) // 5
	put("d", 4, "DL1D", 0)                                                         // 6
	var cl *client
	waitFor(t, "RAW", func() bool {
		cl = srv.clientByID("RAW")
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return cl != nil && cl.live
	})
	srv.handleAll(cl, ms)
	want := []string{"ack a 1", "ack b 2", "ack c 3", "conflict b 2", "ack c 3", "ack a 4", "ack c 5", "ack d 6"}
	var got []string
	for len(got) < len(want) {
		m, err := c.Read(5 * time.Second)
		if err != nil {
			t.Fatal(err, got)
		}
		if m.Kind == network.KindAck || m.Kind == network.KindConflict {
			got = append(got, fmt.Sprintf("%s %s %d", m.Kind, m.GUID, m.Rev))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("answers %q\nwant    %q", got, want)
	}
	sameEverywhere(t, srv, b)
	if got := sortedCalls(calls(b.ses())); got != sortedCalls(calls(srv.Session())) || !strings.Contains(got, "DL2A/") || strings.Contains(got, "DL1C/") {
		t.Errorf("B has %q", got)
	}
}

// TestUploadRefusedTogether: when the log cannot be written nothing of a
// batch is acknowledged, and all of it can be sent again.
func TestUploadRefusedTogether(t *testing.T) {
	srv := newTestServer(t, "")
	c := rawStation(t, srv, "RAW")
	const n = 250
	send := func(want network.Kind) {
		t.Helper()
		for i := range n {
			w := wireQSO(i)
			w.GUID = fmt.Sprint("q", i)
			c.Send(network.Message{Kind: network.KindPut, QSO: w})
		}
		for i := 0; i < n; {
			m, err := c.Read(30 * time.Second)
			if err != nil {
				t.Fatal(err)
			}
			switch m.Kind {
			case network.KindAck, network.KindRefused, network.KindConflict:
				if m.Kind != want {
					t.Fatalf("%s, want %s", m.Kind, want)
				}
				i++
			}
		}
	}
	srv.mu.Lock() // a journal that cannot be written
	good := srv.jr.f
	srv.jr.f, _ = os.Open(srv.jr.path)
	bad := srv.jr.f
	srv.mu.Unlock()
	send(network.KindRefused)
	srv.mu.Lock()
	bad.Close()
	srv.jr.f, srv.storeRetry = good, time.Time{}
	if srv.jr.seq != 0 {
		t.Errorf("seq %d after refusing", srv.jr.seq)
	}
	srv.mu.Unlock()
	send(network.KindAck)
	if st := srv.Status(); st.QSOs != n || st.Seq != n {
		t.Errorf("%d QSOs, seq %d", st.QSOs, st.Seq)
	}
}

// TestOthersKeepUpWithUpload: a station stores the QSOs another one
// uploads together, not one by one, which would keep its own acks waiting.
func TestOthersKeepUpWithUpload(t *testing.T) {
	srv := newTestServer(t, "")
	b := join(t, srv, "MULT", "")
	var stored atomic.Int64
	events := b.ses().Events.Subscribe()
	go func() {
		for ev := range events {
			if ev.Type == app.EventRescore {
				stored.Add(1)
			}
		}
	}()
	defer b.ses().Events.Unsubscribe(events)
	c := rawStation(t, srv, "RAW")
	const n = 1000
	for i := range n {
		w := wireQSO(0)
		w.Call, w.Time = fmt.Sprintf("DL%dABC", i), w.Time.Add(time.Duration(i)*time.Second)
		c.Send(network.Message{Kind: network.KindPut, QSO: w})
	}
	waitFor(t, "the upload", func() bool { return srv.Status().QSOs == n })
	logQSO(t, b, "G4XYZ", "1")
	sameEverywhere(t, srv, b)
	if got := stored.Load(); got > n/2 {
		t.Errorf("%d QSOs stored in %d parts", n, got)
	}
}

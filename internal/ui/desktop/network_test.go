package desktop

import (
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/server"
)

// TestJoinNetworkServer shows a LAN server in the log chooser, joins a
// real server on loopback and checks the Network window.
func TestJoinNetworkServer(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	dir := t.TempDir()
	m, err := app.NewManager(filepath.Join(dir, "settings.json"), data)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	d, _ := m.Data()
	srv, err := server.New(filepath.Join(dir, "server.json"), d)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	cfg := srv.Config()
	cfg.Listen, cfg.Discovery, cfg.Name = "127.0.0.1:0", false, "Shack"
	srv.SetConfig(cfg)
	if err := srv.CreateLog(filepath.Join(dir, "master.opl"), "CQWPX", scoring.Station{Call: "K1ABC"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	m.UpdateSettings(func(s *config.Settings) { s.LogDir, s.Network.StationID = dir, "RUN" })

	a := test.NewTempApp(t)
	a.Settings().SetTheme(newTheme())
	u := newUI(a, m)
	u.runLoop = func(func()) {}
	u.runTask = func(f func()) { f() }
	u.runAfter = func(_ time.Duration, f func()) { f() }
	u.Window.Resize(fyne.NewSize(1400, 880))

	u.showChooser()
	addr := srv.Addr().String()
	u.chooser.servers.setServers([]network.ServerInfo{
		{Proto: network.Proto, Name: "Shack", Contest: "CQ WPX", Stations: 2, QSOs: 1234, Addr: addr},
		{Proto: network.Proto, Name: "Field day tent", Contest: "ARRL Field Day", Auth: true, Addr: "192.168.1.20:9888"},
	})
	if got := len(u.chooser.servers.list.Objects); got != 2 {
		t.Fatalf("%d servers listed", got)
	}
	screenshot(t, u, "chooser-network.png")

	u.joinServer(addr, "", false) // what clicking the server does
	if u.view == nil {
		t.Fatal("joining did not show the log")
	}
	_, st := m.Current()
	deadline := time.Now().Add(5 * time.Second)
	for st.Net.Status().State != app.NetOnline {
		if time.Now().After(deadline) {
			t.Fatalf("link %+v", st.Net.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := st.Net.SendChat("", "hello from RUN"); err != nil {
		t.Fatal(err)
	}
	for len(st.Net.Chat()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	u.view.network.refresh()
	if s := u.view.network.state.Text; !strings.HasPrefix(s, "Connected to Shack") {
		t.Errorf("network state %q", s)
	}
	if c := u.view.network.chat.Text; !strings.Contains(c, "RUN: hello from RUN") {
		t.Errorf("chat %q", c)
	}
	if !strings.Contains(u.view.network.stations.Text, "RUN") {
		t.Errorf("stations %q", u.view.network.stations.Text)
	}
	u.view.wm.show(winNetwork)
	screenshot(t, u, "log-network.png")

	// A chat line from another station lights the chat once; one's own
	// does not.
	v := u.view
	var unlight func()
	u.runAfter = func(d time.Duration, f func()) {
		if d == chatFlashFor {
			unlight = f
		} else {
			f()
		}
	}
	chat := func(from string) {
		v.handle(app.Event{Type: app.EventNetwork, Data: network.Message{Kind: network.KindChat,
			Chat: []network.ChatMsg{{From: from, Text: "QSY 7012"}}}})
	}
	chat("RUN")
	if unlight != nil || v.network.chatFlash.FillColor != color.Transparent {
		t.Error("the chat flashed for one's own line")
	}
	chat("MULT")
	if unlight == nil || v.network.chatFlash.FillColor == color.Transparent {
		t.Fatal("the chat did not flash for MULT's line")
	}
	unlight()
	if v.network.chatFlash.FillColor != color.Transparent {
		t.Error("the chat stays lit")
	}
	u.runAfter = func(_ time.Duration, f func()) { f() }

	// The server connects to the clusters, not the station: the Cluster
	// window says so and has nothing to connect.
	v.cluster.netState()
	if got, want := v.cluster.state.Text, "Spots come from the network server, which has no cluster set up"; got != want {
		t.Errorf("Cluster window %q, want %q", got, want)
	}
	if err := st.ConnectCluster("RBN"); !errors.Is(err, app.ErrClusterOnServer) {
		t.Errorf("ConnectCluster on a server: %v", err)
	}
	for _, it := range v.cluster.menu("").Items {
		if it.Label == "Connect" || it.Label == "Disconnect" {
			t.Errorf("the Cluster window's menu offers %q on a server", it.Label)
		}
	}
	for _, it := range v.spotsMenu().Items[:3] {
		if !it.Disabled {
			t.Errorf("Spots → %s is not greyed out on a server", it.Label)
		}
	}
}

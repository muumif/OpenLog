package serverdesktop

import (
	"bufio"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/server"
	"github.com/muumif/openlog/internal/ui/desktop"
)

// TestClusterFlood: the lines of a skimmer feed (RBN) wait as one
// refresh, not one each, and the window shows the latest ones.
func TestClusterFlood(t *testing.T) {
	const flood = 1000
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprint(c, "login: ")
		bufio.NewReader(c).ReadString('\n')
		for i := range flood {
			fmt.Fprintf(c, "DX de SM7IUN-#:   14025.0  K%dXM         CW 25 dB 29 WPM CQ             1234Z\r\n", i)
			if i%100 == 99 {
				time.Sleep(5 * time.Millisecond) // the client drops lines beyond its buffer
			}
		}
		<-done
	}()

	dir := t.TempDir()
	d, err := app.LoadData(filepath.Join(dir, "data"), "")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(filepath.Join(dir, "server.json"), d)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if err := srv.CreateLog(filepath.Join(dir, "wpx.opl"), "CQWPX", scoring.Station{Call: "K1ABC"}); err != nil {
		t.Fatal(err)
	}

	a := test.NewTempApp(t)
	a.Settings().SetTheme(desktop.Theme())
	u := newUI(a, srv)
	u.runLoop = func(func()) {}
	var waiting []func()
	u.runAfter = func(_ time.Duration, f func()) { waiting = append(waiting, f) }
	u.Window.Resize(fyne.NewSize(1100, 760))
	u.start()

	ch := srv.Events.Subscribe()
	defer srv.Events.Unsubscribe(ch)
	cfg := srv.Config()
	cfg.Clusters = []server.ClusterConfig{{Node: ln.Addr().String(), Enabled: true}}
	if err := srv.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	last := fmt.Sprintf("K%dXM", flood-1)
	lines, timeout := 0, time.After(20*time.Second)
	for seen := false; !seen; {
		select {
		case ev := <-ch:
			u.handle(ev)
			if l, ok := ev.Data.(server.ClusterLine); ok {
				lines++
				seen = strings.Contains(l.Text, last)
			}
		case <-timeout:
			t.Fatalf("the last spot did not arrive (%d lines did)", lines)
		}
	}
	if len(waiting) != 2 { // the lines and the state
		t.Errorf("%d refreshes waiting after %d lines, want 2", len(waiting), lines)
	}
	for _, f := range waiting {
		f()
	}
	got := strings.Split(u.clusterOut.Text(), "\n")
	if len(got) != clusterKeep || !strings.Contains(got[len(got)-1], last) {
		t.Errorf("%d lines shown, the last %q", len(got), got[len(got)-1])
	}
	waiting = nil
	u.handle(app.Event{Type: server.EventClusterLine})
	if len(waiting) != 1 {
		t.Error("a line after the refresh asks for no other")
	}
}

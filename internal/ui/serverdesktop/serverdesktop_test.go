package serverdesktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/network"
	"github.com/muumif/openlog/internal/server"
	"github.com/muumif/openlog/internal/ui/desktop"
)

// TestServerWindow builds the server window on a served log with a
// station connected, and saves a screenshot when OPENLOG_SCREENSHOTS
// names a folder.
func TestServerWindow(t *testing.T) {
	data, _ := filepath.Abs("../../../data")
	if _, err := os.Stat(filepath.Join(data, "cty_wt_mod.dat")); err != nil {
		t.Skip("reference data not downloaded: go run ./cmd/openlog update -data data")
	}
	d, err := app.LoadData(data, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	srv, err := server.New(filepath.Join(dir, "server.json"), d)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	cfg := srv.Config()
	cfg.Listen, cfg.Discovery, cfg.Name = "127.0.0.1:0", false, "Shack"
	cfg.Clusters = []server.ClusterConfig{{Node: "127.0.0.1:1", Enabled: false}}
	srv.SetConfig(cfg)
	if err := srv.Create(server.NewLogForm{Path: filepath.Join(dir, "wpx.opl"), Contest: "CQWPX", Call: "K1ABC"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	c, _, err := network.Dial(t.Context(), srv.Addr().String(), network.Hello{Station: "RUN", Operator: "K1ABC"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	srv.SendChat("", "good luck all")

	a := test.NewTempApp(t)
	a.Settings().SetTheme(desktop.Theme())
	u := newUI(a, srv)
	u.runLoop = func(func()) {}
	u.Window.Resize(fyne.NewSize(1100, 760))
	u.start()
	if !strings.HasPrefix(u.status.Text, "Serving on") {
		t.Errorf("status %q", u.status.Text)
	}
	if !strings.Contains(u.stations.Text, "RUN") || !strings.Contains(u.chat.Text, "SERVER: good luck all") {
		t.Errorf("stations %q chat %q", u.stations.Text, u.chat.Text)
	}
	if len(u.clusters.Objects) != 1 {
		t.Errorf("%d cluster rows", len(u.clusters.Objects))
	}

	// A refresh leaves what did not change: the buttons of the cluster
	// rows and, once scrolled back, the chat.
	for i := range 60 {
		srv.SendChat("", fmt.Sprintf("line %d", i))
	}
	u.refresh()
	row := u.clusters.Objects[0]
	u.chatBox.Resize(fyne.NewSize(600, 200))
	u.chatBox.ScrollToTop()
	u.refresh()
	if u.clusters.Objects[0] != row {
		t.Error("the cluster rows were made again")
	}
	if u.chatBox.Offset.Y != 0 {
		t.Error("the chat scrolled without a new line")
	}
	srv.SendChat("", "a new line")
	u.refresh()
	if u.chatBox.Offset.Y == 0 || !strings.HasSuffix(u.chat.Text, "a new line") {
		t.Error("a new chat line is not shown")
	}

	// A station working two radios gets a row for the second.
	c.Send(network.Message{Kind: network.KindInfo, Info: &network.StationInfo{Band: "20", Mode: "CW", FreqHz: 14025000,
		Running: true, Band2: "40", Mode2: "CW", FreqHz2: 7012500, TX2: true}})
	for i := 0; i < 200 && !srv.Stations()[0].HasRadio2(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	u.refresh()
	if !strings.Contains(u.stations.Text, "  radio 2             40 CW       7012.5 S&P TX") {
		t.Errorf("no radio 2 row:\n%s", u.stations.Text)
	}

	// The Stations tab pairs stations.
	u.pairRadio("run2", "RUN")
	if got := srv.RadioPairs(); len(got) != 1 || got[0].Station != "RUN2" || len(u.pairs.Objects) != 1 {
		t.Errorf("pairs %v, %d rows", got, len(u.pairs.Objects))
	}
	pair := u.pairs.Objects[0]
	u.refresh()
	if u.pairs.Objects[0] != pair {
		t.Error("the pair rows were made again")
	}
	if out := os.Getenv("OPENLOG_SCREENSHOTS"); out != "" {
		for _, o := range u.Window.Content().(*fyne.Container).Objects {
			if tabs, ok := o.(*container.AppTabs); ok {
				tabs.SelectIndex(3)
			}
		}
		f, err := os.Create(filepath.Join(out, "server-stations.png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, u.Window.Canvas().Capture())
		f.Close()
	}
	u.pairRadio("RUN2", "")
	if len(srv.RadioPairs()) != 0 || len(u.pairs.Objects) != 0 {
		t.Error("the pair was not ended")
	}

	// The Clusters tab's settings menu chooses the modes passed on.
	item := func(prefix string) *fyne.MenuItem {
		for _, it := range u.spotMenu().Items {
			if strings.HasPrefix(it.Label, prefix) {
				return it
			}
		}
		t.Fatalf("no %q in the spot menu", prefix)
		return nil
	}
	if u.spotModes.Text != "Spots: all modes" || !item("Pass on Digital").Checked || !item("Pass on spots of all").Disabled {
		t.Errorf("unfiltered: %q", u.spotModes.Text)
	}
	item("Pass on Digital").Action()
	item("Pass on Phone").Action()
	if got := srv.Config().HideSpotModes; len(got) != 2 || u.spotModes.Text != "Spots: CW, RTTY" || item("Pass on Phone").Checked {
		t.Errorf("filter %v, caption %q", got, u.spotModes.Text)
	}
	if out := os.Getenv("OPENLOG_SCREENSHOTS"); out != "" {
		for _, o := range u.Window.Content().(*fyne.Container).Objects {
			if tabs, ok := o.(*container.AppTabs); ok {
				tabs.SelectIndex(2)
			}
		}
		test.Tap(u.spotModes)
		f, err := os.Create(filepath.Join(out, "server-clusters.png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, u.Window.Canvas().Capture())
		f.Close()
		u.Window.Canvas().Overlays().Remove(u.Window.Canvas().Overlays().Top())
	}
	item("Pass on spots of all").Action()
	if len(srv.Config().HideSpotModes) != 0 {
		t.Errorf("filter left %v", srv.Config().HideSpotModes)
	}
	if out := os.Getenv("OPENLOG_SCREENSHOTS"); out != "" {
		f, err := os.Create(filepath.Join(out, "server.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, u.Window.Canvas().Capture())
	}
}

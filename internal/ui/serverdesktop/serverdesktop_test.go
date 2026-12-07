package serverdesktop

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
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
	if out := os.Getenv("OPENLOG_SCREENSHOTS"); out != "" {
		f, err := os.Create(filepath.Join(out, "server.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, u.Window.Canvas().Capture())
	}
}

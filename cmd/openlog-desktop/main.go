// Command openlog-desktop runs OpenLog as a native desktop application.
//
// Usage:
//
//	openlog-desktop [-settings file] [-data dir]
//
// It downloads the country files and call database when they are
// missing, then reopens the last log or shows the log chooser.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/refdata"
	"github.com/muumif/openlog/internal/ui/desktop"
)

func main() {
	def, _ := config.Path()
	settings := flag.String("settings", def, "settings file")
	dataDir := flag.String("data", "", "folder of the downloaded country files and call database (default: data/ beside the settings)")
	flag.Parse()
	logToFile(*settings)

	m, err := app.NewManager(*settings, *dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer m.Close()
	fetchReferenceData(m)
	if d, err := m.Data(); err != nil {
		log.Print(err)
	} else {
		log.Printf("reference data %s", d.Dir)
	}
	if last := m.Settings().LastLog; last != "" {
		if err := m.Open(last); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("reopen %s: %v", last, err) // the log chooser is shown instead
		}
	}
	desktop.New(m).Run()
}

// fetchReferenceData downloads the country files and call database when
// they are missing, before the last log is reopened (first start; up to
// 30 s, offline the log chooser says what is missing), and then, with the
// update_reference_data setting, asks in the background for newer copies
// of those older than refdata.MaxAge for the logs opened next.
func fetchReferenceData(m *app.Manager) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	done, err := m.FetchReferenceData(ctx, 0)
	cancel()
	report(done, err)
	if !m.Settings().UpdateReferenceData {
		return
	}
	go func() {
		report(m.FetchReferenceData(context.Background(), refdata.MaxAge))
	}()
}

// report logs the reference files downloaded and why others were not.
func report(done []string, err error) { refdata.LogResult("", done, err) }

// logToFile also writes log output next to the settings file: an
// application started from the Finder or Start menu has no terminal.
func logToFile(settingsPath string) {
	dir := filepath.Dir(settingsPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "openlog.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
}

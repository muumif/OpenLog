// Command openlog-server-desktop is the OpenLog network server with a
// window: the master log of a multi-op station, the stations' copies,
// the DX clusters and the network chat. openlog-server is the same
// server without a window, configured from a web page.
//
// Usage:
//
//	openlog-server-desktop [-config server.json] [-data dir]
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/muumif/openlog/internal/server"
	"github.com/muumif/openlog/internal/ui/serverdesktop"
)

func main() {
	def, _ := server.DefaultConfigPath()
	cfgPath := flag.String("config", def, "server configuration file")
	dataDir := flag.String("data", "", "folder of the downloaded country files and call database (default: data/ beside the configuration)")
	flag.Parse()
	logToFile(*cfgPath)
	s, err := server.Boot(*cfgPath, *dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	if s.Config().AutoStart && s.Status().Log != "" {
		if err := s.Start(); err != nil {
			log.Printf("serving: %v", err)
		}
	}
	go s.CheckUpdateAtStart()
	serverdesktop.New(s).Run()
}

// logToFile also writes log output beside the configuration: a program
// started from the Finder or Start menu has no terminal. The log of the
// previous run is kept as openlog-server.old.log: after a crash it says
// what happened.
func logToFile(cfgPath string) {
	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, "openlog-server.log")
	if err := os.Rename(path, filepath.Join(dir, "openlog-server.old.log")); err != nil && !os.IsNotExist(err) {
		defer log.Printf("keeping the previous log: %v", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
}

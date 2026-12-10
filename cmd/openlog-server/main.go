// Command openlog-server is the OpenLog network server without a
// window: it keeps a multi-op station's master log, its stations' copies
// in step, the DX cluster connections and the network chat, and is
// configured from its web admin page (default http://127.0.0.1:8074) or
// server.json. openlog-server-desktop is the same server with a window.
//
// Usage:
//
//	openlog-server [-config server.json] [-data dir] [-admin addr] [-log file.opl] [-no-serve]
//	openlog-server new -contest CQWPX -call K1ABC [-log file.opl]   create the master log
//	openlog-server version
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/server"
	"github.com/muumif/openlog/internal/ui/serverweb"
)

func main() {
	log.SetFlags(log.LstdFlags)
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && (args[0] == "new" || args[0] == "version" || args[0] == "help") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "version":
		fmt.Println(export.ProgramName, "server", export.ProgramVersion)
		return
	case "help":
		fmt.Println(usage)
		return
	case "new":
		err = cmdNew(args)
	default:
		err = cmdServe(args)
	}
	if err != nil {
		log.Fatal("openlog-server: ", err)
	}
}

const usage = `openlog-server — the OpenLog network server

  openlog-server [-config server.json] [-data dir] [-admin 127.0.0.1:8074] [-log file.opl] [-no-serve]
  openlog-server new -contest CQWPX -call K1ABC [-log file.opl]
  openlog-server version

` + export.LicenseNotice

type common struct{ config, data string }

func (c *common) register(fs *flag.FlagSet) {
	def, _ := server.DefaultConfigPath()
	fs.StringVar(&c.config, "config", def, "server configuration file")
	fs.StringVar(&c.data, "data", "", "folder of the downloaded country files and call database (default: data/ beside the configuration)")
}

func cmdNew(args []string) error {
	fs := flag.NewFlagSet("new", flag.ExitOnError)
	var c common
	c.register(fs)
	var f server.NewLogForm
	fs.StringVar(&f.Contest, "contest", "", "contest ID (openlog contests lists them)")
	fs.StringVar(&f.Call, "call", "", "the station's callsign")
	fs.StringVar(&f.Operators, "operators", "", "operators")
	fs.StringVar(&f.Grid, "grid", "", "grid square")
	fs.StringVar(&f.Exchange, "exchange", "", "sent exchange")
	fs.StringVar(&f.Category, "category", "MULTI-OP", "category")
	fs.StringVar(&f.Path, "log", "", "log file (default: in the log folder)")
	fs.Parse(args)
	s, err := server.Boot(c.config, c.data)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Create(f); err != nil {
		return err
	}
	fmt.Println("created", s.Status().Log)
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("openlog-server", flag.ExitOnError)
	var c common
	c.register(fs)
	admin := fs.String("admin", "", "web admin address (default from the configuration, 127.0.0.1:8074)")
	logPath := fs.String("log", "", "open this log (default: the last one)")
	noServe := fs.Bool("no-serve", false, "do not start serving; start from the admin page")
	fs.Usage = func() { fmt.Fprintln(fs.Output(), usage); fs.PrintDefaults() }
	fs.Parse(args)
	s, err := server.Boot(c.config, c.data)
	if err != nil {
		return err
	}
	defer s.Close()
	if *logPath != "" {
		if err := s.OpenLog(*logPath); err != nil {
			return err
		}
	}
	if st := s.Status(); st.Log != "" && !*noServe {
		if err := s.Start(); err != nil {
			log.Printf("serving: %v", err)
		} else {
			log.Printf("serving %s (%s, %d QSOs) on %s", st.Log, st.Contest, st.QSOs, s.Config().Listen)
		}
	} else if st.Log == "" {
		log.Print("no log open: create or open one on the admin page")
	}
	go s.CheckUpdateAtStart()
	if *admin == "" {
		*admin = s.Config().AdminAddr
	}
	hs := &http.Server{Addr: *admin, Handler: serverweb.New(s)}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		hs.Shutdown(context.Background())
	}()
	log.Printf("admin page: http://%s", *admin)
	if err := hs.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

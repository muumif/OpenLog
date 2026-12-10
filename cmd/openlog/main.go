// Command openlog is a ham radio contest logger.
//
// Usage:
//
//	openlog contests [search]            list contest definitions
//	openlog radios                       list supported transceivers
//	openlog new -contest CQWW -call SM7IUN [-grid JO65] [-exchange 14] -log file.opl
//	openlog run -log file.opl            start the logging UI (http://127.0.0.1:8073)
//	openlog score -log file.opl          print the score summary
//	openlog export -log file.opl -format cabrillo|adif|text|csv|edi|summary [-o out]
//	openlog import -log file.opl -format adif|cabrillo input
//	openlog validate [contest-id]        check contest definitions compile
//	openlog update                       download the country files and call database
//	openlog version [-check]             print the version; -check asks whether a newer release is out
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/export"
	"github.com/muumif/openlog/internal/httpx"
	"github.com/muumif/openlog/internal/radio"
	"github.com/muumif/openlog/internal/refdata"
	"github.com/muumif/openlog/internal/scoring"
	"github.com/muumif/openlog/internal/ui/web"
	"github.com/muumif/openlog/internal/update"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "contests":
		err = cmdContests(args)
	case "radios":
		for _, m := range radio.Models() {
			fmt.Println(m.Name)
		}
	case "new":
		err = cmdNew(args)
	case "run":
		err = cmdRun(args)
	case "score":
		err = cmdExport(append(args, "-format", "summary"))
	case "export":
		err = cmdExport(args)
	case "import":
		err = cmdImport(args)
	case "validate":
		err = cmdValidate(args)
	case "update":
		err = cmdUpdate(args)
	case "version":
		err = cmdVersion(args)
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		log.Fatal("openlog: ", err)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "%s %s, %s.\n%s\n\n", export.ProgramName, export.ProgramVersion, export.Copyright, export.LicenseNotice)
	fmt.Fprintln(os.Stderr, `usage: openlog <command> [flags]

commands:
  contests [search]   list contest definitions
  radios              list supported transceivers
  new                 create a log for a contest
  run                 start the logging user interface
  score               print the score summary
  export              export Cabrillo, ADIF, text, CSV, EDI or summary
  import              import ADIF or Cabrillo QSOs into a log
  validate [id]       compile contest definitions and report problems
  update              download the country files and call database now
  version [-check]    print the version; -check looks for a newer release

Run "openlog <command> -h" for flags.`)
}

// common flags shared by commands that need settings and data.
type common struct {
	settings string
	dataDir  string
}

func (c *common) register(fs *flag.FlagSet) {
	def, _ := config.Path()
	fs.StringVar(&c.settings, "settings", def, "settings file")
	fs.StringVar(&c.dataDir, "data", "", "folder of the downloaded country files and call database (default: data/ beside the settings)")
}

// dir is the data folder for cfg.
func (c *common) dir(cfg config.Settings) string {
	if c.dataDir != "" {
		cfg.DataDir = c.dataDir
	}
	return app.ResolveDataDir(cfg.DataDir, c.settings)
}

// load reads the settings and the reference data, first downloading the
// reference files that are missing (a failed download leaves countries
// unknown and is reported).
func (c *common) load() (config.Settings, *app.Data, error) {
	cfg, err := config.Load(c.settings)
	if err != nil {
		return cfg, nil, err
	}
	dir := c.dir(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	report(app.FetchReferenceData(ctx, dir, 0))
	cancel()
	data, err := app.LoadData(dir, app.ContestDir(c.settings))
	if err == nil && len(data.Missing) > 0 {
		log.Print("openlog: ", data.MissingNote())
	}
	return cfg, data, err
}

// report logs the reference files downloaded and why others were not.
func report(done []string, err error) { refdata.LogResult("openlog: ", done, err) }

// cmdUpdate asks for newer copies of every reference file now (with the
// setting update_reference_data off too), except those the server said
// are still fresh and a call database checked in the last day.
func cmdUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	var c common
	c.register(fs)
	fs.Parse(args)
	cfg, err := config.Load(c.settings)
	if err != nil {
		return err
	}
	dir := c.dir(cfg)
	done, err := app.FetchReferenceData(context.Background(), dir, time.Nanosecond)
	for _, name := range done {
		fmt.Printf("downloaded %s\n", filepath.Join(dir, name))
	}
	if len(done) == 0 && err == nil {
		fmt.Println("the reference files are up to date")
	}
	return err
}

// cmdVersion prints the version and, with -check, whether a newer
// release is published (it asks GitHub).
func cmdVersion(args []string) error {
	fs := flag.NewFlagSet("version", flag.ExitOnError)
	check := fs.Bool("check", false, "ask GitHub whether a newer release is out")
	fs.Parse(args)
	fmt.Printf("%s %s\n", export.ProgramName, export.ProgramVersion)
	if !*check {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := update.Checker{Request: httpx.Request{UserAgent: export.UserAgent}}.Check(ctx, export.ProgramVersion)
	if err != nil {
		return err
	}
	if res.Newer {
		fmt.Printf("%s %s is available: %s\n", export.ProgramName, res.Latest.Version, res.Latest.URL)
	} else {
		fmt.Println("this is the latest version")
	}
	return nil
}

func cmdContests(args []string) error {
	fs := flag.NewFlagSet("contests", flag.ExitOnError)
	var c common
	c.register(fs)
	fs.Parse(args)
	_, data, err := c.load()
	if err != nil {
		return err
	}
	defs := data.Contests.Definitions
	if q := strings.Join(fs.Args(), " "); q != "" {
		defs = data.Contests.Search(q)
	}
	for _, d := range defs {
		fmt.Printf("%-20s %s\n", d.ID, d.Name())
	}
	return nil
}

func cmdNew(args []string) error {
	fs := flag.NewFlagSet("new", flag.ExitOnError)
	var c common
	c.register(fs)
	var st scoring.Station
	contestID := fs.String("contest", "", "contest id (see openlog contests)")
	path := fs.String("log", "", "log file to create")
	fs.StringVar(&st.Call, "call", "", "station callsign")
	fs.StringVar(&st.Operators, "operators", "", "operator callsigns")
	fs.StringVar(&st.Grid, "grid", "", "grid square")
	fs.StringVar(&st.Exchange, "exchange", "", "sent exchange")
	fs.StringVar(&st.State, "state", "", "state/province")
	fs.StringVar(&st.Category, "category", "SINGLE-OP", "operator category")
	fs.StringVar(&st.Power, "power", "HIGH", "power category")
	fs.StringVar(&st.Assisted, "assisted", "NON-ASSISTED", "assisted category")
	fs.Parse(args)
	if *contestID == "" || *path == "" || st.Call == "" {
		return fmt.Errorf("-contest, -call and -log are required")
	}
	st.Call = strings.ToUpper(st.Call)
	cfg, data, err := c.load()
	if err != nil {
		return err
	}
	s, err := app.NewLog(data, *path, *contestID, st)
	if err != nil {
		return err
	}
	defer s.Close()
	if abs, err := filepath.Abs(*path); err == nil {
		cfg.LastLog = abs
		cfg.AddRecent(abs)
	}
	fmt.Printf("created %s for %s\n", *path, s.Def.Name())
	return config.Save(c.settings, cfg)
}

func openSession(c common, path string) (config.Settings, *app.Session, error) {
	cfg, data, err := c.load()
	if err != nil {
		return cfg, nil, err
	}
	if path == "" {
		path = cfg.LastLog
	}
	if path == "" {
		return cfg, nil, fmt.Errorf("no log given (-log)")
	}
	s, err := app.OpenLog(data, path)
	return cfg, s, err
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	var c common
	c.register(fs)
	path := fs.String("log", "", "log file (default: last used; none opens the log chooser)")
	addr := fs.String("addr", "", "UI listen address (default from settings)")
	fs.Parse(args)
	m, err := app.NewManager(c.settings, c.dataDir)
	if err != nil {
		return err
	}
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	report(m.FetchReferenceData(ctx, 0))
	cancel()
	if m.Settings().UpdateReferenceData {
		go func() { report(m.FetchReferenceData(context.Background(), refdata.MaxAge)) }()
	}
	if *path == "" {
		*path = m.Settings().LastLog
	}
	if *path != "" {
		if err := m.Open(*path); err != nil {
			return err
		}
	}
	if *addr == "" {
		*addr = m.Settings().UI.Addr
	}
	srv := &http.Server{Addr: *addr, Handler: web.NewShell(m)}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()
	if s, _ := m.Current(); s != nil {
		fmt.Printf("%s — %s, %d QSOs\n", s.Def.Name(), s.Station().Call, len(s.QSOs()))
	}
	fmt.Printf("open http://%s\n", *addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	var c common
	c.register(fs)
	path := fs.String("log", "", "log file")
	format := fs.String("format", "cabrillo", strings.Join(export.FormatNames(), ", "))
	out := fs.String("o", "", "output file (default stdout)")
	fs.Parse(args)
	_, s, err := openSession(c, *path)
	if err != nil {
		return err
	}
	defer s.Close()
	var w io.Writer = os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	return s.Export(w, *format)
}

func cmdImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	var c common
	c.register(fs)
	path := fs.String("log", "", "log file")
	format := fs.String("format", "adif", "adif or cabrillo")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("give one input file")
	}
	_, s, err := openSession(c, *path)
	if err != nil {
		return err
	}
	defer s.Close()
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	n, problems, err := s.Import(f, *format)
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, p)
	}
	if err != nil {
		return err
	}
	fmt.Printf("imported %d QSOs\n", n)
	return nil
}

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	var c common
	c.register(fs)
	fs.Parse(args)
	_, data, err := c.load()
	if err != nil {
		return err
	}
	defs := data.Contests.All
	if fs.NArg() > 0 {
		d := data.Contests.Find(fs.Arg(0))
		if d == nil {
			return fmt.Errorf("unknown contest %s", fs.Arg(0))
		}
		defs = []*contest.Definition{d} // a new slice: data.Contests.All stays intact
	}
	bad := 0
	names := make([]string, 0, len(data.Contests.Errors))
	for n := range data.Contests.Errors {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Printf("%s: %v\n", n, data.Contests.Errors[n])
		bad++
	}
	for _, d := range defs {
		for _, p := range d.Problems {
			fmt.Printf("%s: %s\n", d.ID, p)
		}
		if _, err := scoring.Compile(d); err != nil {
			fmt.Println(err)
			bad++
		}
	}
	fmt.Printf("%d definitions checked, %d with errors\n", len(defs), bad)
	return nil
}

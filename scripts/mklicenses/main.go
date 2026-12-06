// Command mklicenses writes the licence texts of everything compiled into
// the given packages (default ./cmd/...): the Go standard library and
// runtime, and every third-party module, including licence files in a
// linked package's directory or its asset folders (Fyne's theme fonts in
// theme/font).
// The build scripts ship its output as THIRD_PARTY_LICENSES.txt, since
// the MIT, BSD and Apache licences ask for their notices to travel with
// binaries.
//
//	go run ./scripts/mklicenses -o THIRD_PARTY_LICENSES.txt [packages]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// licenceName matches file names that hold licence or notice texts.
var licenceName = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)([._-].*)?$`)

// pkg is the part of `go list -json` output this command reads.
type pkg struct {
	ImportPath string
	Dir        string
	Standard   bool
	Module     *struct {
		Path, Version, Dir string
		Main               bool
	}
}

// module collects the licence files found for one module.
type module struct {
	path, version string
	files         map[string]string // path relative to the module → text
}

func main() {
	out := flag.String("o", "", "output file (default standard output)")
	flag.Parse()
	patterns := flag.Args()
	if len(patterns) == 0 {
		patterns = []string{"./cmd/..."}
	}
	pkgs, err := list(patterns)
	if err != nil {
		log.Fatal(err)
	}
	mods, err := collect(pkgs)
	if err != nil {
		log.Fatal(err)
	}
	var w io.Writer = os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		w = f
	}
	if err := write(w, mods); err != nil {
		log.Fatal(err)
	}
}

// list returns the packages the patterns build, dependencies included.
func list(patterns []string) ([]pkg, error) {
	cmd := exec.Command("go", append([]string{"list", "-deps", "-json"}, patterns...)...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	var pkgs []pkg
	dec := json.NewDecoder(bytes.NewReader(b))
	for dec.More() {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

// collect gathers the licence files of the modules the packages belong
// to: each module's root, and each linked package's own directory.
func collect(pkgs []pkg) ([]*module, error) {
	byPath := map[string]*module{}
	var std bool
	for _, p := range pkgs {
		if p.Standard {
			std = true
			continue
		}
		if p.Module == nil || p.Module.Main {
			continue
		}
		m := byPath[p.Module.Path]
		if m == nil {
			m = &module{path: p.Module.Path, version: p.Module.Version, files: map[string]string{}}
			byPath[p.Module.Path] = m
			if err := addDir(m, p.Module.Dir, p.Module.Dir); err != nil {
				return nil, err
			}
		}
		if err := addPackage(m, p.Module.Dir, p.Dir); err != nil {
			return nil, err
		}
	}
	var mods []*module
	var missing []string
	for _, m := range byPath {
		if len(m.files) == 0 {
			missing = append(missing, m.path)
		}
		mods = append(mods, m)
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("no licence file found for %s", strings.Join(missing, ", "))
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].path < mods[j].path })
	if std {
		m, err := goModule()
		if err != nil {
			return nil, err
		}
		mods = append([]*module{m}, mods...)
	}
	return mods, nil
}

// goModule returns the Go distribution's LICENSE and PATENTS, which
// cover the standard library and runtime in every Go binary. Some
// packagers (Homebrew) keep them one level above GOROOT.
func goModule() (*module, error) {
	b, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return nil, fmt.Errorf("go env GOROOT: %w", err)
	}
	root := strings.TrimSpace(string(b))
	m := &module{path: "Go standard library and runtime", version: runtime.Version(), files: map[string]string{}}
	for _, name := range []string{"LICENSE", "PATENTS"} {
		for _, dir := range []string{root, filepath.Dir(root)} {
			if text, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
				m.files[name] = string(text)
				break
			}
		}
	}
	if m.files["LICENSE"] == "" {
		return nil, fmt.Errorf("Go's LICENSE not found in %s or its parent", root)
	}
	return m, nil
}

// addPackage adds the licence files in a package's directory and in its
// subdirectories without Go files, where assets compiled into the
// package (fonts, images) live with their licences.
func addPackage(m *module, root, dir string) error {
	if err := addDir(m, root, dir); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		sub := filepath.Join(dir, e.Name())
		if !e.IsDir() || hasGo(sub) {
			continue
		}
		if err := addDir(m, root, sub); err != nil {
			return err
		}
	}
	return nil
}

// hasGo reports whether dir holds Go files, i.e. is a package of its own.
func hasGo(dir string) bool {
	matches, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	return len(matches) > 0
}

// addDir adds the licence files directly in dir to m.
func addDir(m *module, root, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !licenceName.MatchString(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		m.files[filepath.ToSlash(rel)] = string(b)
	}
	return nil
}

// write prints the modules and their licence texts; a text found twice
// in one module is printed once.
func write(w io.Writer, mods []*module) error {
	var errs []error
	pf := func(format string, a ...any) {
		_, err := fmt.Fprintf(w, format, a...)
		errs = append(errs, err)
	}
	pf("Third-party software in OpenLog\n\n")
	pf("OpenLog is licensed under GPL-3.0-or-later (see LICENSE). It includes\n")
	pf("the software below, each under its own licence, reproduced here.\n")
	for _, m := range mods {
		pf("\n%s\n%s %s\n%s\n", strings.Repeat("=", 72), m.path, m.version, strings.Repeat("=", 72))
		names := make([]string, 0, len(m.files))
		for name := range m.files {
			names = append(names, name)
		}
		sort.Strings(names)
		seen := map[string]bool{}
		for _, name := range names {
			text := strings.TrimSpace(m.files[name])
			if seen[text] {
				continue
			}
			seen[text] = true
			pf("\n--- %s ---\n\n%s\n", name, text)
		}
	}
	return errors.Join(errs...)
}

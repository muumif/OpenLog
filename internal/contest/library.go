package contest

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Library is the set of contest definitions OpenLog offers: its own
// built-in YAML definitions and the operator's YAML files in a contests
// folder. A local file replaces a built-in one for the same contest (same
// id or name); the replaced one stays in All.
type Library struct {
	Dir         string
	Definitions []*Definition // offered definitions, by name
	All         []*Definition // every definition loaded, including replaced and legacy ones
	Errors      map[string]error
	aliases     map[string]*Definition // other names (Aliases) -> definition
	// legacy are built-in definitions kept only so older logs still open
	// (legacy/ in the built-in set): Find falls back to them, nothing
	// offers them.
	legacy []*Definition
}

// LoadLibrary loads the YAML definitions in dir.
func LoadLibrary(dir string) (*Library, error) {
	return LoadLibraries(nil, dir)
}

// LoadLibraries loads the YAML definitions of builtin (OpenLog's own, may
// be nil) and those in dir. A YAML file in dir replaces a built-in one
// with the same id or name. A missing or empty dir is not an error.
func LoadLibraries(builtin fs.FS, dir string) (*Library, error) {
	lib := &Library{Dir: dir, Errors: map[string]error{}, aliases: map[string]*Definition{}}
	var own []*Definition
	if builtin != nil {
		own = lib.loadYAMLFS(builtin, ".")
		if sub, err := fs.Sub(builtin, "legacy"); err == nil {
			lib.legacy = lib.loadYAMLFS(sub, "legacy")
		}
	}
	var entries []os.DirEntry
	if dir != "" {
		var err error
		if entries, err = os.ReadDir(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	var local []*Definition
	for _, e := range entries {
		if e.IsDir() || !isYAML(e.Name()) {
			continue
		}
		d, err := LoadYAML(filepath.Join(dir, e.Name()))
		if err != nil {
			lib.Errors[e.Name()] = err
			continue
		}
		local = append(local, d)
	}
	// Local files first, then built-in ones: the first definition of a
	// contest wins.
	taken := map[string]*Definition{}
	key := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	for _, set := range [][]*Definition{local, own} {
		for _, d := range set {
			lib.All = append(lib.All, d)
			names := append([]string{d.ID, d.Name()}, d.Aliases...)
			replaced := false
			for _, n := range names {
				replaced = replaced || taken[key(n)] != nil
			}
			if replaced {
				continue
			}
			for _, n := range names {
				taken[key(n)] = d
			}
			for _, a := range d.Aliases {
				lib.aliases[key(a)] = d
			}
			lib.Definitions = append(lib.Definitions, d)
		}
	}
	lib.All = append(lib.All, lib.legacy...)
	// General logs come first, then the contests by name.
	sort.Slice(lib.Definitions, func(i, j int) bool {
		a, b := lib.Definitions[i], lib.Definitions[j]
		if a.General() != b.General() {
			return a.General()
		}
		return strings.ToLower(a.Name()) < strings.ToLower(b.Name())
	})
	return lib, nil
}

// loadYAMLFS loads the YAML definitions at the top of fsys, the built-in
// folder dir.
func (l *Library) loadYAMLFS(fsys fs.FS, dir string) []*Definition {
	var out []*Definition
	entries, err := fs.ReadDir(fsys, ".")
	if errors.Is(err, fs.ErrNotExist) && dir != "." {
		return nil
	}
	if err != nil {
		l.Errors[path.Join("builtin", dir)] = err
		return nil
	}
	for _, e := range entries {
		if e.IsDir() || !isYAML(e.Name()) {
			continue
		}
		f, err := fsys.Open(e.Name())
		if err != nil {
			l.Errors[path.Join(dir, e.Name())] = err
			continue
		}
		d, err := ParseYAML(f)
		f.Close()
		if err != nil {
			l.Errors[path.Join(dir, e.Name())] = err
			continue
		}
		d.Path = path.Join("builtin", dir, e.Name())
		out = append(out, d)
	}
	return out
}

// Find returns the definition with the given ID or, as log headers name
// their contest, its name; case-insensitive, the ID first, then the
// name, then aliases (other names, such as those older logs use). The
// legacy definitions, kept for older logs, are looked at last.
func (l *Library) Find(id string) *Definition {
	if d := find(l.Definitions, id); d != nil {
		return d
	}
	if d := l.aliases[strings.ToLower(strings.TrimSpace(id))]; d != nil {
		return d
	}
	if d := find(l.legacy, id); d != nil {
		return d
	}
	for _, d := range l.legacy {
		for _, a := range d.Aliases {
			if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(id)) {
				return d
			}
		}
	}
	return nil
}

// find is the definition in defs with the ID id, else the name id.
func find(defs []*Definition, id string) *Definition {
	for _, d := range defs {
		if strings.EqualFold(d.ID, id) {
			return d
		}
	}
	for _, d := range defs {
		if strings.EqualFold(d.Name(), id) {
			return d
		}
	}
	return nil
}

// Search returns definitions whose ID or name contains q.
func (l *Library) Search(q string) []*Definition {
	q = strings.ToLower(q)
	var out []*Definition
	for _, d := range l.Definitions {
		if strings.Contains(strings.ToLower(d.ID), q) || strings.Contains(strings.ToLower(d.Name()), q) {
			out = append(out, d)
		}
	}
	return out
}

// MatchTitle finds the definition a contest calendar's title names, or
// nil: the one whose name or alias, as words, all appear in the title
// ("CQ World Wide" in "CQ World Wide DX Contest, SSB"), the most words
// winning; or whose words run together appear in the title's
// ("CQ Worldwide"). Words like "contest" and a parenthesised part of the
// name do not count, and a title naming RTTY or digital modes only
// matches a definition that does too. General logs never match.
func (l *Library) MatchTitle(title string) *Definition {
	tw := titleWords(title)
	joined := strings.Join(tw, "")
	have := map[string]bool{}
	for _, w := range tw {
		have[w] = true
	}
	var best *Definition
	bestN := 0
	for _, d := range l.Definitions {
		if d.General() {
			continue
		}
		for _, name := range append([]string{d.Name()}, d.Aliases...) {
			words := titleWords(name)
			if len(words) == 0 || len(words) <= bestN {
				continue
			}
			ok := true
			for _, w := range words {
				ok = ok && have[w]
			}
			if run := strings.Join(words, ""); !ok && len(words) > 1 && len(run) >= 8 {
				ok = strings.Contains(joined, run)
			}
			for _, m := range []string{"rtty", "digi", "digital", "ft8", "ft4"} {
				ok = ok && (!have[m] || slices.Contains(words, m))
			}
			if ok {
				best, bestN = d, len(words)
			}
		}
	}
	return best
}

// titleWords are the lower case words of a contest title, without the
// ones every title has and without a parenthesised part.
func titleWords(s string) []string {
	if i := strings.IndexByte(s, '('); i > 0 {
		s = s[:i]
	}
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		switch w {
		case "contest", "test", "the", "of":
		default:
			out = append(out, w)
		}
	}
	return out
}

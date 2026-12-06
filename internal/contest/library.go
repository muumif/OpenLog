package contest

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Library is the set of contest definitions OpenLog offers: its own
// built-in YAML definitions and the operator's YAML files in a contests
// folder. A local file replaces a built-in one for the same contest (same
// id or name); the replaced one stays in All.
type Library struct {
	Dir         string
	Definitions []*Definition // offered definitions, by name
	All         []*Definition // every definition loaded, including replaced ones
	Errors      map[string]error
	aliases     map[string]*Definition // other names (Aliases) -> definition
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
		own = lib.loadYAMLFS(builtin)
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
	sort.Slice(lib.Definitions, func(i, j int) bool {
		return strings.ToLower(lib.Definitions[i].Name()) < strings.ToLower(lib.Definitions[j].Name())
	})
	return lib, nil
}

// loadYAMLFS loads the YAML definitions at the top of fsys.
func (l *Library) loadYAMLFS(fsys fs.FS) []*Definition {
	var out []*Definition
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		l.Errors["builtin"] = err
		return nil
	}
	for _, e := range entries {
		if e.IsDir() || !isYAML(e.Name()) {
			continue
		}
		f, err := fsys.Open(e.Name())
		if err != nil {
			l.Errors[e.Name()] = err
			continue
		}
		d, err := ParseYAML(f)
		f.Close()
		if err != nil {
			l.Errors[e.Name()] = err
			continue
		}
		d.Path = path.Join("builtin", e.Name())
		out = append(out, d)
	}
	return out
}

// Find returns the definition with the given ID or, as log headers name
// their contest, its name; case-insensitive, the ID first, then the
// name, then aliases (other names, such as those older logs use).
func (l *Library) Find(id string) *Definition {
	for _, d := range l.Definitions {
		if strings.EqualFold(d.ID, id) {
			return d
		}
	}
	for _, d := range l.Definitions {
		if strings.EqualFold(d.Name(), id) {
			return d
		}
	}
	return l.aliases[strings.ToLower(strings.TrimSpace(id))]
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

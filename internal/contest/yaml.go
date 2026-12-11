package contest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// FormatVersion is the version of the YAML contest format this package
// reads (the files' format: key).
const FormatVersion = 1

// File is an OpenLog contest definition (contests/*.yaml). The format is
// documented in docs/CONTEST-FORMAT.md; LoadYAML turns a File into a
// Definition.
type File struct {
	Format  int      `yaml:"format"`
	ID      string   `yaml:"id"`
	Name    string   `yaml:"name"`
	Aliases []string `yaml:"aliases"` // other names, e.g. in older log headers
	Group   string   `yaml:"group"`
	Web     string   `yaml:"web"`
	Rules   string   `yaml:"rules"`
	Checked string   `yaml:"checked"`
	// General marks a general log (everyday logging, not a contest):
	// no dupes, the entry line says when a call was worked before, and
	// the new-log form leaves out the contest category.
	General bool `yaml:"general"`

	CountryList string   `yaml:"country_list"` // wae (default) or dxcc
	Bands       []string `yaml:"bands"`
	Modes       []string `yaml:"modes"`
	// ModeGroups names radio modes that count as one contest mode, e.g.
	// {DIG: [RTTY, FT8]}: those QSOs are logged, duped and scored as DIG.
	ModeGroups       map[string][]string `yaml:"mode_groups"`
	Dupes            string              `yaml:"dupes"`
	DupeWindow       Duration            `yaml:"dupe_window"`
	PortableDistinct bool                `yaml:"portable_distinct"`
	MinOffTime       Duration            `yaml:"min_off_time"`
	BandChanges      *BandChanges        `yaml:"band_changes"`
	Schedule         *Schedule           `yaml:"schedule"`
	FirstSerial      int                 `yaml:"first_serial"`
	Periods          *Periods            `yaml:"periods"`

	Sent        []string           `yaml:"sent"`
	Exchange    []Field            `yaml:"exchange"`
	Points      []PointsRule       `yaml:"points"`
	BandFactor  map[string]float64 `yaml:"band_factor"`
	Multipliers []Mult             `yaml:"multipliers"`
	List        []ListEntry        `yaml:"list"`
	Score       string             `yaml:"score"`
	ScoreBy     string             `yaml:"score_by"`

	Messages  Messages          `yaml:"messages"`
	Cabrillo  Cabrillo          `yaml:"cabrillo"`
	ADIF      map[string]string `yaml:"adif"`
	Livescore Livescore         `yaml:"livescore"`
}

// BandChanges limits a station's band changes, as multi-operator and run
// station rules do: the 10-minute rule and changes per clock hour.
type BandChanges struct {
	MinTime     Duration `yaml:"min_time"`     // stay this long on a band, from the first QSO there
	PerHour     int      `yaml:"per_hour"`     // at most this many changes per clock hour; 0: no limit
	RunningOnly bool     `yaml:"running_only"` // only while running (calling CQ)
	Categories  []string `yaml:"categories"`   // the operator categories it is for; all when left out
}

// Schedule is when a contest runs and how long a station may operate,
// for the contest clock.
type Schedule struct {
	// Start is the UTC start: "sat 00:00" for a weekday, "10:00" for a
	// contest held on set dates; a list for several sessions a week.
	Start  StringList `yaml:"start"`
	Length Duration   `yaml:"length"`
	// Operating is the most operating time per operator category
	// (SINGLE-OP, MULTI-OP, or all); breaks of min_off_time or more are
	// off time.
	Operating map[string]Duration `yaml:"operating"`
}

// Periods divides a contest into periods, which follow the clock.
type Periods struct {
	Count     int      `yaml:"count"`      // number of periods; 0 = from contest
	Length    Duration `yaml:"length"`     // length of one period
	FirstHour *int     `yaml:"first_hour"` // UTC start hour; omitted = the period boundary before the first QSO
	Contest   Duration `yaml:"contest"`    // length of the whole contest
}

// Field is one received exchange field.
type Field struct {
	ID        string       `yaml:"id"`
	Label     string       `yaml:"label"`
	Kind      string       `yaml:"kind"`
	KindBy    []KindChoice `yaml:"kind_by"`
	Required  bool         `yaml:"required"`
	Numeric   bool         `yaml:"numeric"`
	Copy      bool         `yaml:"copy"`
	Hidden    bool         `yaml:"hidden"`
	Slash     bool         `yaml:"slash"`
	MaxLength int          `yaml:"max_length"`
	MinLength int          `yaml:"min_length"`
	Check     StringList   `yaml:"check"`
	InList    bool         `yaml:"in_list"`
	Format    string       `yaml:"format"`
}

// KindChoice picks a field kind by condition (the first that holds).
type KindChoice struct {
	When *Cond  `yaml:"when"`
	Kind string `yaml:"kind"`
}

// PointsRule is one QSO points rule; the first whose condition holds applies.
type PointsRule struct {
	When   *Cond    `yaml:"when"`
	Points *float64 `yaml:"points"`
	Expr   string   `yaml:"expr"`
}

// Mult is one multiplier.
type Mult struct {
	Name           string             `yaml:"name"`
	Kind           string             `yaml:"kind"`
	Field          string             `yaml:"field"`
	Per            string             `yaml:"per"`
	Skip           *Cond              `yaml:"skip"`
	Rules          []MultRule         `yaml:"rules"`
	Expr           string             `yaml:"expr"`
	Weight         map[string]float64 `yaml:"weight"`
	Bonus          float64            `yaml:"bonus"`
	BandFactor     map[string]float64 `yaml:"band_factor"`
	CountryIfEmpty bool               `yaml:"country_if_empty"`
	Quiet          bool               `yaml:"quiet"`
}

// MultRule replaces a multiplier's value when its condition holds.
type MultRule struct {
	When  *Cond   `yaml:"when"`
	Use   string  `yaml:"use"`
	Value *string `yaml:"value"`
}

// ListEntry is one value of the contest's multiplier list.
type ListEntry struct {
	ID       string   `yaml:"id"`
	Name     string   `yaml:"name"`
	Aliases  []string `yaml:"aliases"`
	Group    string   `yaml:"group"`
	ValidFor *Cond    `yaml:"valid_for"`
}

// Messages holds the function key messages for run and S&P.
type Messages struct {
	Run map[string]string `yaml:"run"`
	SP  map[string]string `yaml:"sp"`
}

// Cabrillo configures the Cabrillo export.
type Cabrillo struct {
	Contest  string   `yaml:"contest"`
	Location string   `yaml:"location"`
	Assisted *bool    `yaml:"assisted"`
	QSO      []string `yaml:"qso"`
}

// Livescore configures live score reports.
type Livescore struct {
	Contest string   `yaml:"contest"`
	Mults   []string `yaml:"mults"`
}

// Duration is a YAML duration such as 30m or 48h.
type Duration time.Duration

// UnmarshalYAML parses a Go duration string.
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := time.ParseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: %q is not a duration such as 30m or 48h", n.Line, n.Value)
	}
	*d = Duration(v)
	return nil
}

// Minutes returns the duration in whole minutes.
func (d Duration) Minutes() int { return int(time.Duration(d) / time.Minute) }

// StringList is a list of strings that may also be written as one string.
type StringList []string

// UnmarshalYAML accepts a scalar or a sequence.
func (l *StringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*l = StringList{n.Value}
		return nil
	}
	var s []string
	if err := n.Decode(&s); err != nil {
		return err
	}
	*l = s
	return nil
}

// Cond is a condition: field matches ANDed together, with any (OR), not
// and expr for the rest.
type Cond struct {
	My   map[string]Match `yaml:"my"`
	Dest map[string]Match `yaml:"dest"`
	Band *Match           `yaml:"band"`
	Mode *Match           `yaml:"mode"`
	Any  []Cond           `yaml:"any"`
	Not  *Cond            `yaml:"not"`
	Expr string           `yaml:"expr"`
}

// Match is how one field is tested: equal to one of Values, matching
// Regex, or the same as / different from the other station's field.
type Match struct {
	Values    []string
	Regex     string
	Same      bool
	Different bool
	Negate    bool
}

// UnmarshalYAML reads "NA", [K, VE], same, different, {match: re} and
// {not: ...}.
func (m *Match) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		switch n.Value {
		case "same":
			m.Same = true
		case "different":
			m.Different = true
		default:
			m.Values = []string{n.Value}
		}
		return nil
	case yaml.SequenceNode:
		return n.Decode(&m.Values)
	case yaml.MappingNode:
		var raw struct {
			Match *string `yaml:"match"`
			Not   *Match  `yaml:"not"`
		}
		dec := n
		if err := strictDecode(dec, &raw); err != nil {
			return err
		}
		switch {
		case raw.Match != nil && raw.Not == nil:
			m.Regex = *raw.Match
		case raw.Not != nil && raw.Match == nil:
			if raw.Not.Negate {
				return fmt.Errorf("line %d: not: inside not:", n.Line)
			}
			*m = *raw.Not
			m.Negate = true
		default:
			return fmt.Errorf("line %d: give either match: or not:", n.Line)
		}
		return nil
	}
	return fmt.Errorf("line %d: expected a value, a list, same, different, {match: ...} or {not: ...}", n.Line)
}

// strictDecode decodes n into v, rejecting unknown keys.
func strictDecode(n *yaml.Node, v any) error {
	b, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	return nil
}

// LoadYAML reads an OpenLog contest definition file.
func LoadYAML(path string) (*Definition, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d, err := ParseYAML(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	d.Path = path
	return d, nil
}

// ParseYAML reads an OpenLog contest definition.
func ParseYAML(r io.Reader) (*Definition, error) {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("empty file")
		}
		return nil, err
	}
	return f.Definition()
}

// isYAML reports whether name is a YAML definition file name.
func isYAML(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".yaml" || ext == ".yml"
}

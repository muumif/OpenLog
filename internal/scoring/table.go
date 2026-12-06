package scoring

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/muumif/openlog/internal/contest"
)

// PointsTable is a FROM_TABLE(file;INT;KEY1;KEY2) points matrix: lines of
// "key1;key2=points" where key1 comes from the own station and key2 from the QSO.
type PointsTable struct {
	points    map[string]float64
	ownField  string // e.g. EXCHANGE
	destField string // e.g. RCVD
}

// LoadTables loads data files referenced by the rules (points tables).
func (r *Rules) LoadTables(databaseDir string) error {
	spec := r.Points.Type
	if !strings.HasPrefix(spec, "FROM_TABLE(") {
		return nil
	}
	args := contest.SplitList(strings.TrimSuffix(strings.TrimPrefix(r.Def.Get("POINTS_TYPE"), "FROM_TABLE("), ")"))
	if len(args) < 4 {
		return nil
	}
	t := &PointsTable{points: map[string]float64{}, ownField: strings.ToUpper(args[2]), destField: strings.ToUpper(args[3])}
	f, err := os.Open(filepath.Join(databaseDir, args[0]))
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		p, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err == nil {
			t.points[strings.ToUpper(strings.TrimSpace(k))] = p
		}
	}
	r.Points.Table = t
	return sc.Err()
}

// Lookup returns the points for the own/dest key pair (numeric keys are
// compared without leading zeros).
func (t *PointsTable) Lookup(f contest.Fields) float64 {
	own := normalizeKey(f.Field(contest.Config, t.ownField))
	dest := normalizeKey(f.Field(contest.Dest, t.destField))
	if p, ok := t.points[own+";"+dest]; ok {
		return p
	}
	if p, ok := t.points[dest+";"+own]; ok {
		return p
	}
	return 0
}

func normalizeKey(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if n, err := strconv.Atoi(s); err == nil {
		return strconv.Itoa(n)
	}
	return s
}

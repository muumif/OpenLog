package app

import (
	"sort"
	"strings"
)

// MultWorked describes one multiplier value and where it was worked,
// as shown in the multiplier windows (worked DXCC, CQ zones, custom lists).
type MultWorked struct {
	Value       string   `json:"value"`
	Description string   `json:"description,omitempty"`
	Group       string   `json:"group,omitempty"`
	Bands       []string `json:"bands"` // band (or band/mode) scopes worked
}

// MultTable is the worked status for one multiplier rule.
type MultTable struct {
	Name   string       `json:"name"`
	Count  string       `json:"count"`
	Values []MultWorked `json:"values"`
}

// WorkedMults returns, per multiplier rule, every value worked plus the
// unworked entries of the custom multiplier list.
func (s *Session) WorkedMults() []MultTable {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scoredLocked()
	var out []MultTable
	for i, m := range s.Rules.Mults {
		if i >= 3 {
			break
		}
		t := MultTable{Name: m.Name(), Count: m.Count, Values: []MultWorked{}}
		worked := map[string]map[string]bool{}
		for _, q := range s.qsos {
			if !q.Calc.IsNewMult(i+1) || !q.Counted() {
				continue
			}
			v := q.Calc.Mults[i]
			if worked[v] == nil {
				worked[v] = map[string]bool{}
			}
			scope := q.Band
			if strings.Contains(m.Count, "MODE") {
				scope += " " + s.engine().ContestMode(q.Mode)
			}
			worked[v][scope] = true
		}
		seen := map[string]bool{}
		if m.Type == "CUSTOM" || !s.Rules.MultList.Empty() && (m.Field == "RCVD" || strings.HasPrefix(m.Field, "RECINFO")) {
			for _, e := range s.Rules.MultList.Visible(s.engine().Fields(nil), s.engine().Env()) {
				if seen[e.ID] {
					continue
				}
				seen[e.ID] = true
				t.Values = append(t.Values, MultWorked{Value: e.ID, Description: e.Description, Group: e.Group, Bands: keys(worked[e.ID])})
			}
		}
		for v, scopes := range worked {
			if !seen[v] {
				t.Values = append(t.Values, MultWorked{Value: v, Bands: keys(scopes)})
			}
		}
		sort.Slice(t.Values, func(a, b int) bool { return t.Values[a].Value < t.Values[b].Value })
		out = append(out, t)
	}
	return out
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

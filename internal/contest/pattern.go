package contest

import (
	"regexp"
	"strings"

	"github.com/dlclark/regexp2"
)

// Pattern is a contest-file regular expression in .NET regex syntax; Go's RE2 engine is used when it accepts the pattern and the
// .NET-compatible regexp2 engine otherwise (lookarounds, backreferences).
type Pattern struct {
	src string
	re  *regexp.Regexp
	re2 *regexp2.Regexp
}

// CompilePattern compiles a contest-file regular expression. Patterns
// without regex syntax are prefix matches (e.g. "DXCC:TA" matches
// TA and TA1), so a bare literal gets a leading ^.
func CompilePattern(p string) (*Pattern, error) {
	src := p
	if p != "" && !strings.ContainsAny(p, "^$|()[]*+?\\.{}") {
		p = "^" + p
	}
	if re, err := regexp.Compile(p); err == nil {
		return &Pattern{src: src, re: re}, nil
	}
	re2, err := regexp2.Compile(p, regexp2.None)
	if err != nil {
		return nil, err
	}
	return &Pattern{src: src, re2: re2}, nil
}

// MustPattern compiles a pattern or panics.
func MustPattern(p string) *Pattern {
	pt, err := CompilePattern(p)
	if err != nil {
		panic(err)
	}
	return pt
}

// MatchString reports whether s matches.
func (p *Pattern) MatchString(s string) bool {
	if p.re != nil {
		return p.re.MatchString(s)
	}
	ok, err := p.re2.MatchString(s)
	return err == nil && ok
}

// FindStringSubmatch returns the leftmost match and its groups.
func (p *Pattern) FindStringSubmatch(s string) []string {
	if p.re != nil {
		return p.re.FindStringSubmatch(s)
	}
	m, err := p.re2.FindStringMatch(s)
	if err != nil || m == nil {
		return nil
	}
	groups := m.Groups()
	out := make([]string, len(groups))
	for i, g := range groups {
		out[i] = g.String()
	}
	return out
}

// FindString returns the leftmost match.
func (p *Pattern) FindString(s string) string {
	if m := p.FindStringSubmatch(s); m != nil {
		return m[0]
	}
	return ""
}

// String returns the source pattern.
func (p *Pattern) String() string { return p.src }

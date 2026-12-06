package expr

import (
	"strings"
	"unicode"
)

type tokKind int

const (
	tEOF tokKind = iota
	tNum
	tStr
	tIdent
	tOp
	tLParen
	tRParen
	tComma
	tDot
)

type token struct {
	kind tokKind
	text string
}

type lexer struct {
	src string
	pos int
}

func newLexer(s string) *lexer { return &lexer{src: s} }

var multiOps = []string{"&&", "||", "<>", "<=", ">=", "==", "!="}

func (l *lexer) next() token {
	for l.pos < len(l.src) && unicode.IsSpace(rune(l.src[l.pos])) {
		l.pos++
	}
	if l.pos >= len(l.src) {
		return token{kind: tEOF}
	}
	c := l.src[l.pos]
	switch {
	case c == '"' || c == '\'':
		return l.string(c)
	case c >= '0' && c <= '9':
		start := l.pos
		for l.pos < len(l.src) && (l.src[l.pos] >= '0' && l.src[l.pos] <= '9' || l.src[l.pos] == '.') {
			l.pos++
		}
		return token{tNum, l.src[start:l.pos]}
	case c == '$' || c == '_' || unicode.IsLetter(rune(c)):
		start := l.pos
		l.pos++
		for l.pos < len(l.src) {
			d := rune(l.src[l.pos])
			if d == '_' || unicode.IsLetter(d) || unicode.IsDigit(d) {
				l.pos++
				continue
			}
			break
		}
		// NAME{...} is a parameterised variable such as VALUE{QRB:KO59}.
		if l.pos < len(l.src) && l.src[l.pos] == '{' {
			if end := strings.IndexByte(l.src[l.pos:], '}'); end > 0 {
				l.pos += end + 1
			}
		}
		return token{tIdent, l.src[start:l.pos]}
	case c == '(':
		l.pos++
		return token{tLParen, "("}
	case c == ')':
		l.pos++
		return token{tRParen, ")"}
	case c == ',':
		l.pos++
		return token{tComma, ","}
	case c == '.':
		l.pos++
		return token{tDot, "."}
	}
	for _, op := range multiOps {
		if strings.HasPrefix(l.src[l.pos:], op) {
			l.pos += len(op)
			return token{tOp, op}
		}
	}
	l.pos++
	return token{tOp, string(c)}
}

func (l *lexer) string(q byte) token {
	l.pos++
	var b strings.Builder
	for l.pos < len(l.src) && l.src[l.pos] != q {
		if l.src[l.pos] == '\\' && l.pos+1 < len(l.src) {
			l.pos++
		}
		b.WriteByte(l.src[l.pos])
		l.pos++
	}
	l.pos++ // closing quote
	return token{tStr, b.String()}
}

package expr

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type parser struct {
	lex *lexer
	tok token
}

func (p *parser) next() { p.tok = p.lex.next() }

// binary operator precedence (higher binds tighter)
var precedence = map[string]int{
	"||": 1, "OR": 1, "&&": 2, "AND": 2,
	"=": 3, "==": 3, "<>": 3, "!=": 3,
	"<": 4, ">": 4, "<=": 4, ">=": 4,
	"+": 5, "-": 5, "*": 6, "/": 6, "%": 6,
}

func (p *parser) opText() (string, bool) {
	switch p.tok.kind {
	case tOp:
		_, ok := precedence[p.tok.text]
		return p.tok.text, ok
	case tIdent:
		up := strings.ToUpper(p.tok.text)
		if up == "AND" || up == "OR" {
			return up, true
		}
	}
	return "", false
}

func (p *parser) parseExpr(minPrec int) (node, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		op, ok := p.opText()
		if !ok || precedence[op] <= minPrec {
			return left, nil
		}
		p.next()
		right, err := p.parseExpr(precedence[op])
		if err != nil {
			return nil, err
		}
		left = &binary{op: op, l: left, r: right}
	}
}

func (p *parser) parseUnary() (node, error) {
	if p.tok.kind == tOp && (p.tok.text == "-" || p.tok.text == "!") {
		op := p.tok.text
		p.next()
		x, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &unary{op: op, x: x}, nil
	}
	if p.tok.kind == tIdent && strings.EqualFold(p.tok.text, "NOT") {
		p.next()
		x, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &unary{op: "!", x: x}, nil
	}
	return p.parsePostfix()
}

func (p *parser) parsePrimary() (node, error) {
	t := p.tok
	switch t.kind {
	case tNum:
		p.next()
		f, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return nil, err
		}
		return &literal{v: f}, nil
	case tStr:
		p.next()
		return &literal{v: t.text}, nil
	case tLParen:
		p.next()
		n, err := p.parseExpr(0)
		if err != nil {
			return nil, err
		}
		if p.tok.kind != tRParen {
			return nil, errors.New("missing )")
		}
		p.next()
		return n, nil
	case tIdent:
		p.next()
		switch strings.ToLower(t.text) {
		case "true":
			return &literal{v: true}, nil
		case "false":
			return &literal{v: false}, nil
		}
		name := t.text
		// Dotted names (Helpers.Canada13, $FIELDVALUE.Mult1) are resolved later:
		// collect identifier chain here, method calls are handled in postfix.
		if p.tok.kind == tLParen {
			args, err := p.parseArgs()
			if err != nil {
				return nil, err
			}
			return &call{name: name, args: args}, nil
		}
		return &ident{name: name}, nil
	}
	return nil, fmt.Errorf("unexpected %q", t.text)
}

func (p *parser) parseArgs() ([]node, error) {
	p.next() // (
	var args []node
	for p.tok.kind != tRParen {
		a, err := p.parseExpr(0)
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if p.tok.kind == tComma {
			p.next()
			continue
		}
		if p.tok.kind != tRParen {
			return nil, errors.New("expected , or )")
		}
	}
	p.next()
	return args, nil
}

func (p *parser) parsePostfix() (node, error) {
	n, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for p.tok.kind == tDot {
		p.next()
		if p.tok.kind != tIdent {
			return nil, errors.New("expected member name")
		}
		member := p.tok.text
		p.next()
		if p.tok.kind == tLParen {
			args, err := p.parseArgs()
			if err != nil {
				return nil, err
			}
			// Namespace function call such as Helpers.X(...)
			if id, ok := n.(*ident); ok {
				n = &call{name: id.name + "." + member, args: args, recvFallback: id}
				continue
			}
			n = &method{recv: n, name: member, args: args}
			continue
		}
		if id, ok := n.(*ident); ok {
			n = &ident{name: id.name + "." + member, parent: id, member: member}
			continue
		}
		n = &method{recv: n, name: member}
	}
	return n, nil
}

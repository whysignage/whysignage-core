// Package tagexpr parses and evaluates boolean tag expressions such as
// "(location:milano AND NOT zone:magazzino) || promo:summer".
// Precedence: NOT / ! > AND / && > OR / ||, with parentheses overriding order.
package tagexpr

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// Expr represents a compiled boolean tag expression.
type Expr interface {
	Eval(tags []string) bool
	EvalSet(tagSet map[string]struct{}) bool
}

// Validate checks syntax when raw is non-empty; empty expressions are valid (match-all).
func Validate(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	_, err := Parse(raw)
	return err
}

// Matches evaluates a raw tag expression against tags. An empty expression returns true.
func Matches(raw string, tags []string) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return true, nil
	}
	expr, err := Parse(raw)
	if err != nil {
		return false, err
	}
	return expr.Eval(tags), nil
}

// BuildTagSet normalizes a tag slice into a lowercase lookup map.
func BuildTagSet(tags []string) map[string]struct{} {
	set := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		norm := strings.ToLower(strings.TrimSpace(t))
		if norm != "" {
			set[norm] = struct{}{}
		}
	}
	return set
}

// NormalizeTags deduplicates and trims tags preserving original casing of first occurrence.
func NormalizeTags(tags []string) []string {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// Parse compiles a non-empty boolean tag expression.
func Parse(raw string) (Expr, error) {
	tokens, err := tokenize(raw)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, errors.New("empty tag expression")
	}
	p := &parser{tokens: tokens}
	expr, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.tokens) {
		return nil, fmt.Errorf("unexpected token %q at position %d", p.tokens[p.pos].val, p.tokens[p.pos].pos)
	}
	return expr, nil
}

type tokenKind int

const (
	tokTag tokenKind = iota
	tokAnd
	tokOr
	tokNot
	tokLParen
	tokRParen
)

type token struct {
	kind tokenKind
	val  string
	pos  int
}

func tokenize(raw string) ([]token, error) {
	var tokens []token
	i := 0
	for i < len(raw) {
		r := rune(raw[i])
		if unicode.IsSpace(r) {
			i++
			continue
		}
		switch raw[i] {
		case '(':
			tokens = append(tokens, token{kind: tokLParen, val: "(", pos: i})
			i++
		case ')':
			tokens = append(tokens, token{kind: tokRParen, val: ")", pos: i})
			i++
		case '!':
			tokens = append(tokens, token{kind: tokNot, val: "!", pos: i})
			i++
		case '&':
			if i+1 < len(raw) && raw[i+1] == '&' {
				tokens = append(tokens, token{kind: tokAnd, val: "&&", pos: i})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokAnd, val: "&", pos: i})
				i++
			}
		case '|':
			if i+1 < len(raw) && raw[i+1] == '|' {
				tokens = append(tokens, token{kind: tokOr, val: "||", pos: i})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokOr, val: "|", pos: i})
				i++
			}
		case '"', '\'':
			quote := raw[i]
			start := i
			i++
			var sb strings.Builder
			closed := false
			for i < len(raw) {
				if raw[i] == '\\' && i+1 < len(raw) {
					i++
					sb.WriteByte(raw[i])
					i++
					continue
				}
				if raw[i] == quote {
					closed = true
					i++
					break
				}
				sb.WriteByte(raw[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted tag starting at position %d", start)
			}
			val := strings.TrimSpace(sb.String())
			if val == "" {
				return nil, fmt.Errorf("empty quoted tag at position %d", start)
			}
			tokens = append(tokens, token{kind: tokTag, val: val, pos: start})
		default:
			start := i
			for i < len(raw) {
				c := raw[i]
				if unicode.IsSpace(rune(c)) || c == '(' || c == ')' || c == '!' || c == '&' || c == '|' || c == '"' || c == '\'' {
					break
				}
				i++
			}
			word := raw[start:i]
			switch {
			case strings.EqualFold(word, "AND"):
				tokens = append(tokens, token{kind: tokAnd, val: word, pos: start})
			case strings.EqualFold(word, "OR"):
				tokens = append(tokens, token{kind: tokOr, val: word, pos: start})
			case strings.EqualFold(word, "NOT"):
				tokens = append(tokens, token{kind: tokNot, val: word, pos: start})
			default:
				tokens = append(tokens, token{kind: tokTag, val: word, pos: start})
			}
		}
	}
	return tokens, nil
}

type parser struct {
	tokens []token
	pos    int
}

func (p *parser) peek() (token, bool) {
	if p.pos >= len(p.tokens) {
		return token{}, false
	}
	return p.tokens[p.pos], true
}

func (p *parser) parseOr() (Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for {
		tok, ok := p.peek()
		if !ok || tok.kind != tokOr {
			break
		}
		p.pos++
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &binaryExpr{op: tokOr, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		tok, ok := p.peek()
		if !ok || tok.kind != tokAnd {
			break
		}
		p.pos++
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &binaryExpr{op: tokAnd, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (Expr, error) {
	tok, ok := p.peek()
	if !ok {
		return nil, errors.New("unexpected end of tag expression")
	}
	if tok.kind == tokNot {
		p.pos++
		inner, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &notExpr{inner: inner}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (Expr, error) {
	tok, ok := p.peek()
	if !ok {
		return nil, errors.New("unexpected end of tag expression")
	}
	switch tok.kind {
	case tokLParen:
		p.pos++
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		closeTok, ok := p.peek()
		if !ok || closeTok.kind != tokRParen {
			return nil, fmt.Errorf("missing closing ')' for '(' at position %d", tok.pos)
		}
		p.pos++
		return inner, nil
	case tokTag:
		p.pos++
		return &tagExpr{tag: strings.ToLower(strings.TrimSpace(tok.val))}, nil
	default:
		return nil, fmt.Errorf("expected tag or '(' but found %q at position %d", tok.val, tok.pos)
	}
}

type tagExpr struct {
	tag string
}

func (e *tagExpr) Eval(tags []string) bool {
	return e.EvalSet(BuildTagSet(tags))
}

func (e *tagExpr) EvalSet(tagSet map[string]struct{}) bool {
	_, ok := tagSet[e.tag]
	return ok
}

type notExpr struct {
	inner Expr
}

func (e *notExpr) Eval(tags []string) bool {
	return !e.inner.Eval(tags)
}

func (e *notExpr) EvalSet(tagSet map[string]struct{}) bool {
	return !e.inner.EvalSet(tagSet)
}

type binaryExpr struct {
	op    tokenKind
	left  Expr
	right Expr
}

func (e *binaryExpr) Eval(tags []string) bool {
	return e.EvalSet(BuildTagSet(tags))
}

func (e *binaryExpr) EvalSet(tagSet map[string]struct{}) bool {
	switch e.op {
	case tokAnd:
		return e.left.EvalSet(tagSet) && e.right.EvalSet(tagSet)
	case tokOr:
		return e.left.EvalSet(tagSet) || e.right.EvalSet(tagSet)
	default:
		return false
	}
}

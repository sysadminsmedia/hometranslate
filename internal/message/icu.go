// Package message understands translatable strings well enough to refuse the ones
// that would break the app showing them.
package message

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// node is one piece of a parsed message.
type node struct {
	kind    byte // 'l' literal, 'a' argument, '#' plural number, 't' tag
	text    string
	options []option // plural and select branches
	inner   []node   // tag contents
}

type option struct {
	selector string
	nodes    []node
}

// icuParser follows @formatjs/icu-messageformat-parser, because that is what
// intl-messageformat runs in the browser: accepting more or less than it does
// would make the check pointless.
type icuParser struct {
	s   []rune
	pos int
}

var errUnclosed = errors.New("a “{” is never closed")

func parseICU(s string) ([]node, error) {
	p := &icuParser{s: []rune(s)}
	nodes, err := p.message(0, false, false)
	if err == nil && p.pos < len(p.s) {
		err = fmt.Errorf("unexpected “%c”", p.peek(0))
	}
	return nodes, err
}

func (p *icuParser) eof() bool { return p.pos >= len(p.s) }

func (p *icuParser) peek(n int) rune {
	if p.pos+n < len(p.s) {
		return p.s[p.pos+n]
	}
	return 0
}

func (p *icuParser) space() {
	for !p.eof() && unicode.Is(unicode.Pattern_White_Space, p.s[p.pos]) {
		p.pos++
	}
}

func (p *icuParser) eat(r rune) bool {
	if p.peek(0) == r && !p.eof() {
		p.pos++
		return true
	}
	return false
}

func isAlpha(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

func (p *icuParser) identifier() string {
	start := p.pos
	for !p.eof() {
		r := p.s[p.pos]
		if unicode.Is(unicode.Pattern_White_Space, r) || unicode.Is(unicode.Pattern_Syntax, r) {
			break
		}
		p.pos++
	}
	return string(p.s[start:p.pos])
}

func (p *icuParser) message(depth int, plural, inTag bool) ([]node, error) {
	var out []node
	if depth > 50 {
		return nil, errors.New("nested too deeply")
	}
	for !p.eof() {
		switch c := p.peek(0); {
		case c == '{':
			n, err := p.argument(depth)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		case c == '}' && depth > 0:
			return out, nil
		case c == '#' && plural:
			p.pos++
			out = append(out, node{kind: '#'})
		case c == '<' && p.peek(1) == '/':
			if inTag {
				return out, nil
			}
			return nil, errors.New("a closing tag has no opening tag; to show HTML, quote it like '</b>'")
		case c == '<' && isAlpha(p.peek(1)):
			n, err := p.tag(depth, plural)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		default:
			out = append(out, node{kind: 'l', text: p.literal(depth, plural)})
		}
	}
	return out, nil
}

func (p *icuParser) literal(depth int, plural bool) string {
	var b strings.Builder
	for !p.eof() {
		c := p.peek(0)
		if c == '\'' && p.quoted(&b, plural) {
			continue
		}
		if c == '{' || c == '#' && plural || c == '}' && depth > 0 {
			break
		}
		if c == '<' && (isAlpha(p.peek(1)) || p.peek(1) == '/') {
			break
		}
		b.WriteRune(c)
		p.pos++
	}
	return b.String()
}

// quoted handles an apostrophe that starts quoted text or is doubled. A lone
// apostrophe, as in "don't", is ordinary text and is left to the caller.
func (p *icuParser) quoted(b *strings.Builder, plural bool) bool {
	switch p.peek(1) {
	case '\'':
		b.WriteByte('\'')
		p.pos += 2
		return true
	case '{', '<', '>', '}':
	case '#':
		if !plural {
			return false
		}
	default:
		return false
	}
	p.pos++
	for !p.eof() {
		if p.peek(0) == '\'' {
			if p.peek(1) != '\'' {
				p.pos++
				return true
			}
			p.pos++
		}
		b.WriteRune(p.peek(0))
		p.pos++
	}
	return true
}

func (p *icuParser) tag(depth int, plural bool) (node, error) {
	p.pos++
	start := p.pos
	for !p.eof() && isTagRune(p.peek(0)) {
		p.pos++
	}
	name := string(p.s[start:p.pos])
	p.space()
	if p.peek(0) == '/' && p.peek(1) == '>' {
		p.pos += 2
		return node{kind: 'l', text: "<" + name + "/>"}, nil
	}
	if !p.eat('>') {
		return node{}, fmt.Errorf("“<%s” is not a complete tag; to show HTML, quote it like '<%s>'", name, name)
	}
	inner, err := p.message(depth+1, plural, true)
	if err != nil {
		return node{}, err
	}
	closing := []rune("</" + name)
	for _, r := range closing {
		if !p.eat(r) {
			return node{}, fmt.Errorf("<%s> is never closed", name)
		}
	}
	p.space()
	if !p.eat('>') {
		return node{}, fmt.Errorf("<%s> is never closed", name)
	}
	return node{kind: 't', text: name, inner: inner}, nil
}

func isTagRune(r rune) bool {
	return r == '-' || r == '.' || r == '_' || r >= '0' && r <= '9' || isAlpha(r) || r == 0xB7 || r >= 0xC0 && r != 0xD7 && r != 0xF7
}

func (p *icuParser) argument(depth int) (node, error) {
	p.pos++
	p.space()
	if p.eof() {
		return node{}, errUnclosed
	}
	if p.peek(0) == '}' {
		return node{}, errors.New("“{}” has no name in it")
	}
	name := p.identifier()
	if name == "" {
		return node{}, fmt.Errorf("“%c” cannot start a placeholder name", p.peek(0))
	}
	p.space()
	if p.eof() {
		return node{}, errUnclosed
	}
	if p.eat('}') {
		return node{kind: 'a', text: name}, nil
	}
	if !p.eat(',') {
		return node{}, fmt.Errorf("{%s} is malformed near “%c”", name, p.peek(0))
	}
	p.space()
	typ := p.identifier()
	p.space()
	switch typ {
	case "number", "date", "time":
		if p.eat(',') {
			p.space()
			if err := p.style(); err != nil {
				return node{}, err
			}
		}
		if !p.eat('}') {
			return node{}, errUnclosed
		}
		return node{kind: 'a', text: name}, nil
	case "plural", "selectordinal", "select":
		if !p.eat(',') {
			return node{}, fmt.Errorf("{%s, %s} needs a comma and its options", name, typ)
		}
		opts, err := p.options(depth, name, typ != "select")
		if err != nil {
			return node{}, err
		}
		if !p.eat('}') {
			return node{}, errUnclosed
		}
		return node{kind: 'a', text: name, options: opts}, nil
	case "":
		return node{}, fmt.Errorf("{%s, …} is missing its type", name)
	}
	return node{}, fmt.Errorf("“%s” is not a type; use plural, select, selectordinal, number, date or time", typ)
}

// style skips a number or date style up to the closing brace.
func (p *icuParser) style() error {
	start, depth := p.pos, 0
	for !p.eof() {
		switch p.peek(0) {
		case '\'':
			p.pos++
			for !p.eof() && p.peek(0) != '\'' {
				p.pos++
			}
			if p.eof() {
				return errors.New("a quote in a number or date style is never closed")
			}
		case '{':
			depth++
		case '}':
			if depth == 0 {
				if strings.TrimSpace(string(p.s[start:p.pos])) == "" {
					return errors.New("a number or date style is empty")
				}
				return nil
			}
			depth--
		}
		p.pos++
	}
	return errUnclosed
}

func (p *icuParser) options(depth int, name string, plural bool) ([]option, error) {
	var out []option
	seen := map[string]bool{}
	p.space()
	if plural && strings.HasPrefix(string(p.s[p.pos:min(len(p.s), p.pos+7)]), "offset:") {
		p.pos += 7
		p.space()
		if !p.integer() {
			return nil, errors.New("“offset:” needs a whole number")
		}
		p.space()
	}
	for {
		start := p.pos
		sel := p.identifier()
		if sel == "" && plural && p.eat('=') {
			if !p.integer() {
				return nil, errors.New("“=” needs a whole number after it, like =0")
			}
			sel = string(p.s[start:p.pos])
		}
		if sel == "" {
			break
		}
		if seen[sel] {
			return nil, fmt.Errorf("{%s} lists “%s” twice", name, sel)
		}
		seen[sel] = true
		p.space()
		if !p.eat('{') {
			return nil, fmt.Errorf("“%s” in {%s} must be followed by its text in braces", sel, name)
		}
		nodes, err := p.message(depth+1, plural, false)
		if err != nil {
			return nil, err
		}
		if !p.eat('}') {
			return nil, errUnclosed
		}
		out = append(out, option{sel, nodes})
		p.space()
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("{%s} has no options", name)
	}
	if !seen["other"] {
		return nil, fmt.Errorf("{%s} needs an “other” option", name)
	}
	return out, nil
}

func (p *icuParser) integer() bool {
	if p.peek(0) == '-' || p.peek(0) == '+' {
		p.pos++
	}
	start := p.pos
	for p.peek(0) >= '0' && p.peek(0) <= '9' {
		p.pos++
	}
	return p.pos > start
}

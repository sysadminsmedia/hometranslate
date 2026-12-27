package message

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	vueArg    = regexp.MustCompile(`^\s*([A-Za-z_$][\w$-]*|\d+)\s*$`)
	vueLinked = regexp.MustCompile(`^@(?:\.[A-Za-z]+)?:(?:\(?([\w$.\-]+)\)?|\{)`)
)

// parseVue reads vue-i18n's own syntax: {name}, {0}, {'literal'}, @:linked.key,
// and plural forms separated by |.
func parseVue(s string) ([]node, error) {
	var forms []option
	var cur []node
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			cur = append(cur, node{kind: 'l', text: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(s); {
		switch c := s[i]; c {
		case '{':
			end := i + 1
			if rest := strings.TrimLeft(s[end:], " "); strings.HasPrefix(rest, "'") {
				open := len(s) - len(rest) + 1
				q := open
				for q < len(s) && s[q] != '\'' {
					if s[q] == '\\' {
						q++
					}
					q++
				}
				if q >= len(s) {
					return nil, errors.New("a quote inside “{'…'}” is never closed")
				}
				after := strings.TrimLeft(s[q+1:], " ")
				if !strings.HasPrefix(after, "}") {
					return nil, errUnclosed
				}
				lit.WriteString(strings.NewReplacer(`\'`, `'`, `\\`, `\`).Replace(s[open:q]))
				i = len(s) - len(after) + 1
				continue
			}
			n := strings.IndexByte(s[end:], '}')
			if n < 0 {
				return nil, errUnclosed
			}
			m := vueArg.FindStringSubmatch(s[end : end+n])
			if m == nil {
				return nil, fmt.Errorf("“%s” is not a placeholder; to show a brace, write {'{'}", s[i:end+n+1])
			}
			flush()
			cur = append(cur, node{kind: 'a', text: m[1]})
			i = end + n + 1
		case '}':
			return nil, errors.New("a “}” has no opening brace; to show one, write {'}'}")
		case '@':
			if m := vueLinked.FindString(s[i:]); m != "" {
				flush()
				if strings.HasSuffix(m, "{") {
					i += len(m) - 1
					continue
				}
				cur = append(cur, node{kind: 'l', text: m})
				i += len(m)
				continue
			}
			if i+1 < len(s) && (s[i+1] == ':' || s[i+1] == '.') {
				return nil, errors.New("“@:” must be followed by a message key; to show an @, write {'@'}")
			}
			lit.WriteByte(c)
			i++
		case '|':
			flush()
			forms = append(forms, option{fmt.Sprint(len(forms)), cur})
			cur = nil
			i++
		default:
			lit.WriteByte(c)
			i++
		}
	}
	flush()
	if forms == nil {
		return cur, nil
	}
	forms = append(forms, option{fmt.Sprint(len(forms)), cur})
	// "count" and "n" are always available to plural messages.
	return []node{{kind: '|', options: forms}}, nil
}

package message

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Syntax is how a project's messages are written.
type Syntax string

const (
	ICU Syntax = "icu"
	Vue Syntax = "vue-i18n"
)

func (s Syntax) Valid() bool { return s == ICU || s == Vue }

// Issue is something wrong with a translation. An error would break the app or
// change its markup, so it cannot be saved; a warning only deserves a look.
type Issue struct {
	Error bool   `json:"error"`
	Text  string `json:"text"`
}

func parse(syn Syntax, s string) ([]node, error) {
	if syn == Vue {
		return parseVue(s)
	}
	return parseICU(s)
}

// edge separates what is only sometimes shown together: the options of a plural
// or select, and the text around them. A tag that crosses one would read
// differently from what was checked, so it never counts as a tag.
const edge = '\x00'

type summary struct {
	args, tags map[string]bool
	markup     strings.Builder // literal text with placeholders written as {name}
	plural     bool
}

func (m *summary) walk(nodes []node) {
	for _, n := range nodes {
		switch n.kind {
		case 'l':
			m.markup.WriteString(n.text)
		case '#':
			m.markup.WriteByte('#')
		case 't':
			m.tags[n.text] = true
			m.walk(n.inner)
		case 'a', '|':
			if n.kind == '|' {
				m.plural = true
			} else {
				m.args[n.text] = true
				if n.options == nil {
					m.markup.WriteString("{" + n.text + "}")
				}
			}
			for _, o := range n.options {
				m.markup.WriteByte(edge)
				m.walk(o.nodes)
			}
			if n.options != nil {
				m.markup.WriteByte(edge)
			}
		}
	}
}

func summarize(nodes []node) *summary {
	m := &summary{args: map[string]bool{}, tags: map[string]bool{}}
	m.walk(nodes)
	return m
}

var (
	htmlTag = regexp.MustCompile(`<[^<>\x00]*>`)
	// A “<” before anything else is ordinary text to a browser, as in "a < b".
	openTag = regexp.MustCompile(`<([A-Za-z/!?{@\x00]|$)`)
)

// Check compares a translation with its source text.
func Check(syn Syntax, source, translation string) []Issue {
	tn, err := parse(syn, translation)
	if err != nil {
		return []Issue{{true, capitalize(err.Error()) + "."}}
	}
	sn, err := parse(syn, source)
	if err != nil {
		return nil // nothing sensible to compare with
	}
	src, tr := summarize(sn), summarize(tn)
	var out []Issue
	fail := func(f string, a ...any) { out = append(out, Issue{true, fmt.Sprintf(f, a...)}) }
	warn := func(f string, a ...any) { out = append(out, Issue{false, fmt.Sprintf(f, a...)}) }

	for _, a := range sorted(tr.args) {
		if src.args[a] || src.plural && (a == "count" || a == "n") {
			continue
		}
		fail("{%s} is not in the source text, so the app has no value for it.", a)
	}
	for _, a := range sorted(src.args) {
		if !tr.args[a] {
			warn("{%s} from the source text is missing.", a)
		}
	}
	for _, t := range sorted(tr.tags) {
		if !src.tags[t] {
			fail("<%s> is not in the source text.", t)
		}
	}
	for _, t := range sorted(src.tags) {
		if !tr.tags[t] {
			warn("<%s> from the source text is missing.", t)
		}
	}

	// Apps put some messages on the page as HTML. A translation may reuse the
	// source's markup, but anything new could be a script or a hostile link.
	allowed := map[string]bool{}
	for _, t := range htmlTag.FindAllString(src.markup.String(), -1) {
		allowed[t] = true
	}
	rest := htmlTag.ReplaceAllStringFunc(tr.markup.String(), func(t string) string {
		if allowed[t] {
			return ""
		}
		fail("The HTML %s is not in the source text.", t)
		return ""
	})
	if openTag.MatchString(rest) && translation != source {
		fail("“<” is not in the source text.")
	}

	if s, t := edges(source), edges(translation); s != t {
		warn("The source text and the translation start or end with different spacing.")
	}
	return out
}

// HasErrors reports whether any issue would stop the translation being saved.
func HasErrors(issues []Issue) bool {
	return slices.ContainsFunc(issues, func(i Issue) bool { return i.Error })
}

func edges(s string) [2]bool {
	return [2]bool{strings.TrimLeft(s, " \n") != s, strings.TrimRight(s, " \n") != s}
}

func sorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func capitalize(s string) string {
	if s != "" && isAlpha(rune(s[0])) {
		return strings.ToUpper(s[:1]) + s[1:]
	}
	return s
}

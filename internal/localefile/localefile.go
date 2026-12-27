// Package localefile edits JSON message files without disturbing anything else
// in them, so a commit's diff shows only the messages that changed.
package localefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// File is a JSON object of messages, nested or flat, in its original key order.
type File struct {
	root   *object
	indent string
	eol    bool
}

type object struct {
	keys []string
	vals map[string]any // *object, string, or json.RawMessage for anything else
}

var indentRe = regexp.MustCompile(`^\{\r?\n([ \t]+)"`)

// Parse reads a file. Empty input is an empty file.
func Parse(b []byte) (*File, error) {
	f := &File{root: newObject(), indent: "    ", eol: true}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if len(bytes.TrimSpace(b)) == 0 {
		return f, nil
	}
	if m := indentRe.FindSubmatch(b); m != nil {
		f.indent = string(m[1])
	}
	f.eol = bytes.HasSuffix(b, []byte("\n"))
	dec := json.NewDecoder(bytes.NewReader(b))
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if t != json.Delim('{') {
		return nil, errors.New("expected a JSON object")
	}
	if f.root, err = readObject(dec); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected content after the JSON object")
	}
	return f, nil
}

// NewLike returns an empty file with the same formatting as f.
func NewLike(f *File) *File { return &File{root: newObject(), indent: f.indent, eol: f.eol} }

func newObject() *object { return &object{vals: map[string]any{}} }

func (o *object) set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

func (o *object) remove(k string) {
	delete(o.vals, k)
	for i, x := range o.keys {
		if x == k {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			return
		}
	}
}

func readObject(dec *json.Decoder) (*object, error) {
	o := newObject()
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key := t.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		switch raw[0] {
		case '{':
			sub := json.NewDecoder(bytes.NewReader(raw))
			if _, err := sub.Token(); err != nil {
				return nil, err
			}
			v, err := readObject(sub)
			if err != nil {
				return nil, err
			}
			o.set(key, v)
		case '"':
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				return nil, err
			}
			o.set(key, s)
		default:
			o.set(key, raw)
		}
	}
	_, err := dec.Token() // closing brace
	return o, err
}

// Entry is one message. Path is its place in the file; Key joins it with dots,
// which is how vue-i18n refers to it.
type Entry struct {
	Key, Value string
	Path       []string
}

// Entries lists every message in file order.
func (f *File) Entries() []Entry {
	var out []Entry
	seen := map[string]bool{}
	var walk func(o *object, path []string)
	walk = func(o *object, path []string) {
		for _, k := range o.keys {
			p := append(path[:len(path):len(path)], k)
			switch v := o.vals[k].(type) {
			case *object:
				walk(v, p)
			case string:
				if key := strings.Join(p, "."); !seen[key] {
					seen[key] = true
					out = append(out, Entry{key, v, p})
				}
			}
		}
	}
	walk(f.root, nil)
	return out
}

// Set changes or adds a message. New messages keep a sorted object sorted.
func (f *File) Set(path []string, value string) error {
	if len(path) == 0 {
		return errors.New("empty path")
	}
	o := f.root
	for _, p := range path[:len(path)-1] {
		next, ok := o.vals[p].(*object)
		if !ok {
			if _, taken := o.vals[p]; taken {
				return fmt.Errorf("%s is a message, not a group", p)
			}
			next = newObject()
			o.insert(p, next)
		}
		o = next
	}
	last := path[len(path)-1]
	if _, isGroup := o.vals[last].(*object); isGroup {
		return fmt.Errorf("%s is a group, not a message", strings.Join(path, "."))
	}
	o.insert(last, value)
	return nil
}

func (o *object) insert(k string, v any) {
	_, exists := o.vals[k]
	wasSorted := sort.StringsAreSorted(o.keys)
	o.set(k, v)
	if !exists && wasSorted {
		sort.Strings(o.keys)
	}
}

// Delete removes a message and any group it leaves empty.
func (f *File) Delete(path []string) {
	var del func(o *object, path []string)
	del = func(o *object, path []string) {
		if len(path) == 1 {
			if _, isGroup := o.vals[path[0]].(*object); !isGroup {
				o.remove(path[0])
			}
			return
		}
		if sub, ok := o.vals[path[0]].(*object); ok {
			del(sub, path[1:])
			if len(sub.keys) == 0 {
				o.remove(path[0])
			}
		}
	}
	if len(path) > 0 {
		del(f.root, path)
	}
}

// Bytes writes the file back out.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	f.write(&b, f.root, "")
	if f.eol {
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func (f *File) write(b *bytes.Buffer, o *object, prefix string) {
	if len(o.keys) == 0 {
		b.WriteString("{}")
		return
	}
	inner := prefix + f.indent
	b.WriteString("{\n")
	for i, k := range o.keys {
		b.WriteString(inner)
		b.WriteString(quote(k))
		b.WriteString(": ")
		switch v := o.vals[k].(type) {
		case *object:
			f.write(b, v, inner)
		case string:
			b.WriteString(quote(v))
		case json.RawMessage:
			b.Write(v)
		}
		if i < len(o.keys)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString(prefix + "}")
}

// quote writes s the way JSON.stringify and Python's json.dumps do, rather than
// with Go's extra escaping of <, >, &, U+2028 and U+2029.
func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out := strings.TrimSuffix(b.String(), "\n")
	if strings.ContainsAny(s, "\u2028\u2029") {
		out = lineSep.ReplaceAllStringFunc(out, func(m string) string {
			if strings.HasSuffix(m, "8") {
				return strings.TrimSuffix(m, `\u2028`) + "\u2028"
			}
			return strings.TrimSuffix(m, `\u2029`) + "\u2029"
		})
	}
	return out
}

// An even number of backslashes before \u2028 means the escape itself is real.
var lineSep = regexp.MustCompile(`(?:\\\\)*\\u202[89]`)

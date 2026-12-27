package web

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"hometranslate/internal/message"
)

func catalog(t *testing.T) map[string]string {
	b, err := os.ReadFile("src/locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]map[string]string
	if err := json.Unmarshal(b, &tree); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for group, messages := range tree {
		for k, m := range messages {
			out[group+"."+k] = m
		}
	}
	return out
}

func TestMessages(t *testing.T) {
	code := ""
	_ = filepath.WalkDir("src", func(name string, d fs.DirEntry, _ error) error {
		if ext := filepath.Ext(name); ext == ".vue" || ext == ".ts" {
			b, _ := os.ReadFile(name)
			code += string(b)
		}
		return nil
	})
	for key, m := range catalog(t) {
		if issues := message.Check(message.ICU, m, m); len(issues) != 0 {
			t.Errorf("%s: %v", key, issues)
		}
		// vue-tsc finds keys that do not exist; this finds the ones nobody uses.
		if !strings.HasPrefix(key, "server.") && !regexp.MustCompile("[\"'`]"+regexp.QuoteMeta(key)+"[\"'`]").MatchString(code) {
			t.Errorf("%s is not used", key)
		}
	}
}

var (
	verb = regexp.MustCompile(`%[scdq]`)
	arg  = regexp.MustCompile(`\{\w+\}`)
)

// plain writes a simple ICU message as it reads, with X for every placeholder.
func plain(m string) string {
	var b strings.Builder
	for i := 0; i < len(m); i++ {
		switch {
		case strings.HasPrefix(m[i:], "''"):
			b.WriteByte('\'')
			i++
		case m[i] == '\'' && i+1 < len(m) && strings.IndexByte("{}<>", m[i+1]) >= 0:
			for i++; i < len(m); i++ {
				if strings.HasPrefix(m[i:], "''") {
					b.WriteByte('\'')
					i++
				} else if m[i] == '\'' {
					break
				} else {
					b.WriteByte(m[i])
				}
			}
		default:
			if a := arg.FindString(m[i:]); a != "" && strings.HasPrefix(m[i:], a) {
				b.WriteByte('X')
				i += len(a) - 1
			} else {
				b.WriteByte(m[i])
			}
		}
	}
	return b.String()
}

// The site recognises what the server says by its English text, so every sentence
// meant for people has to be in the catalog exactly as the server writes it.
func TestServerMessages(t *testing.T) {
	said := map[string]string{}
	for _, dir := range []string{"server", "config", "sync", "message"} {
		files, _ := filepath.Glob("../internal/" + dir + "/*.go")
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					// Parse errors become sentences in message.Check.
					sel, ok := n.Fun.(*ast.SelectorExpr)
					if dir != "message" || !ok || sel.Sel.Name != "New" && sel.Sel.Name != "Errorf" || len(n.Args) == 0 {
						return true
					}
					if lit, ok := n.Args[0].(*ast.BasicLit); ok {
						s, _ := strconv.Unquote(lit.Value)
						if s[0] < 0x80 && s[0] != '{' && s[0] != '<' {
							s = strings.ToUpper(s[:1]) + s[1:]
						}
						said[verb.ReplaceAllString(s, "X")+"."] = name
					}
				case *ast.BinaryExpr: // "Signing in with " + name + " did not work."
					var parts func(e ast.Expr) string
					parts = func(e ast.Expr) string {
						switch e := e.(type) {
						case *ast.BinaryExpr:
							return parts(e.X) + parts(e.Y)
						case *ast.BasicLit:
							s, _ := strconv.Unquote(e.Value)
							return s
						}
						return "X"
					}
					if s := parts(n); n.Op == token.ADD && sentence(s) {
						said[s] = name
					}
				case *ast.BasicLit:
					if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING && sentence(s) {
						said[verb.ReplaceAllString(strings.ReplaceAll(s, "%q", `"%s"`), "X")] = name
					}
				}
				return true
			})
		}
	}
	for s := range said {
		if strings.HasPrefix(s, "Translations from HomeTranslate.") || strings.HasPrefix(s, "Keeps translations and") { // shown on GitHub, not here
			delete(said, s)
		}
	}
	known := map[string]string{}
	for key, m := range catalog(t) {
		if strings.HasPrefix(key, "server.") {
			known[plain(m)] = key
		}
	}
	for s, file := range said {
		if known[s] == "" {
			t.Errorf("%s says %q, which is not in locales/en.json", file, s)
		}
		delete(known, s)
	}
	for s, key := range known {
		t.Errorf("%s: the server never says %q", key, s)
	}
}

func sentence(s string) bool {
	if s == "" || !strings.HasSuffix(s, ".") || !strings.Contains(s, " ") {
		return false
	}
	return s[0] >= 'A' && s[0] <= 'Z' || s[0] == '%' || s[0] == '{' || s[0] == '<' || strings.HasPrefix(s, "“")
}

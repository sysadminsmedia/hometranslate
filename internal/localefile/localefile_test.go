package localefile

import (
	"os"
	"path/filepath"
	"testing"
)

const sample = `{
  "b": {
    "x": "1 < 2 & \"q\"",
    "z": "ü\n"
  },
  "a.flat": "dotted",
  "n": 3
}`

func TestEdits(t *testing.T) {
	f, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(f.Bytes()); got != sample {
		t.Fatalf("round trip changed the file:\n%s", got)
	}
	if e := f.Entries(); len(e) != 3 || e[2].Key != "a.flat" || len(e[2].Path) != 1 {
		t.Fatalf("entries: %+v", e)
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.Set([]string{"b", "y"}, "new"))
	must(f.Set([]string{"c", "d"}, "new group"))
	f.Delete([]string{"b", "x"})
	f.Delete([]string{"nope", "nope"})
	if f.Set([]string{"b"}, "x") == nil || f.Set([]string{"a.flat", "x"}, "x") == nil {
		t.Fatal("a message replaced a group, or the reverse")
	}
	want := "{\n  \"b\": {\n    \"y\": \"new\",\n    \"z\": \"ü\\n\"\n  },\n  \"a.flat\": \"dotted\",\n  \"n\": 3,\n  \"c\": {\n    \"d\": \"new group\"\n  }\n}"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	f.Delete([]string{"c", "d"})
	if len(f.root.keys) != 3 {
		t.Fatal("empty group left behind")
	}
}

func TestRejectsBadInput(t *testing.T) {
	for _, s := range []string{`[]`, `{"a":`, `{} x`, `"a"`} {
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}

// Point HT_LOCALES at a real project's files, for example
// ../../../homebox/frontend/locales, to prove they survive unchanged.
func TestRealFiles(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(os.Getenv("HT_LOCALES"), "*.json"))
	if os.Getenv("HT_LOCALES") == "" || len(files) == 0 {
		t.Skip("HT_LOCALES not set")
	}
	for _, p := range files {
		if filepath.Base(p) == "en.json" {
			continue // the source file is edited by hand and never written by us
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(b)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if string(f.Bytes()) != string(b) {
			t.Errorf("%s would be reformatted", filepath.Base(p))
		}
	}
	t.Logf("%d files", len(files))
}

package message

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	link := `See '<'a href="https://x.test/v{ version }"'>'notes'</a>'`
	cases := []struct {
		name, src, tr string
		syn           Syntax
		want          string // substring of the first issue, "" for none
		blocks        bool
	}{
		{"plain", "Save", "Speichern", ICU, "", false},
		{"apostrophe", "Do not", "N'oubliez pas l'eau", ICU, "", false},
		{"plural", "{count, plural, one {item} other {items}}", "{count, plural, one {# вещь} few {# вещи} many {# вещей} other {# вещи}}", ICU, "", false},
		{"no other", "{count, plural, one {a} other {b}}", "{count, plural, one {a}}", ICU, "other", true},
		{"unclosed", "Hi {name}", "Hallo {name", ICU, "never closed", true},
		{"renamed", "Hi {name}", "Hallo {nombre}", ICU, "{nombre}", true},
		{"dropped", "Hi {name}", "Hallo", ICU, "{name}", false},
		{"same link", link, `Siehe '<'a href="https://x.test/v{version}"'>'Hinweise'</a>'`, ICU, "", false},
		{"other link", link, `Siehe '<'a href="https://evil.test/v{version}"'>'Hinweise'</a>'`, ICU, "HTML", true},
		{"script", "Save", "'<img src=x onerror=alert(1)>'", ICU, "HTML", true},
		{"unfinished html", "Save", "'<img src=x onerror=alert(1) '", ICU, "“<”", true},
		{"html split across a plural", "{n, plural, other {x}}", "'<'{n, plural, other {img src=x onerror=alert(1)'>'}}", ICU, "“<”", true},
		{"html hidden behind an allowed tag", "'<b>'{n, plural, other {x}}'</b>'", "'<'{n, plural, one {b'>'} other {img src=x onerror=alert(1)'>'}}", ICU, "“<”", true},
		{"html from two options", "'<b>'x'</b>'{n, plural, other {}}", "{n, plural, one {'<'b} other {'<'img src=x}} onerror=alert(1)'>'", ICU, "“<”", true},
		{"html in one option", "{n, plural, other {'<b>'x'</b>'}}", "{n, plural, one {'<b>'y'</b>'} other {'<b>'z'</b>'}}", ICU, "", false},
		{"less than", "a and b", "a '<' b", ICU, "", false},
		{"unfinished html, source has a less than", "a '<' b", "'<'img src=x onerror=alert(1) ", ICU, "“<”", true},
		{"vue html through a link", "a", "<@:common.app onerror=x", Vue, "“<”", true},
		{"vue html through a changed link", "a", "<@.lower:common.app", Vue, "“<”", true},
		{"vue html across forms", "<b>a</b> | b", "<b | img src=x>", Vue, "“<”", true},
		{"unquoted html", "Save", "<b>Speichern</b>", ICU, "<b>", true},
		{"spacing", "Name: ", "Name:", ICU, "spacing", false},

		{"vue", "Hi {name}", "Hallo {name}", Vue, "", false},
		{"vue plural", "one item | {count} items", "{count} Ding | {n} Dinge", Vue, "", false},
		{"vue renamed", "Hi {name}", "Hallo {nombre}", Vue, "{nombre}", true},
		{"vue literal", "a{'@'}b", "c{'@'}d {'{'}", Vue, "", false},
		{"vue linked", "@:common.app", "@.upper:common.app", Vue, "", false},
		{"vue stray brace", "Hi", "Hallo }", Vue, "opening brace", true},
		{"vue script", "Hi", "<script>x</script>", Vue, "HTML", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Check(c.syn, c.src, c.tr)
			if c.want == "" {
				if len(got) != 0 {
					t.Fatalf("unexpected issues: %v", got)
				}
				return
			}
			if len(got) == 0 || !strings.Contains(got[0].Text, c.want) || HasErrors(got) != c.blocks {
				t.Fatalf("got %v, want %q (blocks=%v)", got, c.want, c.blocks)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add("{a, plural, one {'{'#} other {<b>x</b>}}")
	f.Add("@:{'a'} | {b}")
	f.Fuzz(func(t *testing.T, s string) {
		Check(ICU, s, s)
		Check(Vue, s, s)
	})
}

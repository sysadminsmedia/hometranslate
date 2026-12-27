package server

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"hometranslate/internal/store"
)

func TestMainLanguage(t *testing.T) {
	for _, list := range [][]store.Locale{nil, {{Code: "af"}, {Code: "zh-CN"}}, {{Code: "en", Translated: 1}}} {
		n := 0
		for _, l := range withMain(list, "en", 9) {
			if l.Code == "en" && l.Translated == 9 {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%v: the main language is listed %d times", list, n)
		}
	}
}

func TestBadges(t *testing.T) {
	hostile := `</title><script>alert(1)</script>&"`
	for name, svg := range map[string]string{
		"badge": badgeSVG(hostile, 48),
		"chart": chartSVG(hostile, []store.Locale{{Code: "de", Translated: 5}, {Code: hostile}}, 10),
		"empty": chartSVG("x", nil, 0),
	} {
		d := xml.NewDecoder(strings.NewReader(svg))
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if e, ok := tok.(xml.StartElement); ok && e.Name.Local == "script" {
				t.Fatalf("%s: text became markup", name)
			}
		}
	}
	for code, want := range map[string]string{
		"de": "German", "pt-BR": "Portuguese (Brazil)", "pt_BR": "Portuguese (Brazil)", "en@pirate": "English (pirate)", "sr-Latn": "Serbian (Latin)", "??": "??",
	} {
		if got := englishName(code); got != want {
			t.Errorf("%s: got %q, want %q", code, got, want)
		}
	}
	if percent(1288, 1289) != 99 || percent(3, 0) != 0 || percent(5, 5) != 100 {
		t.Error("percent")
	}
}

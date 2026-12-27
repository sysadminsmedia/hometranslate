package server

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"hometranslate/internal/store"
)

// badge serves images for READMEs:
//
//	/badge/{project}/status.svg     how much is translated, over all languages
//	/badge/{project}/languages.svg  a bar for every language
//	/badge/{project}/de.svg         one language
func (s *Server) badge(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutSuffix(r.PathValue("file"), ".svg")
	p := project(r)
	spec := p.Spec()
	if !ok || spec == nil {
		problem(w, http.StatusNotFound, "Not found.")
		return
	}
	total, err := s.store.SourceCount(r.Context(), p.Server.Slug)
	if err != nil {
		fail(w, err)
		return
	}
	locales, err := s.store.Locales(r.Context(), p.Server.Slug)
	if err != nil {
		fail(w, err)
		return
	}

	var svg string
	switch name {
	case "status":
		done := 0
		for _, l := range locales {
			done += l.Translated
		}
		svg = badgeSVG("translated", percent(done, total*len(locales)))
	case "languages":
		svg = chartSVG(spec.Name, locales, total)
	default:
		i := slices.IndexFunc(locales, func(l store.Locale) bool { return l.Code == name })
		if i < 0 {
			problem(w, http.StatusNotFound, "No such language.")
			return
		}
		svg = badgeSVG(englishName(name), percent(locales[i].Translated, total))
	}

	h := w.Header()
	h.Set("Content-Type", "image/svg+xml; charset=utf-8")
	// GitHub shows READMEs through a proxy that keeps images as long as this says.
	if s.live().PublicRead {
		h.Set("Cache-Control", "public, max-age=300")
	} else {
		h.Set("Cache-Control", "private, no-store")
	}
	etag := fmt.Sprintf(`W/"%x"`, sha256.Sum256([]byte(svg)))
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(svg))
}

// percent rounds down, so that 100% means finished.
func percent(done, total int) int {
	if total <= 0 {
		return 0
	}
	return min(100, done*100/total)
}

// englishName matches how the site names languages: "Portuguese (Brazil)".
func englishName(code string) string {
	base, variant, _ := strings.Cut(code, "@")
	tag, err := language.Parse(base)
	if err != nil {
		return code
	}
	b, script, region := tag.Raw()
	name := display.English.Languages().Name(b)
	if name == "" {
		return code
	}
	var extra []string
	if n := display.English.Scripts().Name(script); n != "" && script.String() != "Zzzz" {
		extra = append(extra, n)
	}
	if n := display.English.Regions().Name(region); n != "" && region.String() != "ZZ" {
		extra = append(extra, n)
	}
	if variant != "" {
		extra = append(extra, variant)
	}
	if len(extra) > 0 {
		name += " (" + strings.Join(extra, ", ") + ")"
	}
	return name
}

// textWidth estimates the width of text at 11px. The image states the width it
// assumed, so a viewer's own font is fitted to it.
func textWidth(s string) int {
	w := 0.0
	for _, r := range s {
		switch {
		case strings.ContainsRune("ijlI.,()' ", r):
			w += 4
		case strings.ContainsRune("mwMW%", r):
			w += 10
		case r > 0x2e80: // CJK
			w += 11
		default:
			w += 6.8
		}
	}
	return int(w + 0.5)
}

func badgeSVG(label string, pct int) string {
	color := "#a8431c"
	if pct >= 90 {
		color = "#2b7a4b"
	} else if pct >= 50 {
		color = "#80660a"
	}
	value := fmt.Sprintf("%d%%", pct)
	lw, vw := textWidth(label), textWidth(value)
	left, all := lw+14, lw+vw+28
	label = html.EscapeString(label)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%[1]d" height="20" role="img" aria-label="%[2]s: %[3]s"><title>%[2]s: %[3]s</title>`+
		`<clipPath id="r"><rect width="%[1]d" height="20" rx="3"/></clipPath>`+
		`<g clip-path="url(#r)"><rect width="%[1]d" height="20" fill="#444d48"/><rect x="%[4]d" width="%[5]d" height="20" fill="%[6]s"/></g>`+
		`<g fill="#fff" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" font-size="11"><text x="7" y="14" textLength="%[7]d">%[2]s</text><text x="%[8]d" y="14" textLength="%[9]d">%[3]s</text></g></svg>`,
		all, label, value, left, all-left, color, lw, left+7, vw)
}

func chartSVG(project string, locales []store.Locale, total int) string {
	const width, row, col, bar = 830, 24, 425, 120
	locales = slices.Clone(locales)
	slices.SortStableFunc(locales, func(a, b store.Locale) int {
		return cmp.Or(cmp.Compare(b.Translated, a.Translated), cmp.Compare(englishName(a.Code), englishName(b.Code)))
	})
	rows := (len(locales) + 1) / 2
	if len(locales) <= 8 {
		rows = len(locales)
	}
	w := width
	if rows == len(locales) {
		w = width - col
	}
	title := html.EscapeString(project + " translations")
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%[1]d" height="%[2]d" viewBox="0 0 %[1]d %[2]d" role="img" aria-label="%[3]s"><title>%[3]s</title>`, w, max(rows, 1)*row, title)
	// No background: it has to sit on both of GitHub's themes.
	b.WriteString(`<style>text{font:13px -apple-system,"Segoe UI",Helvetica,Arial,sans-serif;fill:#1f2328}.t{fill:#d5dcd8}.b{fill:#3f7a58}` +
		`@media(prefers-color-scheme:dark){text{fill:#e6edf3}.t{fill:#323c36}.b{fill:#6fa886}}</style>`)
	if len(locales) == 0 {
		b.WriteString(`<text x="0" y="16">No translations yet</text>`)
	}
	for i, l := range locales {
		x, y := i/max(rows, 1)*col, i%max(rows, 1)*row
		pct := percent(l.Translated, total)
		fmt.Fprintf(&b, `<text x="%d" y="%d">%s</text><rect class="t" x="%d" y="%d" width="%d" height="8" rx="4"/>`, x, y+16, html.EscapeString(englishName(l.Code)), x+225, y+8, bar)
		if pct > 0 {
			fmt.Fprintf(&b, `<rect class="b" x="%d" y="%d" width="%d" height="8" rx="4"/>`, x+225, y+8, max(8, bar*pct/100))
		}
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="end">%d%%</text>`, x+390, y+16, pct)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

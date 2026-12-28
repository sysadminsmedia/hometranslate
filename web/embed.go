// Package web holds the built editor.
package web

import (
	"embed"
	"io/fs"
)

// Languages names every language of ISO 639; see scripts/languages.mjs.
//
//go:embed src/languages.json
var Languages []byte

//go:embed all:dist
var files embed.FS

// Files is the content of dist.
func Files() fs.FS {
	f, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return f
}

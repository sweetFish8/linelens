// Package web bundles the dashboard's static assets into the binary so the
// whole tool ships as a single self-contained executable.
package web

import (
	"embed"
	"io/fs"
)

//go:embed assets
var embedded embed.FS

// Assets returns the dashboard filesystem rooted at the asset directory.
func Assets() fs.FS {
	sub, err := fs.Sub(embedded, "assets")
	if err != nil {
		panic(err) // embed path is a compile-time constant; can't fail
	}
	return sub
}

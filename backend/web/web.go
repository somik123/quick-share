// Package web embeds the built frontend. The Docker build copies frontend/dist here before
// `go build`; in the repo dist/ holds only a placeholder, so the API still builds and tests alone.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the built frontend, or nil when it hasn't been built into this binary.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}

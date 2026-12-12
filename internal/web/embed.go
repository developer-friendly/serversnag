//go:build webui

package web

import (
	"embed"
	"io/fs"
)

// The Dockerfile copies the built site here before it compiles. "all:" keeps
// the files Vite names with a leading underscore.
//
//go:embed all:dist
var dist embed.FS

var site = func() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}()

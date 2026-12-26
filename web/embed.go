package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var raw embed.FS

// FS is the built frontend with the dist prefix removed.
var FS, _ = fs.Sub(raw, "dist")

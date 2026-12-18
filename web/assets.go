package web

import (
	"embed"
	"io/fs"
)

//go:embed _ui/dist
var dist embed.FS

func Assets() fs.FS {
	assets, err := fs.Sub(dist, "_ui/dist")
	if err != nil {
		panic(err)
	}
	return assets
}

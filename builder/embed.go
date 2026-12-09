// Package buildingsite embeds the built-in resource tree.
package buildingsite

import (
	"embed"
	"io/fs"
)

// The all: prefix keeps dot- and underscore-prefixed entries such as
// __additional_podman-in-podman and the .gitkeep placeholders.
//
//go:embed all:resource
var resource embed.FS

// Resource returns the built-in resource tree rooted at resource/.
func Resource() fs.FS {
	sub, err := fs.Sub(resource, "resource")
	if err != nil {
		panic(err)
	}
	return sub
}

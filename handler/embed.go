// Package handler embeds the built-in resource tree.
package handler

import (
	"embed"
	"io/fs"
)

// The all: prefix keeps dot- and underscore-prefixed entries, which kind
// directories may hold as helper files.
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

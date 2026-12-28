// Package buildingsite embeds the built-in resource tree.
package buildingsite

import (
	"bytes"
	_ "embed"
	"fmt"
	"io/fs"
	"sync"

	"github.com/ngicks/go-fsys-helper/tarfs"
)

// Resource returns the built-in resource tree. Its root stands for resource/.
func Resource() fs.ReadLinkFS { return resource() }

// resourceTar is resource/ as `just generate` packs it. It is a tar instead of
// an embedded dir, since embed.FS drops file modes and symlinks. It is
// committed, since `go install` runs no generation step.
//
//go:embed resource.tar
var resourceTar []byte

var resource = sync.OnceValue(func() *tarfs.Fs {
	fsys, err := tarfs.New(bytes.NewReader(resourceTar), &tarfs.FsOption{HandleSymlink: true})
	if err != nil {
		panic(fmt.Errorf("embedded resource.tar: %w", err))
	}
	return fsys
})

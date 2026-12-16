package resourcedir

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/ngicks/go-fsys-helper/vroot"
)

// Unit is one resolved unit, such as a machine, taken wholesale from a
// single layer.
type Unit struct {
	Fs fs.FS
	// Layer names the providing layer for error messages.
	Layer string
}

// top returns the highest-precedence layer that has p as a non-empty
// directory. p "." stands for the layer itself.
//
// An empty directory shadows nothing, so a layer can hold a placeholder dir
// without hiding lower layers. A non-directory at p is an error: skipping it
// would silently resurrect a lower layer's tree that the user evidently meant
// to replace.
func top(layers []vroot.Fs[vroot.File], p string) (vroot.Fs[vroot.File], error) {
	for _, l := range slices.Backward(layers) {
		info, err := l.Stat(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("resolving %s in layer %s: %w", p, l.Name(), err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("resolving %s: layer %s has it as a non-directory", p, l.Name())
		}
		entries, err := vroot.ReadDir(l, p)
		if err != nil {
			return nil, fmt.Errorf("resolving %s in layer %s: %w", p, l.Name(), err)
		}
		if len(entries) > 0 {
			return l, nil
		}
	}
	return nil, fmt.Errorf("resolving %s: %w", p, fs.ErrNotExist)
}

func validUnitName(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.Contains(name, "/")
}

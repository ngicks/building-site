package resourcedir

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/ngicks/go-fsys-helper/vroot"
)

// RawFile is a notable file of a unit, opened unparsed. The caller closes it.
type RawFile interface {
	io.ReadCloser
	io.ReaderAt
}

// unit is one resolved unit, such as a machine, taken wholesale from a single
// layer. The typed units wrap it.
type unit struct {
	fsys vroot.Fs[vroot.File]
	// layer names the providing layer for error messages.
	layer string
}

func (u unit) ioFs() fs.FS { return vroot.ToIoFs(u.fsys) }

// open opens name as a regular file. It opens through the vroot.Fs instead of
// the fs.FS view, since only vroot.File carries ReadAt.
func (u unit) open(name string) (RawFile, error) {
	f, err := u.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, errors.Join(fmt.Errorf("%s is not a regular file", name), f.Close())
	}
	return f, nil
}

func (u unit) read(name string) ([]byte, error) {
	f, err := u.open(name)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	return b, errors.Join(err, f.Close())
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

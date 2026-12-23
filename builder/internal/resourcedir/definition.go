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

// RawFile is a notable file of a definition, opened unparsed. The caller closes it.
type RawFile interface {
	io.ReadCloser
	io.ReaderAt
}

// Ref addresses a definition in its category as <name>/<variant>. Both are single
// path elements.
type Ref struct {
	Name    string
	Variant string
}

// ParseRef parses <name>/<variant>.
func ParseRef(s string) (Ref, error) {
	name, variant, ok := strings.Cut(s, "/")
	r := Ref{Name: name, Variant: variant}
	if !ok || !r.valid() {
		return Ref{}, fmt.Errorf("invalid name %q: want <name>/<variant>", s)
	}
	return r, nil
}

func (r Ref) String() string { return r.Name + "/" + r.Variant }

func (r Ref) valid() bool {
	return validElem(r.Name) && validElem(r.Variant)
}

func validElem(s string) bool {
	return fs.ValidPath(s) && s != "." && !strings.Contains(s, "/")
}

// definition is one resolved <name>/<variant> of a category. [Artifact],
// [Machine] and [Unit] wrap it.
type definition struct {
	ref Ref
	// from is the definition's own FromFile, if hasFrom.
	from    Ref
	hasFrom bool
	// fsys is the resolved tree.
	fsys vroot.Fs[vroot.File]
	// chain lists the definition's own dir and the dirs it inherits from, child
	// first, for error messages.
	chain []definitionDir
}

// definitionDir is the dir that provides ref in one layer.
type definitionDir struct {
	ref   Ref
	layer string
	fsys  vroot.Fs[vroot.File]
}

func (def definition) ioFs() fs.FS { return vroot.ToIoFs(def.fsys) }

// layer names the layer that provides the definition's own dir.
func (def definition) layer() string { return def.chain[0].layer }

// fileErr wraps err of the notable file name with the definition and the layer
// that provides name in the resolved tree.
func (def definition) fileErr(kind, name string, err error) error {
	return fmt.Errorf("%s %s: %s in layer %s: %w", kind, def.ref, name, def.layerOf(name), err)
}

// layerOf names the layer whose dir provides name in the resolved tree, or
// the definition's own layer when no dir has it.
func (def definition) layerOf(name string) string {
	for _, d := range def.chain {
		if _, err := d.fsys.Lstat(name); err == nil {
			return d.layer
		}
	}
	return def.layer()
}

// open opens name as a regular file. It opens through the vroot.Fs instead of
// the fs.FS view, since only vroot.File carries ReadAt.
func (def definition) open(name string) (RawFile, error) {
	f, err := def.fsys.Open(name)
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

func (def definition) read(name string) ([]byte, error) {
	f, err := def.open(name)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	return b, errors.Join(err, f.Close())
}

// top returns the highest-precedence layer that has ref as a non-empty
// directory.
//
// An empty directory shadows nothing, so a layer can hold a placeholder dir
// without hiding lower layers. A non-directory at ref is an error: skipping it
// would silently resurrect a lower layer's tree that the user evidently meant
// to replace. A non-directory at ref.Name is an error too, and checking it
// first keeps an OS-backed layer from reporting ENOTDIR for ref.
func top(layers []vroot.Fs[vroot.File], ref Ref) (vroot.Fs[vroot.File], error) {
	p := ref.String()
	for _, l := range slices.Backward(layers) {
		ok, err := isDir(l, ref.Name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		ok, err = isDir(l, p)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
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

// isDir reports whether l has p as a directory. A missing p is false. A
// non-directory at p is an error naming the layer.
func isDir(l vroot.Fs[vroot.File], p string) (bool, error) {
	info, err := l.Stat(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("resolving %s in layer %s: %w", p, l.Name(), err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("resolving %s: layer %s has it as a non-directory", p, l.Name())
	}
	return true, nil
}

// hasRegular reports whether fsys has name as a regular file.
func hasRegular(fsys vroot.Fs[vroot.File], name string) (bool, error) {
	info, err := fsys.Stat(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s is not a regular file", name)
	}
	return true, nil
}

// dirNames returns the sorted union of directory names directly under p over
// layers. A plain file is no definition, so a placeholder such as .gitkeep or a
// README beside the variants is skipped; top still rejects a name that is a
// directory in one layer and a plain file in another.
func dirNames(layers []vroot.Fs[vroot.File], p string) ([]string, error) {
	var names []string
	for _, l := range layers {
		entries, err := vroot.ReadDir(l, p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("reading %s in layer %s: %w", p, l.Name(), err)
		}
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

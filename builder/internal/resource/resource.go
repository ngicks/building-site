// Package resource resolves resource trees across layers.
//
// A layer is a directory tree with the same structure as the built-in
// resource/ tree. Later layers take precedence over earlier ones.
//
// Resolution works per unit. The unit of artifact/ and machine/ is the first
// path component under the category dir, and the unit of builder/ is the whole
// builder/ dir. The highest-precedence layer that has the unit as a non-empty
// directory provides it wholesale, and lower layers contribute nothing to it.
// An empty directory shadows nothing. A non-directory at a unit's path is an
// error, since skipping it would silently resurrect a lower layer's tree that
// the user evidently meant to replace.
//
// Files never merge across layers. Merging would let a stale file from a lower
// layer leak into a tree the user meant to replace, which is hard to notice
// and debug.
package resource

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

const (
	builderDir = "builder"
	machineDir = "machine"
)

// Set is an ordered list of resource layers, lowest precedence first.
type Set struct {
	layers []layer
}

type layer struct {
	// name identifies the layer in error messages.
	name string
	fsys fs.FS
}

// New returns a Set over layers, lowest precedence first. Error messages name
// each layer by its index.
func New(layers ...fs.FS) *Set {
	s := &Set{}
	for i, l := range layers {
		s.layers = append(s.layers, layer{name: fmt.Sprintf("#%d", i), fsys: l})
	}
	return s
}

// Open returns a Set whose lowest layer is builtin, followed by dirs in the
// given order. Each dir must exist and be a directory.
func Open(builtin fs.FS, dirs []string) (*Set, error) {
	s := &Set{layers: []layer{{name: "built-in", fsys: builtin}}}
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, fmt.Errorf("resource dir: %w", err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("resource dir %q is not a directory", dir)
		}
		s.layers = append(s.layers, layer{name: dir, fsys: os.DirFS(dir)})
	}
	return s, nil
}

// Builder returns the builder/ tree of the highest-precedence layer that has
// it as a non-empty directory. It returns an error wrapping fs.ErrNotExist
// when no layer has one.
func (s *Set) Builder() (fs.FS, error) {
	l, err := s.top(builderDir)
	if err != nil {
		return nil, err
	}
	return fs.Sub(l.fsys, builderDir)
}

// Machine returns the machine/<name> tree of the highest-precedence layer that
// has it as a non-empty directory. It returns an error wrapping fs.ErrNotExist
// when no layer has one.
func (s *Set) Machine(name string) (fs.FS, error) {
	if !validUnitName(name) {
		return nil, fmt.Errorf("invalid machine name %q", name)
	}
	p := machineDir + "/" + name
	l, err := s.top(p)
	if err != nil {
		return nil, err
	}
	return fs.Sub(l.fsys, p)
}

// Machines returns the sorted names of all machines over the layers. Plain
// files under machine/, such as placeholders, are not machines.
func (s *Set) Machines() ([]string, error) {
	units, err := s.unitNames(machineDir)
	if err != nil {
		return nil, fmt.Errorf("listing machines: %w", err)
	}
	var names []string
	for _, name := range units {
		if _, err := s.top(machineDir + "/" + name); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("listing machines: %w", err)
		}
		names = append(names, name)
	}
	return names, nil
}

// top returns the highest-precedence layer that has p as a non-empty
// directory.
func (s *Set) top(p string) (layer, error) {
	for _, l := range slices.Backward(s.layers) {
		info, err := fs.Stat(l.fsys, p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return layer{}, fmt.Errorf("resolving %s in layer %s: %w", p, l.name, err)
		}
		if !info.IsDir() {
			return layer{}, fmt.Errorf("resolving %s: layer %s has it as a non-directory", p, l.name)
		}
		entries, err := fs.ReadDir(l.fsys, p)
		if err != nil {
			return layer{}, fmt.Errorf("resolving %s in layer %s: %w", p, l.name, err)
		}
		if len(entries) > 0 {
			return l, nil
		}
	}
	return layer{}, fmt.Errorf("resolving %s: %w", p, fs.ErrNotExist)
}

// unitNames returns the sorted union of directory names directly under
// category over all layers.
func (s *Set) unitNames(category string) ([]string, error) {
	var names []string
	for _, l := range s.layers {
		entries, err := fs.ReadDir(l.fsys, category)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("reading %s in layer %s: %w", category, l.name, err)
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

func validUnitName(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.Contains(name, "/")
}

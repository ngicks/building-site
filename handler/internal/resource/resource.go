// Package resource resolves kind definitions across resource layers.
//
// A layer is a directory tree with the same structure as the built-in
// resource/ tree. Later layers take precedence over earlier ones. The unit of
// resolution is kind/<name>: the highest-precedence layer that has it as a
// non-empty directory provides it wholesale, whether or not that directory
// holds kind.yaml. An empty directory shadows nothing. A non-directory at
// kind/<name> is an error, since skipping it would silently resurrect a lower
// layer's kind that the user evidently meant to replace.
//
// Files never merge across layers: a stale file from a lower layer leaking
// into a kind the user meant to replace is hard to notice.
package resource

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/ngicks/building-site/handler/internal/kind"
)

const kindDir = "kind"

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

// Kind returns the kind/<name> tree of the layer that provides it. It returns
// an error wrapping fs.ErrNotExist when no layer provides it or when the
// providing directory has no kind.yaml.
func (s *Set) Kind(name string) (fs.FS, error) {
	if !validName(name) {
		return nil, fmt.Errorf("invalid kind name %q", name)
	}
	p := kindDir + "/" + name
	l, err := s.top(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("unknown kind %q: %w", name, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("resolving kind %s: %w", name, err)
	}
	ok, err := hasDefinition(l.fsys, p)
	if err != nil {
		return nil, fmt.Errorf("resolving kind %s in layer %s: %w", name, l.name, err)
	}
	if !ok {
		return nil, fmt.Errorf("unknown kind %q: shadowed by a directory without %s in layer %s: %w",
			name, kind.FileName, l.name, fs.ErrNotExist)
	}
	return fs.Sub(l.fsys, p)
}

// Kinds returns the sorted names of all kinds over the layers. A name whose
// providing directory has no kind.yaml is not a kind.
func (s *Set) Kinds() ([]string, error) {
	var candidates []string
	for _, l := range s.layers {
		entries, err := fs.ReadDir(l.fsys, kindDir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("listing kinds in layer %s: %w", l.name, err)
		}
		for _, e := range entries {
			if e.IsDir() {
				candidates = append(candidates, e.Name())
			}
		}
	}
	slices.Sort(candidates)
	var names []string
	for _, name := range slices.Compact(candidates) {
		p := kindDir + "/" + name
		l, err := s.top(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("listing kinds: %w", err)
		}
		ok, err := hasDefinition(l.fsys, p)
		if err != nil {
			return nil, fmt.Errorf("listing kinds in layer %s: %w", l.name, err)
		}
		if ok {
			names = append(names, name)
		}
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

func hasDefinition(fsys fs.FS, dir string) (bool, error) {
	info, err := fs.Stat(fsys, dir+"/"+kind.FileName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s/%s is not a regular file", dir, kind.FileName)
	}
	return true, nil
}

func validName(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.Contains(name, "/")
}

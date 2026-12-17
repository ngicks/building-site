package resourcedir

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"syscall"

	"github.com/ngicks/go-fsys-helper/vroot"

	"github.com/ngicks/building-site/builder/internal/artifact"
)

// ArtifactDir is the artifact/ dir over the layers that have it.
type ArtifactDir struct {
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
}

// Open returns the artifact/<name> tree that defines the artifact. name is a
// slash path relative to artifact/.
//
// The layer that provides artifact/<first component of name> decides alone:
// it defines name when artifact/<name> directly contains config.json and
// no directory between artifact/ and it does. Otherwise name is unknown, even
// when a lower layer defines it. The error wraps fs.ErrNotExist then.
//
// The returned Artifact is valid until d is closed.
func (d ArtifactDir) Open(name string) (Artifact, error) {
	if !fs.ValidPath(name) || name == "." {
		return Artifact{}, fmt.Errorf("invalid artifact name %q", name)
	}
	first, _, _ := strings.Cut(name, "/")
	l, err := top(d.layers, first)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Artifact{}, fmt.Errorf("unknown artifact %q: %w", name, fs.ErrNotExist)
		}
		return Artifact{}, fmt.Errorf("resolving artifact %s: %w", name, err)
	}
	fsys := vroot.ToIoFs(l)
	inside, err := insideArtifact(fsys, name)
	if err != nil {
		return Artifact{}, fmt.Errorf("resolving artifact %s in layer %s: %w", name, l.Name(), err)
	}
	if inside {
		return Artifact{}, fmt.Errorf("unknown artifact %q: it lies inside another artifact in layer %s: %w",
			name, l.Name(), fs.ErrNotExist)
	}
	ok, err := hasConfig(fsys, name)
	if err != nil {
		return Artifact{}, fmt.Errorf("resolving artifact %s in layer %s: %w", name, l.Name(), err)
	}
	if !ok {
		if info, err := fs.Stat(fsys, name); err == nil && info.IsDir() {
			return Artifact{}, fmt.Errorf("unknown artifact %q: shadowed by a directory without %s in layer %s: %w",
				name, ArtifactConfigJson, l.Name(), fs.ErrNotExist)
		}
		return Artifact{}, fmt.Errorf("unknown artifact %q: layer %s provides %s/%s and does not define it: %w",
			name, l.Name(), artifactName, first, fs.ErrNotExist)
	}
	sub, err := vroot.Sub(l, name)
	if err != nil {
		return Artifact{}, fmt.Errorf("artifact %s in layer %s: %w", name, l.Name(), err)
	}
	return Artifact{name: name, u: unit{fsys: sub, layer: l.Name()}}, nil
}

// Names returns the sorted names of all artifacts over the layers. Each
// artifact/<first> subtree is listed from the single layer that provides it.
func (d ArtifactDir) Names() ([]string, error) {
	units, err := unitNames(d.layers)
	if err != nil {
		return nil, fmt.Errorf("listing artifacts: %w", err)
	}
	var names []string
	for _, first := range units {
		l, err := top(d.layers, first)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("listing artifacts: %w", err)
		}
		found, err := findArtifacts(vroot.ToIoFs(l), first)
		if err != nil {
			return nil, fmt.Errorf("listing artifacts in layer %s: %w", l.Name(), err)
		}
		names = append(names, found...)
	}
	slices.Sort(names)
	return names, nil
}

func (d ArtifactDir) Close() error { return closeAll(d.layers) }

// Artifact is the resolved artifact definition artifact/<name>.
type Artifact struct {
	name string
	u    unit
}

// Fs returns the whole artifact tree. [ArtifactConfigJson] refers to other
// files in it.
func (a Artifact) Fs() fs.FS { return a.u.ioFs() }

// Layer names the layer that provides the artifact definition.
func (a Artifact) Layer() string { return a.u.layer }

// ConfigJson reads, parses and validates [ArtifactConfigJson].
func (a Artifact) ConfigJson() (artifact.Config, error) {
	b, err := a.u.read(ArtifactConfigJson)
	if err != nil {
		return artifact.Config{}, a.fileErr(err)
	}
	cfg, err := artifact.Parse(b)
	if err != nil {
		return artifact.Config{}, a.fileErr(err)
	}
	return cfg, nil
}

// ConfigJsonRaw opens [ArtifactConfigJson] unparsed.
func (a Artifact) ConfigJsonRaw() (RawFile, error) {
	f, err := a.u.open(ArtifactConfigJson)
	if err != nil {
		return nil, a.fileErr(err)
	}
	return f, nil
}

func (a Artifact) fileErr(err error) error {
	return fmt.Errorf("artifact %s: %s in layer %s: %w", a.name, ArtifactConfigJson, a.u.layer, err)
}

// unitNames returns the sorted union of directory names directly under the
// category dir over all layers. A plain file is no unit, so a placeholder such
// as .gitkeep is skipped; top still rejects a name that is a directory in one
// layer and a plain file in another.
func unitNames(layers []vroot.Fs[vroot.File]) ([]string, error) {
	var names []string
	for _, l := range layers {
		entries, err := vroot.ReadDir(l, ".")
		if err != nil {
			return nil, fmt.Errorf("reading layer %s: %w", l.Name(), err)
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

// insideArtifact reports whether a proper ancestor of name holds
// ArtifactConfigJson. Such a path belongs to that artifact's tree, e.g. its
// overlay, and is never an artifact of its own.
func insideArtifact(layer fs.FS, name string) (bool, error) {
	elems := strings.Split(name, "/")
	for i := range len(elems) - 1 {
		ok, err := hasConfig(layer, path.Join(elems[:i+1]...))
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func hasConfig(layer fs.FS, dir string) (bool, error) {
	info, err := fs.Stat(layer, dir+"/"+ArtifactConfigJson)
	if err != nil {
		// A plain file on the way surfaces as ENOTDIR on an OS-backed layer; it
		// holds no artifact either.
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s/%s is not a regular file", dir, ArtifactConfigJson)
	}
	return true, nil
}

// findArtifacts walks root and stops descending at every directory that holds
// ArtifactConfigJson.
func findArtifacts(layer fs.FS, root string) ([]string, error) {
	var names []string
	err := fs.WalkDir(layer, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		ok, err := hasConfig(layer, p)
		if err != nil || !ok {
			return err
		}
		names = append(names, p)
		return fs.SkipDir
	})
	return names, err
}

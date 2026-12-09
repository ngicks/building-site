package resource

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"syscall"
)

const (
	artifactDir = "artifact"
	// ArtifactConfig marks a directory under artifact/ as an artifact
	// definition.
	ArtifactConfig = "config.json"
)

// Artifact returns the artifact/<name> tree that defines the artifact. name
// is a slash path relative to artifact/.
//
// The layer that provides artifact/<first component of name> decides alone:
// it defines name when artifact/<name> directly contains config.json and no
// directory between artifact/ and it does. Otherwise name is unknown, even
// when a lower layer defines it. The error wraps fs.ErrNotExist then.
func (s *Set) Artifact(name string) (fs.FS, error) {
	if !fs.ValidPath(name) || name == "." {
		return nil, fmt.Errorf("invalid artifact name %q", name)
	}
	first, _, _ := strings.Cut(name, "/")
	l, err := s.top(artifactDir + "/" + first)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("unknown artifact %q: %w", name, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("resolving artifact %s: %w", name, err)
	}
	p := artifactDir + "/" + name
	inside, err := insideArtifact(l.fsys, name)
	if err != nil {
		return nil, fmt.Errorf("resolving artifact %s in layer %s: %w", name, l.name, err)
	}
	if inside {
		return nil, fmt.Errorf("unknown artifact %q: it lies inside another artifact in layer %s: %w",
			name, l.name, fs.ErrNotExist)
	}
	ok, err := hasConfig(l.fsys, p)
	if err != nil {
		return nil, fmt.Errorf("resolving artifact %s in layer %s: %w", name, l.name, err)
	}
	if ok {
		return fs.Sub(l.fsys, p)
	}
	if info, err := fs.Stat(l.fsys, p); err == nil && info.IsDir() {
		return nil, fmt.Errorf("unknown artifact %q: shadowed by a directory without %s in layer %s: %w",
			name, ArtifactConfig, l.name, fs.ErrNotExist)
	}
	return nil, fmt.Errorf("unknown artifact %q: layer %s provides %s/%s and does not define it: %w",
		name, l.name, artifactDir, first, fs.ErrNotExist)
}

// Artifacts returns the sorted names of all artifacts over the layers. Each
// artifact/<first> subtree is listed from the single layer that provides it.
func (s *Set) Artifacts() ([]string, error) {
	units, err := s.unitNames(artifactDir)
	if err != nil {
		return nil, fmt.Errorf("listing artifacts: %w", err)
	}
	var names []string
	for _, first := range units {
		l, err := s.top(artifactDir + "/" + first)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("listing artifacts: %w", err)
		}
		found, err := findArtifacts(l.fsys, artifactDir+"/"+first)
		if err != nil {
			return nil, fmt.Errorf("listing artifacts in layer %s: %w", l.name, err)
		}
		names = append(names, found...)
	}
	slices.Sort(names)
	return names, nil
}

// insideArtifact reports whether a proper ancestor of artifact/<name> holds
// config.json. Such a path belongs to that artifact's tree, e.g. its overlay,
// and is never an artifact of its own.
func insideArtifact(layer fs.FS, name string) (bool, error) {
	elems := strings.Split(name, "/")
	for i := range len(elems) - 1 {
		ok, err := hasConfig(layer, path.Join(artifactDir, path.Join(elems[:i+1]...)))
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func hasConfig(layer fs.FS, dir string) (bool, error) {
	info, err := fs.Stat(layer, dir+"/"+ArtifactConfig)
	if err != nil {
		// A plain file on the way surfaces as ENOTDIR on os.DirFS; it holds no
		// artifact either.
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s/%s is not a regular file", dir, ArtifactConfig)
	}
	return true, nil
}

// findArtifacts walks root and stops descending at every directory that holds
// config.json.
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
		names = append(names, strings.TrimPrefix(p, artifactDir+"/"))
		return fs.SkipDir
	})
	return names, err
}

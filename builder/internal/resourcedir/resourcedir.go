// Package resourcedir expresses the resource tree as typed directories.
//
// A layer is a directory tree with the same structure as the built-in
// resource/ tree. A [ResourceDir] holds the layers, and each category under it
// opens as its own type that holds that category's dir of every layer.
package resourcedir

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/ngicks/go-fsys-helper/vroot"
	"github.com/ngicks/go-fsys-helper/vroot/osfs"
)

const (
	artifactName   = "artifact"
	builderName    = "builder"
	machineName    = "machine"
	automationName = "automation"

	// builtinName names the embedded layer in error messages.
	builtinName = "built-in"
)

// ResourceDir is the resource tree over its layers.
type ResourceDir struct {
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
	// owned is set when the ResourceDir opened the layers itself.
	owned bool
}

// New returns a ResourceDir over layers, lowest precedence first. Error
// messages identify a layer by its Name.
//
// The ResourceDir does not own layers. The caller closes them.
func New(layers ...vroot.Fs[vroot.File]) *ResourceDir {
	return &ResourceDir{layers: layers}
}

// Open returns a ResourceDir whose lowest layer is builtin, followed by dirs
// in the given order. Each dir must exist and be a directory. The caller
// closes the ResourceDir.
func Open(builtin fs.FS, dirs []string) (*ResourceDir, error) {
	layers := []vroot.Fs[vroot.File]{vroot.FromIoFs(noLinkFs{builtin}, builtinName)}
	for _, dir := range dirs {
		l, err := osfs.NewFs(dir)
		if err != nil {
			_ = closeAll(layers)
			return nil, fmt.Errorf("resource dir: %w", err)
		}
		layers = append(layers, vroot.Widen(l))
	}
	return &ResourceDir{layers: layers, owned: true}, nil
}

// Close closes the layers when Open created them. It does nothing for a
// ResourceDir from New, whose caller owns the layers.
func (r *ResourceDir) Close() error {
	if !r.owned {
		return nil
	}
	return closeAll(r.layers)
}

// Artifact opens the artifact/ dir of every layer that has one.
func (r *ResourceDir) Artifact() (ArtifactDir, error) {
	layers, err := r.open(artifactName)
	return ArtifactDir{layers: layers}, err
}

// Builder opens the builder/ dir of every layer that has one.
func (r *ResourceDir) Builder() (BuilderDir, error) {
	layers, err := r.open(builderName)
	return BuilderDir{layers: layers}, err
}

// Machine opens the machine/ dir of every layer that has one.
func (r *ResourceDir) Machine() (MachineDir, error) {
	layers, err := r.open(machineName)
	return MachineDir{layers: layers}, err
}

// Automation opens the automation/ dir of every layer that has one.
func (r *ResourceDir) Automation() (AutomationDir, error) {
	layers, err := r.open(automationName)
	return AutomationDir{layers: layers}, err
}

// open returns the category dir of every layer that has it, in layer order.
//
// A layer without the category is skipped, since a layer may define only some
// categories. A non-directory at the category's path is an error: skipping it
// would silently expose the lower layers the user evidently meant to replace.
func (r *ResourceDir) open(category string) (subs []vroot.Fs[vroot.File], err error) {
	defer func() {
		if err != nil {
			_ = closeAll(subs)
			subs = nil
		}
	}()
	for _, l := range r.layers {
		info, err := l.Stat(category)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return subs, fmt.Errorf("opening %s in layer %s: %w", category, l.Name(), err)
		}
		if !info.IsDir() {
			return subs, fmt.Errorf("opening %s: layer %s has it as a non-directory", category, l.Name())
		}
		sub, err := vroot.Sub(l, category)
		if err != nil {
			return subs, fmt.Errorf("opening %s in layer %s: %w", category, l.Name(), err)
		}
		subs = append(subs, layerNamed{Fs: sub, name: l.Name()})
	}
	return subs, nil
}

// layerNamed keeps the layer's own name on a category dir, so errors from
// the dir types name the layer the user passed.
type layerNamed struct {
	vroot.Fs[vroot.File]
	name string
}

func (l layerNamed) Name() string { return l.name }

func closeAll(layers []vroot.Fs[vroot.File]) error {
	var errs []error
	for _, l := range layers {
		errs = append(errs, l.Close())
	}
	return errors.Join(errs...)
}

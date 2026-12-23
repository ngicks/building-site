// Package resourcedir expresses the resource tree as typed directories.
//
// A layer is a directory tree with the same structure as the built-in
// resource/ tree. A [ResourceDir] holds the layers, and each category under it
// opens as its own type that holds that category's dir of every layer.
//
// The categories artifact/, machine/ and unit/ hold their definitions two levels
// deep, at <category>/<name>/<variant>/, and a [Ref] addresses one. The
// highest-precedence layer that has a definition as a non-empty dir provides it
// wholesale. A definition may inherit from another one of its category through
// [FromFile]: its resolved tree is its own dir laid over the resolved tree of
// the definition it names, file by file.
//
// A machine lists units, the reusable file trees laid over its root, in its
// [ConfigJson].
package resourcedir

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/ngicks/go-fsys-helper/vroot"
	"github.com/ngicks/go-fsys-helper/vroot/osfs"
)

const (
	artifactName = "artifact"
	machineName  = "machine"
	unitName     = "unit"

	// builtinName names the embedded layer in error messages.
	builtinName = "built-in"
)

// Notable files and dirs inside a definition.
const (
	// ConfigJson declares the type of an artifact or machine. The resolved
	// tree of every artifact and machine has it. A unit has none.
	ConfigJson = "config.json"
	// FromFile names the definition another one inherits from, as one line
	// <name>/<variant> of the same category. An artifact or machine variant
	// dir that holds ConfigJson or FromFile is a definition.
	FromFile = "from"
	// MachineLimaYaml is the Lima template of a machine whose config.json
	// names none.
	MachineLimaYaml = "lima.yaml"
	// MachineContainerfile is the image definition of a bootc machine whose
	// config.json names none.
	MachineContainerfile = "Containerfile"
	// MachineRootfsDir holds the machine's own files to lay over its root.
	MachineRootfsDir = "rootfs"
	// MachineUnitDir holds the units of a bootc machine in the build context
	// of its image, at unit/<name>/<variant>/. The machine's own tree must not
	// have it.
	MachineUnitDir = unitName
)

// ResourceDir is the resource tree over its layers.
type ResourceDir struct {
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
}

// Open returns a ResourceDir whose lowest layer is builtin, followed by dirs
// in the given order. Each dir must exist and be a directory. The caller
// closes the ResourceDir.
func Open(builtin fs.FS, dirs []string) (*ResourceDir, error) {
	layers := []vroot.Fs[vroot.File]{vroot.FromIoFs(builtinFs{builtin}, builtinName)}
	for _, dir := range dirs {
		l, err := osfs.NewFs(dir)
		if err != nil {
			_ = closeAll(layers)
			return nil, fmt.Errorf("resource dir: %w", err)
		}
		layers = append(layers, vroot.Widen(l))
	}
	return &ResourceDir{layers: layers}, nil
}

func (r *ResourceDir) Close() error { return closeAll(r.layers) }

// Artifact opens the artifact/ dir of every layer that has one.
func (r *ResourceDir) Artifact() (ArtifactDir, error) {
	layers, err := r.open(artifactName)
	return ArtifactDir{newVariantDir(artifactName, layers)}, err
}

// Machine opens the machine/ dir of every layer that has one, and the unit/
// dirs its machines take their units from.
func (r *ResourceDir) Machine() (MachineDir, error) {
	layers, err := r.open(machineName)
	if err != nil {
		return MachineDir{}, err
	}
	units, err := r.Unit()
	if err != nil {
		return MachineDir{}, errors.Join(err, closeAll(layers))
	}
	return MachineDir{d: newVariantDir(machineName, layers), units: units}, nil
}

// Unit opens the unit/ dir of every layer that has one.
func (r *ResourceDir) Unit() (UnitDir, error) {
	layers, err := r.open(unitName)
	d := newVariantDir(unitName, layers)
	d.bare = true
	return UnitDir{d}, err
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

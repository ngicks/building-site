// Package resourcedir expresses the resource tree as typed directories.
//
// A layer is a directory tree with the same structure as the built-in
// resource/ tree. A [ResourceDir] holds the layers, and each category under it
// opens as its own type that holds that category's dir of every layer.
//
//	artifact/<name>/<variant>/            something to build
//	machine/profile/<name>/<variant>/     a machine, made of machine units
//	machine/unit/<name>/<variant>/        files laid over the root of a machine
//	automation/profile/<name>/<variant>/  an automation, made of automation units
//	automation/unit/<name>/<variant>/     one small ansible role
//
// The highest-precedence layer that has a definition as a non-empty dir
// provides it wholesale.
//
// A [Ref] addresses a definition in its category. A definition may inherit from
// another one of its category through [FromFile]: its resolved tree is its own
// dir laid over the resolved tree of the definition it names, file by file.
//
// The profiles combine units by listing them in their [ConfigJson].
package resourcedir

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/ngicks/go-fsys-helper/vroot"
	"github.com/ngicks/go-fsys-helper/vroot/osfs"
)

const (
	artifactCategory          = "artifact"
	machineProfileCategory    = "machine/profile"
	machineUnitCategory       = "machine/unit"
	automationProfileCategory = "automation/profile"
	automationUnitCategory    = "automation/unit"

	// builtinName names the embedded layer in error messages.
	builtinName = "built-in"
)

// Notable files and dirs inside a definition.
const (
	// ConfigJson declares the type of a definition. Every resolved tree has it
	// except that of a machine unit.
	ConfigJson = "config.json"
	// FromFile names the definition another one inherits from, as one line
	// <name>/<variant> of the same category. A dir that holds ConfigJson
	// or FromFile is a definition. Any non-empty dir is a machine unit.
	FromFile = "from"
	// MachineLimaYaml is the Lima template of a machine whose config.json
	// names none.
	MachineLimaYaml = "lima.yaml"
	// MachineContainerfile is the image definition of a bootc machine whose
	// config.json names none.
	MachineContainerfile = "Containerfile"
	// MachineRootfsDir holds the machine's own files to lay over its root.
	MachineRootfsDir = "rootfs"
	// MachineContextUnitDir holds the units of a bootc machine in the build
	// context of its image, at unit/<name>/<variant>/. The machine's own tree
	// must not have it.
	MachineContextUnitDir = "unit"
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
	layers, err := r.open(artifactCategory)
	return ArtifactDir{newVariantDir(artifactCategory, layers)}, err
}

// MachineProfile opens the machine/profile/ dir of every layer that has one,
// and the machine/unit/ dirs the profiles take their units from.
func (r *ResourceDir) MachineProfile() (MachineProfileDir, error) {
	layers, err := r.open(machineProfileCategory)
	if err != nil {
		return MachineProfileDir{}, err
	}
	units, err := r.MachineUnit()
	if err != nil {
		return MachineProfileDir{}, errors.Join(err, closeAll(layers))
	}
	return MachineProfileDir{d: newVariantDir(machineProfileCategory, layers), units: units}, nil
}

// MachineUnit opens the machine/unit/ dir of every layer that has one.
func (r *ResourceDir) MachineUnit() (MachineUnitDir, error) {
	layers, err := r.open(machineUnitCategory)
	d := newVariantDir(machineUnitCategory, layers)
	d.bare = true
	return MachineUnitDir{d}, err
}

// AutomationProfile opens the automation/profile/ dir of every layer that has
// one, and the automation/unit/ dirs the profiles take their units from.
func (r *ResourceDir) AutomationProfile() (AutomationProfileDir, error) {
	layers, err := r.open(automationProfileCategory)
	if err != nil {
		return AutomationProfileDir{}, err
	}
	units, err := r.AutomationUnit()
	if err != nil {
		return AutomationProfileDir{}, errors.Join(err, closeAll(layers))
	}
	return AutomationProfileDir{d: newVariantDir(automationProfileCategory, layers), units: units}, nil
}

// AutomationUnit opens the automation/unit/ dir of every layer that has one.
func (r *ResourceDir) AutomationUnit() (AutomationUnitDir, error) {
	layers, err := r.open(automationUnitCategory)
	return AutomationUnitDir{newVariantDir(automationUnitCategory, layers)}, err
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
		ok, err := isDir(l, category)
		if err != nil {
			return subs, err
		}
		if !ok {
			continue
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

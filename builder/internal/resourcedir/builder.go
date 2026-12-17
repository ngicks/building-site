package resourcedir

import (
	"fmt"
	"io/fs"

	"github.com/ngicks/go-fsys-helper/vroot"
)

// BuilderDir is the builder/ dir over the layers that have it.
type BuilderDir struct {
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
}

// Open returns the builder/ tree of the highest-precedence layer that has it
// as a non-empty directory. The whole builder/ dir is one unit, so files never
// merge across layers. The error wraps fs.ErrNotExist when no layer has it.
//
// The returned Builder is valid until d is closed.
func (d BuilderDir) Open() (Builder, error) {
	l, err := top(d.layers, ".")
	if err != nil {
		return Builder{}, fmt.Errorf("builder: %w", err)
	}
	return Builder{unit{fsys: l, layer: l.Name()}}, nil
}

func (d BuilderDir) Close() error { return closeAll(d.layers) }

// Builder is the resolved builder definition. Its whole tree is the build
// context of [BuilderContainerfile].
type Builder struct {
	u unit
}

// Fs returns the whole builder tree.
func (b Builder) Fs() fs.FS { return b.u.ioFs() }

// Layer names the layer that provides the builder definition.
func (b Builder) Layer() string { return b.u.layer }

// ContainerfileRaw opens [BuilderContainerfile].
func (b Builder) ContainerfileRaw() (RawFile, error) {
	f, err := b.u.open(BuilderContainerfile)
	if err != nil {
		return nil, fmt.Errorf("builder: %s in layer %s: %w", BuilderContainerfile, b.u.layer, err)
	}
	return f, nil
}

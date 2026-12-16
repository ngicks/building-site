package resourcedir

import (
	"fmt"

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
// The returned Unit is valid until d is closed.
func (d BuilderDir) Open() (Unit, error) {
	l, err := top(d.layers, ".")
	if err != nil {
		return Unit{}, fmt.Errorf("builder: %w", err)
	}
	return Unit{Fs: vroot.ToIoFs(l), Layer: l.Name()}, nil
}

func (d BuilderDir) Close() error { return closeAll(d.layers) }

package resourcedir

import (
	"fmt"

	"github.com/ngicks/go-fsys-helper/vroot"
)

// MachineDir is the machine/ dir over the layers that have it.
type MachineDir struct {
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
}

// Open returns the machine/<name> tree of the highest-precedence layer that
// has it as a non-empty directory. Files never merge across layers. The error
// wraps fs.ErrNotExist when no layer has it.
//
// The returned Unit is valid until d is closed.
func (d MachineDir) Open(name string) (Unit, error) {
	if !validUnitName(name) {
		return Unit{}, fmt.Errorf("invalid machine name %q", name)
	}
	l, err := top(d.layers, name)
	if err != nil {
		return Unit{}, fmt.Errorf("machine %s: %w", name, err)
	}
	sub, err := vroot.Sub(l, name)
	if err != nil {
		return Unit{}, fmt.Errorf("machine %s in layer %s: %w", name, l.Name(), err)
	}
	return Unit{Fs: vroot.ToIoFs(sub), Layer: l.Name()}, nil
}

func (d MachineDir) Close() error { return closeAll(d.layers) }

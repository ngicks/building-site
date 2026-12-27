package resourcedir

import "io/fs"

// Notable files of a machine unit. It has no config.json: any non-empty dir is
// a machine unit.
const (
	// MachineUnitFromFile names the machine unit another one inherits from, as one line
	// <name>/<variant>.
	MachineUnitFromFile = fromFileName
)

// MachineUnitDir is the machine/unit/ dir over the layers that have it.
type MachineUnitDir struct {
	d variantDir
}

// Open resolves the unit ref, following its [MachineUnitFromFile] chain. The error wraps
// fs.ErrNotExist when no layer has ref as a non-empty dir.
//
// The returned MachineUnit is valid until d is closed.
func (d MachineUnitDir) Open(ref Ref) (MachineUnit, error) {
	def, err := d.d.open(ref)
	if err != nil {
		return MachineUnit{}, err
	}
	return MachineUnit{def}, nil
}

func (d MachineUnitDir) Close() error { return d.d.close() }

// MachineUnit is the resolved unit machine/unit/<name>/<variant>: a reusable
// file tree laid over the root of the machines that list it. It has no
// [MachineUnitConfigJson].
type MachineUnit struct {
	def definition
}

func (u MachineUnit) Ref() Ref { return u.def.ref }

// Fs returns the resolved unit tree. Its root stands for / of a machine, so
// the [MachineUnitFromFile] of the unit and of its parents is left out.
func (u MachineUnit) Fs() fs.FS { return u.def.ioFs() }

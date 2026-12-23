package resourcedir

import "io/fs"

// UnitDir is the unit/ dir over the layers that have it.
type UnitDir struct {
	d variantDir
}

// Open resolves the unit ref, following its [FromFile] chain. The error wraps
// fs.ErrNotExist when no layer has ref as a non-empty dir.
//
// The returned Unit is valid until d is closed.
func (d UnitDir) Open(ref Ref) (Unit, error) {
	def, err := d.d.open(ref)
	if err != nil {
		return Unit{}, err
	}
	return Unit{def}, nil
}

func (d UnitDir) Close() error { return d.d.close() }

// Unit is the resolved unit unit/<name>/<variant>: a reusable file tree laid
// over the root of the machines that list it. It has no [ConfigJson].
type Unit struct {
	def definition
}

func (u Unit) Ref() Ref { return u.def.ref }

// Fs returns the resolved unit tree. Its root stands for / of a machine, so
// the [FromFile] of the unit and of its parents is left out.
func (u Unit) Fs() fs.FS { return u.def.ioFs() }

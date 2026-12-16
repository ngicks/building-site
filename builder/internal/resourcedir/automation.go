package resourcedir

import "github.com/ngicks/go-fsys-helper/vroot"

// AutomationDir is the automation/ dir over the layers that have it.
type AutomationDir struct {
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
}

func (d AutomationDir) Close() error { return closeAll(d.layers) }

package resourcedir

import "github.com/ngicks/go-fsys-helper/vroot"

// ArtifactDir is the artifact/ dir over the layers that have it.
type ArtifactDir struct {
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
}

func (d ArtifactDir) Close() error { return closeAll(d.layers) }

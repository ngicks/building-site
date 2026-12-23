package resourcedir

import (
	"io/fs"

	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

// ArtifactDir is the artifact/ dir over the layers that have it.
type ArtifactDir struct {
	d variantDir
}

// Open resolves the artifact ref, following its [FromFile] chain. The error
// wraps fs.ErrNotExist when no layer defines ref.
//
// The returned Artifact is valid until d is closed.
func (d ArtifactDir) Open(ref Ref) (Artifact, error) {
	def, err := d.d.open(ref)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{def}, nil
}

// Refs returns the sorted refs of all artifacts over the layers. It does not
// resolve their [FromFile].
func (d ArtifactDir) Refs() ([]Ref, error) { return d.d.refs() }

func (d ArtifactDir) Close() error { return d.d.close() }

// Artifact is the resolved artifact definition artifact/<name>/<variant>.
type Artifact struct {
	def definition
}

func (a Artifact) Ref() Ref { return a.def.ref }

// From returns the ref the artifact's own [FromFile] names, if it has one.
func (a Artifact) From() (Ref, bool) { return a.def.from, a.def.hasFrom }

// Fs returns the resolved artifact tree. [ConfigJson] refers to other files
// in it.
func (a Artifact) Fs() fs.FS { return a.def.ioFs() }

// Layer names the layer that provides the artifact's own dir.
func (a Artifact) Layer() string { return a.def.layer() }

// ConfigJson reads, parses and validates [ConfigJson].
func (a Artifact) ConfigJson() (configjson.Artifact, error) {
	b, err := a.def.read(ConfigJson)
	if err != nil {
		return configjson.Artifact{}, a.def.fileErr(artifactName, ConfigJson, err)
	}
	cfg, err := configjson.ParseArtifact(b)
	if err != nil {
		return configjson.Artifact{}, a.def.fileErr(artifactName, ConfigJson, err)
	}
	return cfg, nil
}

// ConfigJsonRaw opens [ConfigJson] unparsed.
func (a Artifact) ConfigJsonRaw() (RawFile, error) {
	f, err := a.def.open(ConfigJson)
	if err != nil {
		return nil, a.def.fileErr(artifactName, ConfigJson, err)
	}
	return f, nil
}

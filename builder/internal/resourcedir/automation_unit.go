package resourcedir

import (
	"io/fs"
	"sync"

	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

// AutomationUnitDir is the automation/unit/ dir over the layers that have it.
type AutomationUnitDir struct {
	d variantDir
}

// Open resolves the unit ref, following its [FromFile] chain. The error wraps
// fs.ErrNotExist when no layer defines ref.
//
// The returned AutomationUnit is valid until d is closed.
func (d AutomationUnitDir) Open(ref Ref) (AutomationUnit, error) {
	def, err := d.d.open(ref)
	if err != nil {
		return AutomationUnit{}, err
	}
	return AutomationUnit{
		def: def,
		// AutomationProfile.Units needs the config before its caller does.
		// Parsing it once logs its unknown members once.
		config: sync.OnceValues(func() (configjson.AutomationUnit, error) {
			return parseFile(def, ConfigJson, configjson.ParseAutomationUnit)
		}),
	}, nil
}

func (d AutomationUnitDir) Close() error { return d.d.close() }

// AutomationUnit is the resolved unit automation/unit/<name>/<variant>: one
// small piece of automation, such as setting the password of a user.
type AutomationUnit struct {
	def    definition
	config func() (configjson.AutomationUnit, error)
}

func (u AutomationUnit) Ref() Ref { return u.def.ref }

// From returns the ref the unit's own [FromFile] names, if it has one.
func (u AutomationUnit) From() (Ref, bool) { return u.def.from, u.def.hasFrom }

// Fs returns the resolved unit tree. Its root is an ansible role dir, which holds
// [ConfigJson] next to dirs such as tasks/.
func (u AutomationUnit) Fs() fs.FS { return u.def.ioFs() }

// Layer names the layer that provides the unit's own dir.
func (u AutomationUnit) Layer() string { return u.def.layer() }

// ConfigJson returns the parsed and validated [ConfigJson].
func (u AutomationUnit) ConfigJson() (configjson.AutomationUnit, error) { return u.config() }

// ConfigJsonRaw opens [ConfigJson] unparsed.
func (u AutomationUnit) ConfigJsonRaw() (RawFile, error) { return u.def.open(ConfigJson) }

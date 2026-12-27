package resourcedir

import (
	"io/fs"
	"sync"

	"github.com/ngicks/building-site/builder/pkg/resourcedir/configjson"
)

// Notable files of an automation unit.
const (
	// AutomationUnitConfigJson declares the type of an automation unit. Its resolved tree always has
	// it.
	AutomationUnitConfigJson = configJsonName
	// AutomationUnitFromFile names the automation unit another one inherits from, as one line
	// <name>/<variant>.
	AutomationUnitFromFile = fromFileName
)

// AutomationUnitDir is the automation/unit/ dir over the layers that have it.
type AutomationUnitDir struct {
	d variantDir
}

// Open resolves the unit ref, following its [AutomationUnitFromFile] chain. The error wraps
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
			return parseFile(def, AutomationUnitConfigJson, configjson.ParseAutomationUnit)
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

// From returns the ref the unit's own [AutomationUnitFromFile] names, if it has one.
func (u AutomationUnit) From() (Ref, bool) { return u.def.from, u.def.hasFrom }

// Fs returns the resolved unit tree. Its root is an ansible role dir, which holds
// [AutomationUnitConfigJson] next to dirs such as tasks/.
func (u AutomationUnit) Fs() fs.FS { return u.def.ioFs() }

// Layer names the layer that provides the unit's own dir.
func (u AutomationUnit) Layer() string { return u.def.layer() }

// AutomationUnitConfigJson returns the parsed and validated [AutomationUnitConfigJson].
func (u AutomationUnit) ConfigJson() (configjson.AutomationUnit, error) { return u.config() }

// ConfigJsonRaw opens [AutomationUnitConfigJson] unparsed.
func (u AutomationUnit) ConfigJsonRaw() (RawFile, error) { return u.def.open(AutomationUnitConfigJson) }

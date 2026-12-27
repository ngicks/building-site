package resourcedir

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"sync"

	"github.com/ngicks/building-site/builder/pkg/resourcedir/configjson"
)

// Notable files of an automation profile.
const (
	// AutomationProfileConfigJson declares the type of an automation. Its resolved tree always has
	// it.
	AutomationProfileConfigJson = configJsonName
	// AutomationProfileFromFile names the automation profile another one inherits from, as one line
	// <name>/<variant>.
	AutomationProfileFromFile = fromFileName
)

// AutomationProfileDir is the automation/profile/ dir over the layers that have
// it.
type AutomationProfileDir struct {
	d     variantDir
	units AutomationUnitDir
}

// Open resolves the automation ref, following its [AutomationProfileFromFile] chain. The error
// wraps fs.ErrNotExist when no layer defines ref.
//
// The returned AutomationProfile is valid until d is closed.
func (d AutomationProfileDir) Open(ref Ref) (AutomationProfile, error) {
	def, err := d.d.open(ref)
	if err != nil {
		return AutomationProfile{}, err
	}
	return AutomationProfile{
		def:   def,
		units: d.units,
		// Units needs the config too. Parsing it once logs its unknown members
		// once.
		config: sync.OnceValues(func() (configjson.AutomationProfile, error) {
			return parseFile(def, AutomationProfileConfigJson, configjson.ParseAutomationProfile)
		}),
	}, nil
}

func (d AutomationProfileDir) Close() error { return errors.Join(d.d.close(), d.units.Close()) }

// AutomationProfile is the resolved automation definition
// automation/profile/<name>/<variant>: a list of automation units and the vars
// they get.
type AutomationProfile struct {
	def    definition
	units  AutomationUnitDir
	config func() (configjson.AutomationProfile, error)
}

func (p AutomationProfile) Ref() Ref { return p.def.ref }

// From returns the ref the profile's own [AutomationProfileFromFile] names, if it has one.
func (p AutomationProfile) From() (Ref, bool) { return p.def.from, p.def.hasFrom }

// Fs returns the resolved profile tree.
func (p AutomationProfile) Fs() fs.FS { return p.def.ioFs() }

// Layer names the layer that provides the profile's own dir.
func (p AutomationProfile) Layer() string { return p.def.layer() }

// AutomationProfileConfigJson returns the parsed and validated [AutomationProfileConfigJson].
func (p AutomationProfile) ConfigJson() (configjson.AutomationProfile, error) { return p.config() }

// ConfigJsonRaw opens [AutomationProfileConfigJson] unparsed.
func (p AutomationProfile) ConfigJsonRaw() (RawFile, error) {
	return p.def.open(AutomationProfileConfigJson)
}

// AutomationStep is one unit of an [AutomationProfile] with its vars.
type AutomationStep struct {
	Unit AutomationUnit
	// Vars are the values the profile sets.
	Vars map[string]any
	// RuntimeVars are the secret vars of Unit, in the order Unit declares them.
	// Whoever runs the step supplies their values.
	RuntimeVars []configjson.VarDecl
}

// Units resolves the units [AutomationProfileConfigJson] lists, in its order, and checks the vars
// it sets against the ones each unit declares. An error names AutomationProfileConfigJson and the
// layer that provides it.
func (p AutomationProfile) Units() ([]AutomationStep, error) {
	cfg, err := p.ConfigJson()
	if err != nil {
		return nil, err
	}
	var uses []configjson.AutomationUse
	if c, ok := cfg.Value().(configjson.AnsibleProfile); ok {
		uses = c.Units
	}
	steps := make([]AutomationStep, 0, len(uses))
	for i, use := range uses {
		step, err := p.step(use)
		if err != nil {
			return nil, p.def.fileErr(AutomationProfileConfigJson, fmt.Errorf("units[%d]: %w", i, err))
		}
		steps = append(steps, step)
	}
	return steps, nil
}

func (p AutomationProfile) step(use configjson.AutomationUse) (AutomationStep, error) {
	ref, err := ParseRef(use.Unit)
	if err != nil {
		return AutomationStep{}, err
	}
	u, err := p.units.Open(ref)
	if err != nil {
		return AutomationStep{}, err
	}
	cfg, err := u.ConfigJson()
	if err != nil {
		return AutomationStep{}, err
	}
	var decls []configjson.VarDecl
	if c, ok := cfg.Value().(configjson.AnsibleRoleUnit); ok {
		decls = c.Vars
	}
	runtime, err := checkVars(decls, use.Vars)
	if err != nil {
		return AutomationStep{}, fmt.Errorf("automation unit %s: %w", ref, err)
	}
	return AutomationStep{Unit: u, Vars: use.Vars, RuntimeVars: runtime}, nil
}

// checkVars checks set against decls and returns the secret decls. Its errors
// leave out the values, since a var set by mistake may hold a secret.
func checkVars(decls []configjson.VarDecl, set map[string]any) (runtime []configjson.VarDecl, err error) {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(set)) {
		if !slices.ContainsFunc(decls, func(d configjson.VarDecl) bool { return d.Name == name }) {
			errs = append(errs, fmt.Errorf("var %q is not declared by the unit", name))
		}
	}
	for _, d := range decls {
		_, isSet := set[d.Name]
		switch {
		case d.Secret && isSet:
			errs = append(errs, fmt.Errorf("var %q is secret and must not be set in a profile", d.Name))
		case d.Secret:
			runtime = append(runtime, d)
		case d.Required && !isSet:
			errs = append(errs, fmt.Errorf("var %q is required", d.Name))
		}
	}
	return runtime, errors.Join(errs...)
}

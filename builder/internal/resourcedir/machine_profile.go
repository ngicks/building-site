package resourcedir

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"go.yaml.in/yaml/v4"

	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

// MachineProfileDir is the machine/profile/ dir over the layers that have it.
type MachineProfileDir struct {
	d     variantDir
	units MachineUnitDir
}

// Open resolves the machine ref, following its [FromFile] chain. The error
// wraps fs.ErrNotExist when no layer defines ref.
//
// The returned MachineProfile is valid until d is closed.
func (d MachineProfileDir) Open(ref Ref) (MachineProfile, error) {
	def, err := d.d.open(ref)
	if err != nil {
		return MachineProfile{}, err
	}
	return MachineProfile{
		def:   def,
		units: d.units,
		// Most methods need the config. Parsing it once logs its unknown members
		// once.
		config: sync.OnceValues(func() (configjson.Machine, error) {
			return parseFile(def, ConfigJson, configjson.ParseMachine)
		}),
	}, nil
}

func (d MachineProfileDir) Close() error { return errors.Join(d.d.close(), d.units.Close()) }

// MachineProfile is the resolved machine definition
// machine/profile/<name>/<variant>.
type MachineProfile struct {
	def    definition
	units  MachineUnitDir
	config func() (configjson.Machine, error)
}

func (m MachineProfile) Ref() Ref { return m.def.ref }

// From returns the ref the machine's own [FromFile] names, if it has one.
func (m MachineProfile) From() (Ref, bool) { return m.def.from, m.def.hasFrom }

// Fs returns the resolved machine tree. Its Lima template may refer to other
// files in it.
func (m MachineProfile) Fs() fs.FS { return m.def.ioFs() }

// Layer names the layer that provides the machine's own dir.
func (m MachineProfile) Layer() string { return m.def.layer() }

// ConfigJson returns the parsed and validated [ConfigJson].
func (m MachineProfile) ConfigJson() (configjson.Machine, error) { return m.config() }

// ConfigJsonRaw opens [ConfigJson] unparsed.
func (m MachineProfile) ConfigJsonRaw() (RawFile, error) { return m.def.open(ConfigJson) }

// Units resolves the units [ConfigJson] lists, in its order. An error names
// ConfigJson and the layer that provides it.
func (m MachineProfile) Units() ([]MachineUnit, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return nil, err
	}
	_, names := cfg.ProfileAndUnits()
	units := make([]MachineUnit, 0, len(names))
	for _, name := range names {
		ref, err := ParseRef(name)
		if err != nil {
			return nil, m.def.fileErr(ConfigJson, fmt.Errorf("units: %w", err))
		}
		u, err := m.units.Open(ref)
		if err != nil {
			return nil, m.def.fileErr(ConfigJson, err)
		}
		units = append(units, u)
	}
	return units, nil
}

// Rootfs returns the tree of [MachineRootfsDir]. ok is false when the machine
// has none.
func (m MachineProfile) Rootfs() (rootfs fs.FS, ok bool, err error) {
	info, err := m.def.fsys.Stat(MachineRootfsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err == nil && !info.IsDir() {
		err = errors.New("not a directory")
	}
	if err != nil {
		return nil, false, m.def.fileErr(MachineRootfsDir, err)
	}
	rootfs, err = fs.Sub(m.Fs(), MachineRootfsDir)
	return rootfs, err == nil, err
}

// Containerfile returns the path of the image definition in the resolved tree:
// the one [ConfigJson] names, or [MachineContainerfile] when it names none. Only
// a bootc machine has one.
func (m MachineProfile) Containerfile() (string, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return "", err
	}
	bootc, ok := cfg.Value().(configjson.BootcMachine)
	if !ok {
		return "", m.def.fileErr(ConfigJson, fmt.Errorf("type is not bootc but %T", cfg.Value()))
	}
	return cmp.Or(bootc.Containerfile, MachineContainerfile), nil
}

// ContainerfileRaw opens the image definition [MachineProfile.Containerfile] names.
func (m MachineProfile) ContainerfileRaw() (RawFile, error) {
	name, err := m.Containerfile()
	if err != nil {
		return nil, err
	}
	return m.def.open(name)
}

// LimaProfile returns the path of the Lima template in the resolved tree: the
// profile [ConfigJson] names, or [MachineLimaYaml] when it names none.
func (m MachineProfile) LimaProfile() (string, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return "", err
	}
	profile, _ := cfg.ProfileAndUnits()
	return cmp.Or(profile, MachineLimaYaml), nil
}

// LimaYaml reads and parses the Lima template [MachineProfile.LimaProfile] names.
func (m MachineProfile) LimaYaml() (LimaYaml, error) {
	name, err := m.LimaProfile()
	if err != nil {
		return LimaYaml{}, err
	}
	return parseFile(m.def, name, func(b []byte) (y LimaYaml, err error) {
		err = yaml.Unmarshal(b, &y)
		return y, err
	})
}

// LimaYamlRaw opens the Lima template [MachineProfile.LimaProfile] names unparsed.
func (m MachineProfile) LimaYamlRaw() (RawFile, error) {
	name, err := m.LimaProfile()
	if err != nil {
		return nil, err
	}
	return m.def.open(name)
}

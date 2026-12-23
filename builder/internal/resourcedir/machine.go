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

// MachineDir is the machine/ dir over the layers that have it.
type MachineDir struct {
	d     variantDir
	units UnitDir
}

// Open resolves the machine ref, following its [FromFile] chain. The error
// wraps fs.ErrNotExist when no layer defines ref.
//
// The returned Machine is valid until d is closed.
func (d MachineDir) Open(ref Ref) (Machine, error) {
	def, err := d.d.open(ref)
	if err != nil {
		return Machine{}, err
	}
	m := Machine{def: def, units: d.units}
	// Most methods need the config. Parsing it once logs its unknown members
	// once.
	m.config = sync.OnceValues(m.parseConfig)
	return m, nil
}

func (d MachineDir) Close() error { return errors.Join(d.d.close(), d.units.Close()) }

// Machine is the resolved machine definition machine/<name>/<variant>.
type Machine struct {
	def    definition
	units  UnitDir
	config func() (configjson.Machine, error)
}

func (m Machine) Ref() Ref { return m.def.ref }

// From returns the ref the machine's own [FromFile] names, if it has one.
func (m Machine) From() (Ref, bool) { return m.def.from, m.def.hasFrom }

// Fs returns the resolved machine tree. Its Lima template may refer to other
// files in it.
func (m Machine) Fs() fs.FS { return m.def.ioFs() }

// Layer names the layer that provides the machine's own dir.
func (m Machine) Layer() string { return m.def.layer() }

// ConfigJson returns the parsed and validated [ConfigJson].
func (m Machine) ConfigJson() (configjson.Machine, error) { return m.config() }

func (m Machine) parseConfig() (configjson.Machine, error) {
	b, err := m.def.read(ConfigJson)
	if err != nil {
		return configjson.Machine{}, m.def.fileErr(machineName, ConfigJson, err)
	}
	cfg, err := configjson.ParseMachine(b)
	if err != nil {
		return configjson.Machine{}, m.def.fileErr(machineName, ConfigJson, err)
	}
	return cfg, nil
}

// ConfigJsonRaw opens [ConfigJson] unparsed.
func (m Machine) ConfigJsonRaw() (RawFile, error) {
	f, err := m.def.open(ConfigJson)
	if err != nil {
		return nil, m.def.fileErr(machineName, ConfigJson, err)
	}
	return f, nil
}

// Units resolves the units [ConfigJson] lists, in its order. An error names
// ConfigJson and the layer that provides it.
func (m Machine) Units() ([]Unit, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return nil, err
	}
	var names []string
	switch c := cfg.Value().(type) {
	case configjson.LimaMachine:
		names = c.Units
	case configjson.BootcMachine:
		names = c.Units
	}
	units := make([]Unit, 0, len(names))
	for _, name := range names {
		ref, err := ParseRef(name)
		if err != nil {
			return nil, m.def.fileErr(machineName, ConfigJson, fmt.Errorf("units: %w", err))
		}
		u, err := m.units.Open(ref)
		if err != nil {
			return nil, m.def.fileErr(machineName, ConfigJson, err)
		}
		units = append(units, u)
	}
	return units, nil
}

// Rootfs returns the tree of [MachineRootfsDir]. ok is false when the machine
// has none.
func (m Machine) Rootfs() (rootfs fs.FS, ok bool, err error) {
	info, err := m.def.fsys.Stat(MachineRootfsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err == nil && !info.IsDir() {
		err = errors.New("not a directory")
	}
	if err != nil {
		return nil, false, m.def.fileErr(machineName, MachineRootfsDir, err)
	}
	rootfs, err = fs.Sub(m.Fs(), MachineRootfsDir)
	return rootfs, err == nil, err
}

// Containerfile returns the path of the image definition in the resolved tree:
// the one [ConfigJson] names, or [MachineContainerfile] when it names none. Only
// a bootc machine has one.
func (m Machine) Containerfile() (string, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return "", err
	}
	bootc, ok := cfg.Value().(configjson.BootcMachine)
	if !ok {
		return "", m.def.fileErr(machineName, ConfigJson, fmt.Errorf("type is not bootc but %T", cfg.Value()))
	}
	return cmp.Or(bootc.Containerfile, MachineContainerfile), nil
}

// ContainerfileRaw opens the image definition [Machine.Containerfile] names.
func (m Machine) ContainerfileRaw() (RawFile, error) {
	name, err := m.Containerfile()
	if err != nil {
		return nil, err
	}
	f, err := m.def.open(name)
	if err != nil {
		return nil, m.def.fileErr(machineName, name, err)
	}
	return f, nil
}

// LimaProfile returns the path of the Lima template in the resolved tree: the
// profile [ConfigJson] names, or [MachineLimaYaml] when it names none.
func (m Machine) LimaProfile() (string, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return "", err
	}
	var profile string
	switch c := cfg.Value().(type) {
	case configjson.LimaMachine:
		profile = c.Profile
	case configjson.BootcMachine:
		profile = c.Profile
	}
	return cmp.Or(profile, MachineLimaYaml), nil
}

// LimaYaml reads and parses the Lima template [Machine.LimaProfile] names.
func (m Machine) LimaYaml() (LimaYaml, error) {
	name, err := m.LimaProfile()
	if err != nil {
		return LimaYaml{}, err
	}
	b, err := m.def.read(name)
	if err != nil {
		return LimaYaml{}, m.def.fileErr(machineName, name, err)
	}
	var y LimaYaml
	if err := yaml.Unmarshal(b, &y); err != nil {
		return LimaYaml{}, m.def.fileErr(machineName, name, err)
	}
	return y, nil
}

// LimaYamlRaw opens the Lima template [Machine.LimaProfile] names unparsed.
func (m Machine) LimaYamlRaw() (RawFile, error) {
	name, err := m.LimaProfile()
	if err != nil {
		return nil, err
	}
	f, err := m.def.open(name)
	if err != nil {
		return nil, m.def.fileErr(machineName, name, err)
	}
	return f, nil
}

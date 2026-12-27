package resourcedir

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"go.yaml.in/yaml/v4"

	"github.com/ngicks/building-site/builder/pkg/resourcedir/configjson"
)

// Notable files and dirs of a machine profile.
const (
	// MachineProfileConfigJson declares the type of a machine. Its resolved tree always has
	// it.
	MachineProfileConfigJson = configJsonName
	// MachineProfileFromFile names the machine profile another one inherits from, as one line
	// <name>/<variant>.
	MachineProfileFromFile = fromFileName
	// MachineProfileLimaYaml is the Lima template of a machine whose
	// config.json names none.
	MachineProfileLimaYaml = "lima.yaml"
	// MachineProfileContainerfile is the image definition of a bootc machine
	// whose config.json names none.
	MachineProfileContainerfile = "Containerfile"
	// MachineProfileRootfsDir holds the machine's own files to lay over its
	// root.
	MachineProfileRootfsDir = "rootfs"
	// MachineProfileContextUnitDir holds the units of a bootc machine in the
	// build context of its image, at unit/<name>/<variant>/. The machine's own
	// tree must not have it.
	MachineProfileContextUnitDir = "unit"
)

// MachineProfileDir is the machine/profile/ dir over the layers that have it.
type MachineProfileDir struct {
	d     variantDir
	units MachineUnitDir
}

// Open resolves the machine ref, following its [MachineProfileFromFile] chain. The error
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
			return parseFile(def, MachineProfileConfigJson, configjson.ParseMachine)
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

// From returns the ref the machine's own [MachineProfileFromFile] names, if it has one.
func (m MachineProfile) From() (Ref, bool) { return m.def.from, m.def.hasFrom }

// Fs returns the resolved machine tree. Its Lima template may refer to other
// files in it.
func (m MachineProfile) Fs() fs.FS { return m.def.ioFs() }

// Layer names the layer that provides the machine's own dir.
func (m MachineProfile) Layer() string { return m.def.layer() }

// MachineProfileConfigJson returns the parsed and validated [MachineProfileConfigJson].
func (m MachineProfile) ConfigJson() (configjson.Machine, error) { return m.config() }

// ConfigJsonRaw opens [MachineProfileConfigJson] unparsed.
func (m MachineProfile) ConfigJsonRaw() (RawFile, error) { return m.def.open(MachineProfileConfigJson) }

// Units resolves the units [MachineProfileConfigJson] lists, in its order. An error names
// MachineProfileConfigJson and the layer that provides it.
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
			return nil, m.def.fileErr(MachineProfileConfigJson, fmt.Errorf("units: %w", err))
		}
		u, err := m.units.Open(ref)
		if err != nil {
			return nil, m.def.fileErr(MachineProfileConfigJson, err)
		}
		units = append(units, u)
	}
	return units, nil
}

// Rootfs returns the tree of [MachineProfileRootfsDir]. ok is false when the machine
// has none.
func (m MachineProfile) Rootfs() (rootfs fs.FS, ok bool, err error) {
	info, err := m.def.fsys.Stat(MachineProfileRootfsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err == nil && !info.IsDir() {
		err = errors.New("not a directory")
	}
	if err != nil {
		return nil, false, m.def.fileErr(MachineProfileRootfsDir, err)
	}
	rootfs, err = fs.Sub(m.Fs(), MachineProfileRootfsDir)
	return rootfs, err == nil, err
}

// Containerfile returns the path of the image definition in the resolved tree:
// the one [MachineProfileConfigJson] names, or [MachineProfileContainerfile] when it names none. Only
// a bootc machine has one.
func (m MachineProfile) Containerfile() (string, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return "", err
	}
	bootc, ok := cfg.Value().(configjson.BootcMachine)
	if !ok {
		return "", m.def.fileErr(MachineProfileConfigJson, fmt.Errorf("type is not bootc but %T", cfg.Value()))
	}
	return cmp.Or(bootc.Containerfile, MachineProfileContainerfile), nil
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
// profile [MachineProfileConfigJson] names, or [MachineProfileLimaYaml] when it names none.
func (m MachineProfile) LimaProfile() (string, error) {
	cfg, err := m.ConfigJson()
	if err != nil {
		return "", err
	}
	profile, _ := cfg.ProfileAndUnits()
	return cmp.Or(profile, MachineProfileLimaYaml), nil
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

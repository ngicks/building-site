package limactl

import (
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

// Overrides holds the host-specific values Create layers over a profile.
type Overrides struct {
	Arch   string // Lima arch name: x86_64 or aarch64
	Cpus   int
	Memory string // Lima size string, e.g. "4096MiB"
	Mounts []Mount
	// Images come before the profile's images. Lima boots the first image
	// that matches the arch, so these win.
	Images          []Image
	AdditionalDisks []AdditionalDisk
}

type Mount struct {
	Location   string `yaml:"location"`
	MountPoint string `yaml:"mountPoint"`
	Writable   bool   `yaml:"writable"`
}

type Image struct {
	Location string `yaml:"location"`
	Arch     string `yaml:"arch"`
}

type wrapperConfig struct {
	Base            []string         `yaml:"base"`
	Arch            string           `yaml:"arch,omitempty"`
	Cpus            int              `yaml:"cpus,omitempty"`
	Memory          string           `yaml:"memory,omitempty"`
	Mounts          []Mount          `yaml:"mounts,omitempty"`
	Images          []Image          `yaml:"images,omitempty"`
	AdditionalDisks []AdditionalDisk `yaml:"additionalDisks,omitempty"`
}

func wrapperYaml(profilePath string, ov Overrides) ([]byte, error) {
	abs, err := filepath.Abs(profilePath)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(wrapperConfig{
		Base:            []string{abs},
		Arch:            ov.Arch,
		Cpus:            ov.Cpus,
		Memory:          ov.Memory,
		Mounts:          ov.Mounts,
		Images:          ov.Images,
		AdditionalDisks: ov.AdditionalDisks,
	})
}

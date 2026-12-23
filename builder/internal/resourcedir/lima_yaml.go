package resourcedir

import "go.yaml.in/yaml/v4"

// LimaYaml models the keys of a Lima template that this code base reads or
// injects. Every other key lands in Unknown, so no valid template is rejected.
//
// It describes the file alone. Values inherited through Base are not resolved.
type LimaYaml struct {
	MinimumLimaVersion string               `yaml:"minimumLimaVersion,omitempty"`
	Base               LimaBase             `yaml:"base,omitempty"`
	VmType             string               `yaml:"vmType,omitempty"`
	Arch               string               `yaml:"arch,omitempty"`
	Cpus               *int                 `yaml:"cpus,omitempty"`
	Memory             string               `yaml:"memory,omitempty"`
	Disk               string               `yaml:"disk,omitempty"`
	Images             []LimaImage          `yaml:"images,omitempty"`
	Mounts             []LimaMount          `yaml:"mounts,omitempty"`
	AdditionalDisks    []LimaAdditionalDisk `yaml:"additionalDisks,omitempty"`
	Containerd         *LimaContainerd      `yaml:"containerd,omitempty"`
	Provision          []LimaProvision      `yaml:"provision,omitempty"`

	Unknown map[string]any `yaml:",inline"`
}

// LimaBase is the list of templates a Lima template inherits from. Lima
// accepts a single entry in place of the list.
type LimaBase []LimaBaseLocator

func (b *LimaBase) UnmarshalYAML(node *yaml.Node) error {
	entries := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		entries = node.Content
	}
	out := make(LimaBase, len(entries))
	for i, e := range entries {
		// Decoding each entry here instead of the whole sequence keeps
		// LimaBaseLocator's UnmarshalYAML in effect: Node.Decode does not
		// promise to call nested Unmarshalers.
		if err := out[i].UnmarshalYAML(e); err != nil {
			return err
		}
	}
	*b = out
	return nil
}

// LimaBaseLocator is one base template. Lima accepts a plain string as its
// Url.
type LimaBaseLocator struct {
	Url    string `yaml:"url"`
	Digest string `yaml:"digest,omitempty"`

	Unknown map[string]any `yaml:",inline"`
}

func (l *LimaBaseLocator) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*l = LimaBaseLocator{Url: node.Value}
		return nil
	}
	type plain LimaBaseLocator
	return node.Decode((*plain)(l))
}

type LimaImage struct {
	Location string `yaml:"location"`
	Arch     string `yaml:"arch,omitempty"`
	Digest   string `yaml:"digest,omitempty"`

	Unknown map[string]any `yaml:",inline"`
}

type LimaMount struct {
	Location   string `yaml:"location"`
	MountPoint string `yaml:"mountPoint,omitempty"`
	Writable   *bool  `yaml:"writable,omitempty"`

	Unknown map[string]any `yaml:",inline"`
}

// LimaAdditionalDisk attaches a Lima disk. Lima accepts a plain string as its
// Name.
type LimaAdditionalDisk struct {
	Name       string `yaml:"name"`
	Format     *bool  `yaml:"format,omitempty"`
	FsType     string `yaml:"fsType,omitempty"`
	MountPoint string `yaml:"mountPoint,omitempty"`

	Unknown map[string]any `yaml:",inline"`
}

func (d *LimaAdditionalDisk) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*d = LimaAdditionalDisk{Name: node.Value}
		return nil
	}
	type plain LimaAdditionalDisk
	return node.Decode((*plain)(d))
}

type LimaContainerd struct {
	System *bool `yaml:"system,omitempty"`
	User   *bool `yaml:"user,omitempty"`

	Unknown map[string]any `yaml:",inline"`
}

type LimaProvision struct {
	Mode   string `yaml:"mode,omitempty"`
	Script string `yaml:"script,omitempty"`

	Unknown map[string]any `yaml:",inline"`
}

package limactl

import "context"

// AdditionalDisk attaches the Lima disk Name, made by DiskCreate, to the
// instance.
type AdditionalDisk struct {
	Name string `yaml:"name"`
	// Format makes the guest create FsType on the disk when it has no file
	// system yet. An existing file system is kept.
	Format     bool   `yaml:"format"`
	FsType     string `yaml:"fsType,omitempty"`
	MountPoint string `yaml:"mountPoint,omitempty"`
}

// DiskExists reports whether the Lima disk name exists.
func (l *Cli) DiskExists(ctx context.Context, name string) (bool, error) {
	out, err := l.output(ctx, "disk", "list", "--json")
	if err != nil {
		return false, err
	}
	return findDisk(out, name)
}

// DiskCreate creates the Lima disk name with the Lima size string size. The
// disk lives outside every instance dir and survives instance deletion.
func (l *Cli) DiskCreate(ctx context.Context, name, size string) error {
	return l.run(ctx, "disk", "create", name, "--size="+size)
}

type diskRecord struct {
	Name string `json:"name"`
}

func (r diskRecord) name() string { return r.Name }

// findDisk scans `limactl disk list --json` output.
func findDisk(out []byte, name string) (bool, error) {
	_, ok, err := findRecord[diskRecord](out, name, "limactl disk list")
	return ok, err
}

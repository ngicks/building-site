package buildingsite

import (
	"io/fs"
	"testing"
)

func TestResource(t *testing.T) {
	want := []string{
		"artifact/podman-static/v6.1.2/config.json",
		"artifact/podman-static/v6.1.2/lima.yaml",
		"artifact/podman-static/v6.1.2/build.sh",
		"machine/scaffold/default/config.json",
		"machine/scaffold/default/lima.yaml",
		"machine/builder/default/config.json",
		"machine/builder/default/lima.yaml",
		"machine/builder/default/Containerfile",
		"machine/builder/default/rootfs/usr/lib/bootc/kargs.d/10-builder-vm-console.toml",
		"automation/.gitkeep",
	}
	for _, name := range want {
		if _, err := fs.Stat(Resource(), name); err != nil {
			t.Errorf("embedded resource is missing %s: %v", name, err)
		}
	}
}

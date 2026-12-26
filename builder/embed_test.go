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
		"machine/profile/scaffold/default/config.json",
		"machine/profile/scaffold/default/lima.yaml",
		"machine/profile/builder/default/config.json",
		"machine/profile/builder/default/lima.yaml",
		"machine/profile/builder/default/Containerfile",
		"machine/profile/builder/default/rootfs/usr/lib/bootc/kargs.d/10-builder-vm-console.toml",
		"automation/.gitkeep",
	}
	for _, name := range want {
		if _, err := fs.Stat(Resource(), name); err != nil {
			t.Errorf("embedded resource is missing %s: %v", name, err)
		}
	}
}

package buildingsite

import (
	"io/fs"
	"testing"
)

func TestResource(t *testing.T) {
	want := []string{
		"artifact/podman-static/config.json",
		"artifact/podman-static/lima.yaml",
		"artifact/podman-static/build.sh",
		"builder/Containerfile",
		"machine/scaffold/lima.yaml",
		"machine/builder/lima.yaml",
		"automation/.gitkeep",
	}
	for _, name := range want {
		if _, err := fs.Stat(Resource(), name); err != nil {
			t.Errorf("embedded resource is missing %s: %v", name, err)
		}
	}
}

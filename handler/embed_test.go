package handler

import (
	"io/fs"
	"testing"
)

func TestResource(t *testing.T) {
	for _, name := range []string{
		"kind/podman-static/kind.yaml",
		"kind/podman-static/overlay/etc/containers/storage.conf.tmpl",
		"kind/podman-static/overlay/etc/containers/__additional_podman-in-podman/storage.conf",
		"kind/podman-static/overlay/usr/local/lib/systemd/user/podman.service.d/10-path-env.conf",
	} {
		if _, err := fs.Stat(Resource(), name); err != nil {
			t.Errorf("embedded resource is missing %s: %v", name, err)
		}
	}
}

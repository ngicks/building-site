package buildingsite

import (
	"bytes"
	"io/fs"
	"os"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/ngicks/building-site/builder/internal/resourcetar"
)

func TestResourceTarIsCurrent(t *testing.T) {
	var want bytes.Buffer
	if err := resourcetar.Pack(&want, os.DirFS("resource")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(resourceTar, want.Bytes()) {
		t.Error("resource.tar differs from resource/: run `just generate` at the repository root and commit resource.tar")
	}
}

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
	if err := fstest.TestFS(Resource(), want...); err != nil {
		t.Error(err)
	}
}

func TestResourceModes(t *testing.T) {
	executables := []string{"artifact/podman-static/v6.1.2/build.sh"}
	err := fs.WalkDir(Resource(), ".", func(name string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := fs.Lstat(Resource(), name)
		if err != nil {
			return err
		}
		want := fs.FileMode(0o644)
		switch {
		case info.IsDir():
			want = fs.ModeDir | 0o755
		case slices.Contains(executables, name):
			want = 0o755
		}
		if info.Mode() != want {
			t.Errorf("%s has mode %v, want %v", name, info.Mode(), want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

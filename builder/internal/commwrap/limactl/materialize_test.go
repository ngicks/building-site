package limactl

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/ngicks/building-site/builder/internal/resourcedir"
)

// treeOf returns the regular files of fsys by path with their content.
func treeOf(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		files[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestMaterializeKeepsReadOnlySourcesWritable(t *testing.T) {
	src := fstest.MapFS{
		"lima.yaml":     {Data: []byte("base: ./sub/base.yaml\n"), Mode: 0o444},
		"sub":           {Mode: fs.ModeDir | 0o555},
		"sub/base.yaml": {Data: []byte("vmType: qemu\n"), Mode: 0o444},
		"sub/run.sh":    {Data: []byte("#!/bin/sh\n"), Mode: 0o555},
	}
	dir := filepath.Join(t.TempDir(), "profile")

	if err := materialize(dir, src); err != nil {
		t.Fatal(err)
	}
	if got, want := treeOf(t, os.DirFS(dir)), treeOf(t, src); !maps.Equal(got, want) {
		t.Errorf("copy = %v, want %v", got, want)
	}
	for name, want := range map[string]fs.FileMode{
		".":             0o755,
		"sub":           0o755,
		"lima.yaml":     0o644,
		"sub/run.sh":    0o755,
		"sub/base.yaml": 0o644,
	} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s: mode = %v, want %v", name, got, want)
		}
	}
	// A non-root caller must be able to remove the copy.
	if err := os.RemoveAll(dir); err != nil {
		t.Error(err)
	}
}

func TestMaterializeCopiesResolvedTree(t *testing.T) {
	rd, err := resourcedir.Open(fstest.MapFS{
		"machine/profile/m/base/config.json":  {Data: []byte(`{"type":"lima"}`)},
		"machine/profile/m/base/lima.yaml":    {Data: []byte("base: ./common.yaml\n")},
		"machine/profile/m/base/common.yaml":  {Data: []byte("vmType: qemu\n")},
		"machine/profile/m/child/from":        {Data: []byte("m/base\n")},
		"machine/profile/m/child/common.yaml": {Data: []byte("vmType: vz\n")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rd.Close() })
	machines, err := rd.MachineProfile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machines.Close() })
	m, err := machines.Open(resourcedir.Ref{Name: "m", Variant: "child"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "profile")

	if err := materialize(dir, m.Fs()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"config.json": `{"type":"lima"}`,
		"lima.yaml":   "base: ./common.yaml\n",
		"common.yaml": "vmType: vz\n",
		"from":        "m/base\n",
	}
	if got := treeOf(t, os.DirFS(dir)); !maps.Equal(got, want) {
		t.Errorf("copy = %v, want %v", got, want)
	}
	if got := treeOf(t, m.Fs()); !maps.Equal(got, want) {
		t.Errorf("resolved tree = %v, want %v", got, want)
	}
}

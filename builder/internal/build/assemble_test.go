package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBuild_minimalAssemble(t *testing.T) {
	config := strings.NewReplacer(
		`"prune": ["etc/containers/storage.conf.d", "etc/containers/containers.conf.d"],`, ``,
		`"overlay": "overlay",`, ``,
		`"from": "build/asset/podman-linux-{{ .Arch }}",`, `"from": "build/asset/podman-linux-{{ .Arch }}"`,
		`"versionFile": "tag"`, ``,
	).Replace(testConfig)
	base := t.TempDir()
	vm := newFakeVm()
	var checkouts []checkoutCall
	outputs, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:     testDef(t, artifactFS(config)),
		BaseDir: base,
		Archs:   []string{"amd64"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := readArtifact(t, outputs[0])
	if _, ok := got["tag"]; ok {
		t.Error("tag stamped without versionFile")
	}
	if got["etc/containers/storage.conf"] != "upstream storage" {
		t.Error("overlay applied without assemble.overlay")
	}
	if _, ok := got["etc/containers/storage.conf.d/00-podman-static.conf"]; !ok {
		t.Error("drop-in pruned without assemble.prune")
	}
}

func TestCopyOver_preservesExecBitAndReplacesSymlink(t *testing.T) {
	dst := t.TempDir()
	if err := os.WriteFile(filepath.Join(dst, "target"), []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(dst, "link")); err != nil {
		t.Fatal(err)
	}
	src := fstest.MapFS{
		"link":        {Data: []byte("replaced")},
		"bin/tool.sh": {Data: []byte("#!/bin/sh"), Mode: 0o755},
	}
	if err := copyOver(t.Context(), src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "target")); string(b) != "untouched" {
		t.Errorf("symlink target was written through: %q", b)
	}
	if info, err := os.Lstat(filepath.Join(dst, "link")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("link not replaced by a regular file: %v, %v", info, err)
	}
	if info, err := os.Stat(filepath.Join(dst, "bin/tool.sh")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("tool.sh mode = %v, %v; want 0755", info, err)
	}
}

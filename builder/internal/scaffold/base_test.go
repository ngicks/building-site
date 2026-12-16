package scaffold

import (
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/building-site/builder/internal/artifact"
)

func ensureOpt(dir string, builder fstest.MapFS) EnsureOption {
	return EnsureOption{
		Arch:    artifact.Amd64,
		Machine: Source{Fs: machineFs(), Layer: "test"},
		Builder: Source{Fs: builder, Layer: "test"},
		Dir:     dir,
	}
}

func testBuilder(containerfile string) fstest.MapFS {
	return fstest.MapFS{Containerfile: &fstest.MapFile{Data: []byte(containerfile)}}
}

func ensure(t *testing.T, opt EnsureOption) (Result, *fakeVm) {
	t.Helper()
	vm := &fakeVm{disk: "/lima/disk"}
	res, err := newTestScaffolder(vm, &fakeImg{}).Ensure(t.Context(), opt)
	if err != nil {
		t.Fatal(err)
	}
	return res, vm
}

func TestEnsureWritesBaseAndMeta(t *testing.T) {
	dir := t.TempDir()
	opt := ensureOpt(dir, testBuilder("FROM a\n"))

	res, vm := ensure(t, opt)
	if res.Skipped || res.Path != filepath.Join(dir, BaseFile) {
		t.Errorf("result = %+v", res)
	}
	if len(vm.calls) == 0 {
		t.Error("no VM work")
	}
	if b, err := os.ReadFile(res.Path); err != nil || string(b) != "qcow2 of /lima/disk" {
		t.Errorf("base = %q, %v", b, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, MetaFile))
	if err != nil {
		t.Fatal(err)
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	hash, err := InputHash(opt.Machine.Fs, opt.Builder.Fs)
	if err != nil {
		t.Fatal(err)
	}
	if m.Arch != artifact.Amd64 || m.InputHash != hash || m.CreatedAt.IsZero() {
		t.Errorf("meta = %+v", m)
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{MetaFile, BaseFile}; !slices.Equal(names, want) {
		t.Errorf("dir holds %v, want %v", names, want)
	}
}

func TestEnsureSkipsWhenCurrent(t *testing.T) {
	dir := t.TempDir()
	opt := ensureOpt(dir, testBuilder("FROM a\n"))
	ensure(t, opt)

	res, vm := ensure(t, opt)
	if !res.Skipped {
		t.Error("not skipped")
	}
	if len(vm.calls) != 0 {
		t.Errorf("VM work on a current base: %v", vm.calls)
	}
}

func TestEnsureRedoes(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, dir string, opt *EnsureOption){
		"builder changed": func(t *testing.T, dir string, opt *EnsureOption) {
			opt.Builder.Fs = testBuilder("FROM b\n")
		},
		"builder file added": func(t *testing.T, dir string, opt *EnsureOption) {
			b := testBuilder("FROM a\n")
			b["extra"] = &fstest.MapFile{}
			opt.Builder.Fs = b
		},
		"machine changed": func(t *testing.T, dir string, opt *EnsureOption) {
			opt.Machine.Fs = fstest.MapFS{MachineProfile: &fstest.MapFile{Data: []byte("disk: 30GiB\n")}}
		},
		"recreate": func(t *testing.T, dir string, opt *EnsureOption) {
			opt.Recreate = true
		},
		"base missing": func(t *testing.T, dir string, opt *EnsureOption) {
			if err := os.Remove(filepath.Join(dir, BaseFile)); err != nil {
				t.Fatal(err)
			}
		},
		"meta missing": func(t *testing.T, dir string, opt *EnsureOption) {
			if err := os.Remove(filepath.Join(dir, MetaFile)); err != nil {
				t.Fatal(err)
			}
		},
		"meta corrupt": func(t *testing.T, dir string, opt *EnsureOption) {
			if err := os.WriteFile(filepath.Join(dir, MetaFile), []byte("{"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			opt := ensureOpt(dir, testBuilder("FROM a\n"))
			ensure(t, opt)
			if err := os.WriteFile(filepath.Join(dir, BaseFile), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			change(t, dir, &opt)

			res, vm := ensure(t, opt)
			if res.Skipped || len(vm.calls) == 0 {
				t.Fatalf("skipped: %+v", res)
			}
			if b, _ := os.ReadFile(res.Path); string(b) == "old" {
				t.Error("old base was not replaced")
			}
		})
	}
}

func TestEnsureFailureLeavesNoCurrentBase(t *testing.T) {
	dir := t.TempDir()
	opt := ensureOpt(dir, testBuilder("FROM a\n"))
	ensure(t, opt)
	opt.Recreate = true

	vm := &fakeVm{disk: "/d"}
	img := &fakeImg{err: os.ErrPermission}
	if _, err := newTestScaffolder(vm, img).Ensure(t.Context(), opt); err == nil {
		t.Fatal("Ensure succeeded")
	}
	if _, err := os.Stat(filepath.Join(dir, MetaFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("meta survived a failed recreate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, BaseFile+".tmp")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("temp base survived: %v", err)
	}

	opt.Recreate = false
	if res, _ := ensure(t, opt); res.Skipped {
		t.Error("skipped after a failed recreate")
	}
}

func TestEnsureRejectsIncompleteDefinitions(t *testing.T) {
	dir := t.TempDir()
	opt := ensureOpt(dir, fstest.MapFS{"other": &fstest.MapFile{}})
	opt.Builder.Layer = "/my/layer"

	vm := &fakeVm{}
	_, err := newTestScaffolder(vm, &fakeImg{}).Ensure(t.Context(), opt)
	if err == nil {
		t.Fatal("Ensure succeeded without a Containerfile")
	}
	if want := "/my/layer"; !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to name %s", err, want)
	}
	if len(vm.calls) != 0 {
		t.Errorf("VM work: %v", vm.calls)
	}
}

func TestMetaKeepsUnknownFields(t *testing.T) {
	var m Meta
	if err := json.Unmarshal([]byte(`{"arch":"amd64","inputHash":"h","future":1}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.Arch != artifact.Amd64 || m.InputHash != "h" || m.Unknown["future"] == nil {
		t.Errorf("meta = %+v", m)
	}
	if err := m.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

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

	buildingsite "github.com/ngicks/building-site/builder"
	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/resourcedir"
)

// openUnits resolves the scaffold machine and the builder definition from a
// built-in layer that holds machine and builder, followed by dirs.
func openUnits(t *testing.T, machine, builder fstest.MapFS, dirs ...string) (resourcedir.Machine, resourcedir.Builder) {
	t.Helper()
	tree := fstest.MapFS{}
	for p, f := range machine {
		tree["machine/"+MachineName+"/"+p] = f
	}
	for p, f := range builder {
		tree["builder/"+p] = f
	}
	rd, err := resourcedir.Open(tree, dirs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rd.Close() })
	machines, err := rd.Machine()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machines.Close() })
	builders, err := rd.Builder()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = builders.Close() })
	m, err := machines.Open(MachineName)
	if err != nil {
		t.Fatal(err)
	}
	b, err := builders.Open()
	if err != nil {
		t.Fatal(err)
	}
	return m, b
}

func ensureOpt(t *testing.T, dir string, builder fstest.MapFS) EnsureOption {
	t.Helper()
	m, b := openUnits(t, machineFs(), builder)
	return EnsureOption{Arch: artifact.Amd64, Machine: m, Builder: b, Dir: dir}
}

func testBuilder(containerfile string) fstest.MapFS {
	return fstest.MapFS{resourcedir.BuilderContainerfile: &fstest.MapFile{Data: []byte(containerfile)}}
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
	opt := ensureOpt(t, dir, testBuilder("FROM a\n"))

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
	hash, err := InputHash(opt.Machine.Fs(), opt.Builder.Fs())
	if err != nil {
		t.Fatal(err)
	}
	if m.Arch != artifact.Amd64 || m.InputHash != hash || m.CreatedAt.IsZero() {
		t.Errorf("meta = %+v", m)
	}
	if res.InputHash != hash {
		t.Errorf("result hash = %q, want %q", res.InputHash, hash)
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
	opt := ensureOpt(t, dir, testBuilder("FROM a\n"))
	ensure(t, opt)

	res, vm := ensure(t, opt)
	if !res.Skipped {
		t.Error("not skipped")
	}
	if hash, _ := InputHash(opt.Machine.Fs(), opt.Builder.Fs()); res.InputHash != hash {
		t.Errorf("result hash = %q, want %q", res.InputHash, hash)
	}
	if len(vm.calls) != 0 {
		t.Errorf("VM work on a current base: %v", vm.calls)
	}
}

func TestEnsureRedoes(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, dir string, opt *EnsureOption){
		"builder changed": func(t *testing.T, dir string, opt *EnsureOption) {
			opt.Machine, opt.Builder = openUnits(t, machineFs(), testBuilder("FROM b\n"))
		},
		"builder file added": func(t *testing.T, dir string, opt *EnsureOption) {
			b := testBuilder("FROM a\n")
			b["extra"] = &fstest.MapFile{}
			opt.Machine, opt.Builder = openUnits(t, machineFs(), b)
		},
		"machine changed": func(t *testing.T, dir string, opt *EnsureOption) {
			m := fstest.MapFS{resourcedir.MachineLimaYaml: &fstest.MapFile{Data: []byte("disk: 30GiB\n")}}
			opt.Machine, opt.Builder = openUnits(t, m, testBuilder("FROM a\n"))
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
			opt := ensureOpt(t, dir, testBuilder("FROM a\n"))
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
	opt := ensureOpt(t, dir, testBuilder("FROM a\n"))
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
	layer := t.TempDir()
	if err := os.MkdirAll(filepath.Join(layer, "builder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layer, "builder", "other"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// The builder dir of layer replaces the built-in one wholesale.
	m, b := openUnits(t, machineFs(), testBuilder("FROM a\n"), layer)
	opt := EnsureOption{Arch: artifact.Amd64, Machine: m, Builder: b, Dir: dir}

	vm := &fakeVm{}
	_, err := newTestScaffolder(vm, &fakeImg{}).Ensure(t.Context(), opt)
	if err == nil {
		t.Fatal("Ensure succeeded without a Containerfile")
	}
	if !strings.Contains(err.Error(), layer) {
		t.Errorf("err = %v, want it to name %s", err, layer)
	}
	if len(vm.calls) != 0 {
		t.Errorf("VM work: %v", vm.calls)
	}
}

// The value changes only with the built-in machine and builder definitions,
// the scripts or sequenceVersion. A change makes every cached base disk
// stale, so update it deliberately.
const builtinInputHash = "sha256:5ae6968a2dde56732586554b0ca062bc8817277950c356dd578ef1722cf29bdd"

func TestInputHashOfBuiltinResources(t *testing.T) {
	rd, err := resourcedir.Open(buildingsite.Resource(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rd.Close() })
	machines, err := rd.Machine()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machines.Close() })
	builders, err := rd.Builder()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = builders.Close() })
	machine, err := machines.Open(MachineName)
	if err != nil {
		t.Fatal(err)
	}
	builder, err := builders.Open()
	if err != nil {
		t.Fatal(err)
	}

	got, err := InputHash(machine.Fs(), builder.Fs())
	if err != nil {
		t.Fatal(err)
	}
	if got != builtinInputHash {
		t.Errorf("InputHash = %s, want %s", got, builtinInputHash)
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

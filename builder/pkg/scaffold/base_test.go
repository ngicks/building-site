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
	"github.com/ngicks/building-site/builder/pkg/artifact"
	"github.com/ngicks/building-site/builder/pkg/resourcedir"
)

const (
	scaffoldDir = "machine/profile/" + MachineName + "/" + MachineVariant + "/"
	builderDir  = "machine/profile/builder/default/"
)

// openMachines resolves the scaffold machine and the builder machine from the
// built-in layer builtin, followed by dirs.
func openMachines(t *testing.T, builtin fs.ReadLinkFS, dirs ...string) (machine, builder resourcedir.MachineProfile) {
	t.Helper()
	rd, err := resourcedir.Open(builtin, dirs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rd.Close() })
	machines, err := rd.MachineProfile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machines.Close() })
	if machine, err = machines.Open(MachineRef()); err != nil {
		t.Fatal(err)
	}
	if builder, err = machines.Open(resourcedir.Ref{Name: "builder", Variant: "default"}); err != nil {
		t.Fatal(err)
	}
	return machine, builder
}

func ensureOpt(t *testing.T, dir string, tree fs.ReadLinkFS) EnsureOption {
	t.Helper()
	m, b := openMachines(t, tree)
	return EnsureOption{Arch: artifact.Amd64, Machine: m, Builder: b, Dir: dir}
}

func hashOf(t *testing.T, opt EnsureOption) string {
	t.Helper()
	in, err := resolveInputs(opt.Machine, opt.Builder)
	if err != nil {
		t.Fatal(err)
	}
	h, err := in.hash()
	if err != nil {
		t.Fatal(err)
	}
	return h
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
	opt := ensureOpt(t, dir, testResources())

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
	hash := hashOf(t, opt)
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
	opt := ensureOpt(t, dir, testResources())
	ensure(t, opt)

	res, vm := ensure(t, opt)
	if !res.Skipped {
		t.Error("not skipped")
	}
	if hash := hashOf(t, opt); res.InputHash != hash {
		t.Errorf("result hash = %q, want %q", res.InputHash, hash)
	}
	if len(vm.calls) != 0 {
		t.Errorf("VM work on a current base: %v", vm.calls)
	}
}

func TestEnsureRedoes(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, dir string, opt *EnsureOption){
		"definition changed": func(t *testing.T, dir string, opt *EnsureOption) {
			tree := testResources()
			tree[builderDir+resourcedir.MachineProfileContainerfile] = file("FROM y\n")
			opt.Machine, opt.Builder = openMachines(t, tree)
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
			opt := ensureOpt(t, dir, testResources())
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
	opt := ensureOpt(t, dir, testResources())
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

func TestEnsureRejectsBrokenDefinitionsBeforeVmWork(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(tree fstest.MapFS)
		// want are substrings of the error.
		want []string
	}{
		"no Containerfile": {
			func(tree fstest.MapFS) { delete(tree, builderDir+resourcedir.MachineProfileContainerfile) },
			[]string{"machine profile builder/default: Containerfile in layer built-in"},
		},
		"no Lima template": {
			func(tree fstest.MapFS) { delete(tree, scaffoldDir+resourcedir.MachineProfileLimaYaml) },
			[]string{"machine profile scaffold/default: lima.yaml in layer built-in"},
		},
		"no Lima template of the builder VM": {
			func(tree fstest.MapFS) { delete(tree, builderDir+resourcedir.MachineProfileLimaYaml) },
			[]string{"machine profile builder/default: lima.yaml in layer built-in"},
		},
		"scaffold is bootc": {
			func(tree fstest.MapFS) {
				tree[scaffoldDir+resourcedir.MachineProfileConfigJson] = file(`{"type":"bootc"}`)
			},
			[]string{"machine profile scaffold/default", "layer built-in", "must be lima"},
		},
		"builder is lima": {
			func(tree fstest.MapFS) {
				tree[builderDir+resourcedir.MachineProfileConfigJson] = file(`{"type":"lima"}`)
			},
			[]string{"machine profile builder/default: config.json in layer built-in", "not bootc"},
		},
		"missing unit of the scaffold": {
			func(tree fstest.MapFS) {
				tree[scaffoldDir+resourcedir.MachineProfileConfigJson] = file(`{"type":"lima","units":["none/v"]}`)
			},
			[]string{"machine profile scaffold/default: config.json in layer built-in", "none/v"},
		},
		"missing unit of the builder": {
			func(tree fstest.MapFS) {
				tree[builderDir+resourcedir.MachineProfileConfigJson] = file(`{"type":"bootc","units":["none/v"]}`)
			},
			[]string{"machine profile builder/default: config.json in layer built-in", "none/v"},
		},
		"unit in the builder's own tree": {
			func(tree fstest.MapFS) { tree[builderDir+"unit/x"] = file("") },
			[]string{"machine profile builder/default in layer built-in", "must not hold unit"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			tree := testResources()
			tc.change(tree)
			vm := &fakeVm{}

			_, err := newTestScaffolder(vm, &fakeImg{}).Ensure(t.Context(), ensureOpt(t, t.TempDir(), tree))
			if err == nil {
				t.Fatal("Ensure succeeded")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %v, want it to contain %q", err, w)
				}
			}
			if len(vm.calls) != 0 {
				t.Errorf("VM work: %v", vm.calls)
			}
		})
	}
}

// The value changes only with the built-in scaffold/default and
// builder/default machines, their units, the scripts or sequenceVersion. A change makes every cached base disk
// stale, so update it deliberately.
const builtinInputHash = "sha256:f04dd2688da15732a3bcb5e2e6b8d4ed27905d06ce8777e63e674fb45cef058f"

func TestInputHashOfBuiltinResources(t *testing.T) {
	if got := hashOf(t, ensureOpt(t, "", buildingsite.Resource())); got != builtinInputHash {
		t.Errorf("hash = %s, want %s", got, builtinInputHash)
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

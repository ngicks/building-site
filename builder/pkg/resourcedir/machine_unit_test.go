package resourcedir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"
)

func openUnit(t *testing.T, r *ResourceDir, ref Ref) (MachineUnit, error) {
	t.Helper()
	d, err := r.MachineUnit()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	return d.Open(ref)
}

func TestUnitIsAnyNonEmptyDir(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/unit/u/v/etc/a", "machine/unit/u/v/etc/b", "machine/unit/u/w/etc/a", "machine/unit/empty/v/"),
		mapLayer("high", "machine/unit/u/v/etc/a", "machine/unit/u/w/"),
	)

	// The highest layer provides the unit wholesale, and an empty dir shadows
	// nothing.
	for variant, want := range map[string]map[string]string{
		"v": {"etc/a": "high"},
		"w": {"etc/a": "low"},
	} {
		u, err := openUnit(t, r, Ref{"u", variant})
		if err != nil {
			t.Fatal(err)
		}
		assertFiles(t, u.Fs(), want)
	}
	for _, ref := range []Ref{{"empty", "v"}, {"none", "v"}} {
		if _, err := openUnit(t, r, ref); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: err = %v, want fs.ErrNotExist", ref, err)
		}
	}
}

func TestUnitInheritsAndLeavesFromOut(t *testing.T) {
	r := newResourceDir(
		vroot.FromIoFs(fstest.MapFS{
			"machine/unit/u/base/etc/a": file("base a"),
			"machine/unit/u/base/etc/b": file("base b"),
		}, "low"),
		vroot.FromIoFs(fstest.MapFS{
			"machine/unit/u/mid/from":      file("u/base\n"),
			"machine/unit/u/mid/etc/b":     file("mid b"),
			"machine/unit/u/top/from":      file("u/mid\n"),
			"machine/unit/u/top/opt/from":  file("a file of the unit"),
			"machine/unit/u/onlyfrom/from": file("u/base"),
			"machine/unit/u/loop/from":     file("u/loop"),
			"machine/unit/u/missing/from":  file("u/none"),
		}, "high"),
	)

	for variant, want := range map[string]map[string]string{
		"mid":      {"etc/a": "base a", "etc/b": "mid b"},
		"top":      {"etc/a": "base a", "etc/b": "mid b", "opt/from": "a file of the unit"},
		"onlyfrom": {"etc/a": "base a", "etc/b": "base b"},
	} {
		u, err := openUnit(t, r, Ref{"u", variant})
		if err != nil {
			t.Fatal(err)
		}
		assertFiles(t, u.Fs(), want)
		if _, err := fs.Lstat(u.Fs(), MachineUnitFromFile); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: Lstat(from) = %v, want fs.ErrNotExist", variant, err)
		}
	}
	for _, variant := range []string{"loop", "missing"} {
		_, err := openUnit(t, r, Ref{"u", variant})
		if err == nil || !strings.Contains(err.Error(), "machine unit u/"+variant+": from in layer high") {
			t.Errorf("%s: err = %v, want it to name the from file and its layer", variant, err)
		}
	}
}

// TestUnitKeepsModesAndSymlinks uses an OS dir, the only kind of layer that
// has either.
func TestUnitKeepsModesAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "machine", "unit", "u", "base")
	writeFile(t, filepath.Join(base, "usr", "bin", "tool"), "x")
	if err := os.Chmod(filepath.Join(base, "usr", "bin", "tool"), 0o750); err != nil {
		t.Fatal(err)
	}
	const target = "/usr/lib/systemd/system/x.service"
	if err := os.Symlink(target, filepath.Join(base, "usr", "x.service")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "machine", "unit", "u", "child", "from"), "u/base")
	r, err := Open(fstest.MapFS{}, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)

	for _, variant := range []string{"base", "child"} {
		u, err := openUnit(t, r, Ref{"u", variant})
		if err != nil {
			t.Fatal(err)
		}
		if info, err := fs.Lstat(u.Fs(), "usr/bin/tool"); err != nil || info.Mode() != 0o750 {
			t.Errorf("%s: tool = %v, %v; want mode 0750", variant, info, err)
		}
		if got, err := fs.ReadLink(u.Fs(), "usr/x.service"); err != nil || got != target {
			t.Errorf("%s: link = %q, %v; want %s", variant, got, err, target)
		}
	}
}

func TestMachineUnits(t *testing.T) {
	for _, typ := range []string{"lima", "bootc"} {
		t.Run(typ, func(t *testing.T) {
			r := newResourceDir(
				vroot.FromIoFs(fstest.MapFS{
					"machine/profile/m/v/config.json": file(`{"type":"` + typ + `","units":["b/v","a/v"]}`),
					"machine/unit/a/v/etc/a":          file("a"),
					"machine/unit/b/v/etc/b":          file("low"),
				}, "low"),
				vroot.FromIoFs(fstest.MapFS{"machine/unit/b/v/etc/b": file("high")}, "high"),
			)
			m, err := openMachine(t, r, "m/v")
			if err != nil {
				t.Fatal(err)
			}

			units, err := m.Units()
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, u := range units {
				got = append(got, u.Ref().String())
			}
			if want := []string{"b/v", "a/v"}; !slices.Equal(got, want) {
				t.Fatalf("units = %v, want %v", got, want)
			}
			assertFiles(t, units[0].Fs(), map[string]string{"etc/b": "high"})
		})
	}
}

func TestMachineUnitsErrorsNameTheConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		unit     string
		notExist bool
	}{
		"missing":   {"none/v", true},
		"malformed": {"none", false},
	} {
		t.Run(name, func(t *testing.T) {
			// The child inherits config.json, so the error names the parent's
			// layer.
			r := newResourceDir(
				vroot.FromIoFs(fstest.MapFS{
					"machine/profile/m/base/config.json": file(`{"type":"lima","units":["` + tc.unit + `"]}`),
				}, "low"),
				vroot.FromIoFs(fstest.MapFS{"machine/profile/m/v/from": file("m/base")}, "high"),
			)
			m, err := openMachine(t, r, "m/v")
			if err != nil {
				t.Fatal(err)
			}

			_, err = m.Units()
			if err == nil || !strings.Contains(err.Error(), "machine profile m/v: config.json in layer low") ||
				!strings.Contains(err.Error(), tc.unit) {
				t.Errorf("err = %v, want it to name config.json, layer low and %s", err, tc.unit)
			}
			if errors.Is(err, fs.ErrNotExist) != tc.notExist {
				t.Errorf("errors.Is(%v, fs.ErrNotExist) = %v", err, !tc.notExist)
			}
		})
	}
}

func TestMachineRootfs(t *testing.T) {
	r := newResourceDir(vroot.FromIoFs(fstest.MapFS{
		"machine/profile/m/base/config.json":   file(limaConfig),
		"machine/profile/m/base/rootfs/etc/a":  file("base a"),
		"machine/profile/m/base/rootfs/etc/b":  file("base b"),
		"machine/profile/m/child/from":         file("m/base"),
		"machine/profile/m/child/rootfs/from":  file("a file of the rootfs"),
		"machine/profile/m/child/rootfs/etc/b": file("child b"),
		"machine/profile/m/none/config.json":   file(limaConfig),
		"machine/profile/m/file/config.json":   file(limaConfig),
		"machine/profile/m/file/rootfs":        file(""),
	}, "test"))

	m, err := openMachine(t, r, "m/child")
	if err != nil {
		t.Fatal(err)
	}
	rootfs, ok, err := m.Rootfs()
	if err != nil || !ok {
		t.Fatalf("Rootfs = %v, %v; want a tree", ok, err)
	}
	assertFiles(t, rootfs, map[string]string{"etc/a": "base a", "etc/b": "child b", "from": "a file of the rootfs"})

	if m, err = openMachine(t, r, "m/none"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := m.Rootfs(); err != nil || ok {
		t.Errorf("without rootfs: ok = %v, err = %v", ok, err)
	}
	if m, err = openMachine(t, r, "m/file"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Rootfs(); err == nil || !strings.Contains(err.Error(), "rootfs in layer test") {
		t.Errorf("rootfs as a file: err = %v, want it to name rootfs and layer test", err)
	}
}

func TestMachineContainerfile(t *testing.T) {
	r := newResourceDir(vroot.FromIoFs(fstest.MapFS{
		"machine/profile/m/default/config.json":   file(`{"type":"bootc"}`),
		"machine/profile/m/default/Containerfile": file("FROM default"),
		"machine/profile/m/named/config.json":     file(`{"type":"bootc","containerfile":"image/x"}`),
		"machine/profile/m/named/image/x":         file("FROM named"),
		"machine/profile/m/missing/config.json":   file(`{"type":"bootc"}`),
		"machine/profile/m/lima/config.json":      file(limaConfig),
	}, "test"))

	for variant, want := range map[string]string{"default": MachineProfileContainerfile, "named": "image/x"} {
		m, err := openMachine(t, r, "m/"+variant)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := m.Containerfile(); err != nil || got != want {
			t.Errorf("%s: Containerfile = %q, %v; want %q", variant, got, err, want)
		}
		f, err := m.ContainerfileRaw()
		if err != nil {
			t.Fatalf("%s: %v", variant, err)
		}
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}
	for variant, want := range map[string]string{
		"missing": "Containerfile in layer test",
		"lima":    "config.json in layer test: type is not bootc",
	} {
		m, err := openMachine(t, r, "m/"+variant)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.ContainerfileRaw(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want it to contain %q", variant, err, want)
		}
	}
}

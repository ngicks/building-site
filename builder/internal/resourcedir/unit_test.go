package resourcedir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"
)

// mapLayer builds a layer whose keys ending in "/" are empty dirs and whose
// other keys are files holding the layer name.
func mapLayer(name string, paths ...string) vroot.Fs[vroot.File] {
	m := fstest.MapFS{}
	for _, p := range paths {
		if d, ok := strings.CutSuffix(p, "/"); ok {
			m[d] = &fstest.MapFile{Mode: fs.ModeDir | 0o755}
			continue
		}
		m[p] = &fstest.MapFile{Data: []byte(name)}
	}
	return vroot.FromIoFs(m, name)
}

func openMachine(t *testing.T, r *ResourceDir, name string) (Unit, error) {
	t.Helper()
	d, err := r.Machine()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	return d.Open(name)
}

func readString(t *testing.T, fsys fs.FS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMachineHighestLayerProvidesUnitWholesale(t *testing.T) {
	r := New(
		mapLayer("low", "machine/m/lima.yaml", "machine/m/extra"),
		mapLayer("high", "machine/m/lima.yaml"),
	)

	u, err := openMachine(t, r, "m")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs, "lima.yaml"); got != "high" {
		t.Errorf("lima.yaml comes from %q, want high", got)
	}
	if _, err := fs.Stat(u.Fs, "extra"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("extra from the lower layer leaked into the unit: err = %v", err)
	}
	if u.Layer != "high" {
		t.Errorf("Layer = %q, want high", u.Layer)
	}
}

func TestMachineEmptyDirShadowsNothing(t *testing.T) {
	r := New(
		mapLayer("low", "machine/m/lima.yaml"),
		mapLayer("high", "machine/m/"),
	)

	u, err := openMachine(t, r, "m")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs, "lima.yaml"); got != "low" {
		t.Errorf("lima.yaml comes from %q, want low", got)
	}
}

func TestMachineNonDirectoryIsAnError(t *testing.T) {
	r := New(
		mapLayer("low", "machine/m/lima.yaml"),
		mapLayer("high", "machine/m"),
	)

	_, err := openMachine(t, r, "m")
	if err == nil || !strings.Contains(err.Error(), "high") {
		t.Fatalf("err = %v, want a non-directory error naming layer high", err)
	}
}

func TestMachineOtherNamesComeFromAnyLayer(t *testing.T) {
	r := New(
		mapLayer("low", "machine/a/lima.yaml"),
		mapLayer("high", "machine/b/lima.yaml"),
	)

	for name, want := range map[string]string{"a": "low", "b": "high"} {
		u, err := openMachine(t, r, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := readString(t, u.Fs, "lima.yaml"); got != want {
			t.Errorf("%s comes from %q, want %q", name, got, want)
		}
	}
}

func TestMachineMissingIsNotExist(t *testing.T) {
	r := New(mapLayer("low", "machine/a/lima.yaml", "machine/empty/"))

	for _, name := range []string{"none", "empty"} {
		if _, err := openMachine(t, r, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: err = %v, want fs.ErrNotExist", name, err)
		}
	}
}

func TestMachineInvalidName(t *testing.T) {
	r := New(mapLayer("low", "machine/a/b/lima.yaml"))

	for _, name := range []string{"", ".", "a/b", "../a"} {
		if _, err := openMachine(t, r, name); err == nil {
			t.Errorf("Open(%q) succeeded", name)
		}
	}
}

func TestBuilderIsOneUnit(t *testing.T) {
	r := New(
		mapLayer("low", "builder/Containerfile", "builder/extra"),
		mapLayer("mid", "builder/"),
		mapLayer("high", "builder/Containerfile"),
		mapLayer("top", "machine/m/lima.yaml"),
	)
	d, err := r.Builder()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)

	u, err := d.Open()
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs, "Containerfile"); got != "high" {
		t.Errorf("Containerfile comes from %q, want high", got)
	}
	if _, err := fs.Stat(u.Fs, "extra"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("extra from the lower layer leaked into the unit: err = %v", err)
	}
}

func TestBuilderMissingIsNotExist(t *testing.T) {
	r := New(mapLayer("low", "builder/"), mapLayer("high", "machine/m/x"))
	d, err := r.Builder()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)

	if _, err := d.Open(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestOpenLayersDirsOverBuiltin(t *testing.T) {
	builtin := fstest.MapFS{
		"machine/m/lima.yaml": &fstest.MapFile{Data: []byte("builtin")},
		"machine/n/lima.yaml": &fstest.MapFile{Data: []byte("builtin")},
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "machine", "m"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "machine", "m", "lima.yaml"), []byte("dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := Open(builtin, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)

	for name, want := range map[string]string{"m": "dir", "n": "builtin"} {
		u, err := openMachine(t, r, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := readString(t, u.Fs, "lima.yaml"); got != want {
			t.Errorf("%s comes from %q, want %q", name, got, want)
		}
	}
}

func TestOpenRejectsMissingDir(t *testing.T) {
	if _, err := Open(fstest.MapFS{}, []string{filepath.Join(t.TempDir(), "none")}); err == nil {
		t.Fatal("Open succeeded with a missing resource dir")
	}
}

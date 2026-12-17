package resourcedir

import (
	"errors"
	"io"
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

func openMachine(t *testing.T, r *ResourceDir, name string) (Machine, error) {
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
	r := newResourceDir(
		mapLayer("low", "machine/m/lima.yaml", "machine/m/extra"),
		mapLayer("high", "machine/m/lima.yaml"),
	)

	u, err := openMachine(t, r, "m")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs(), "lima.yaml"); got != "high" {
		t.Errorf("lima.yaml comes from %q, want high", got)
	}
	if _, err := fs.Stat(u.Fs(), "extra"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("extra from the lower layer leaked into the unit: err = %v", err)
	}
	if u.Layer() != "high" {
		t.Errorf("Layer = %q, want high", u.Layer())
	}
}

func TestMachineEmptyDirShadowsNothing(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/m/lima.yaml"),
		mapLayer("high", "machine/m/"),
	)

	u, err := openMachine(t, r, "m")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs(), "lima.yaml"); got != "low" {
		t.Errorf("lima.yaml comes from %q, want low", got)
	}
}

func TestMachineNonDirectoryIsAnError(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/m/lima.yaml"),
		mapLayer("high", "machine/m"),
	)

	_, err := openMachine(t, r, "m")
	if err == nil || !strings.Contains(err.Error(), "high") {
		t.Fatalf("err = %v, want a non-directory error naming layer high", err)
	}
}

func TestMachinePlainFileInOnlyLayerIsAnError(t *testing.T) {
	r := newResourceDir(mapLayer("low", "machine/.gitkeep", "machine/m/lima.yaml"))

	if _, err := openMachine(t, r, ".gitkeep"); err == nil {
		t.Fatal("Open succeeded for a plain file under machine/")
	}
}

func TestMachineLaterLayerWins(t *testing.T) {
	r := newResourceDir(
		mapLayer("builtin", "machine/dev/a.yaml"),
		mapLayer("first", "machine/dev/a.yaml"),
		mapLayer("second", "machine/dev/z.yaml"),
	)

	u, err := openMachine(t, r, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs(), "z.yaml"); got != "second" {
		t.Errorf("z.yaml comes from %q, want second", got)
	}
	if _, err := fs.Stat(u.Fs(), "a.yaml"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a.yaml from a lower layer leaked into the unit: err = %v", err)
	}
}

func TestMachineOtherNamesComeFromAnyLayer(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/a/lima.yaml"),
		mapLayer("high", "machine/b/lima.yaml"),
	)

	for name, want := range map[string]string{"a": "low", "b": "high"} {
		u, err := openMachine(t, r, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := readString(t, u.Fs(), "lima.yaml"); got != want {
			t.Errorf("%s comes from %q, want %q", name, got, want)
		}
	}
}

func TestMachineMissingIsNotExist(t *testing.T) {
	r := newResourceDir(mapLayer("low", "machine/a/lima.yaml", "machine/empty/"))

	for _, name := range []string{"none", "empty"} {
		if _, err := openMachine(t, r, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: err = %v, want fs.ErrNotExist", name, err)
		}
	}
}

func TestMachineInvalidName(t *testing.T) {
	r := newResourceDir(mapLayer("low", "machine/a/b/lima.yaml"))

	for _, name := range []string{"", ".", "..", "a/b", "../a", "/abs"} {
		if _, err := openMachine(t, r, name); err == nil {
			t.Errorf("Open(%q) succeeded", name)
		}
	}
}

func TestBuilderIsOneUnit(t *testing.T) {
	r := newResourceDir(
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
	if got := readString(t, u.Fs(), "Containerfile"); got != "high" {
		t.Errorf("Containerfile comes from %q, want high", got)
	}
	if u.Layer() != "high" {
		t.Errorf("Layer = %q, want high", u.Layer())
	}
	if _, err := fs.Stat(u.Fs(), "extra"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("extra from the lower layer leaked into the unit: err = %v", err)
	}
}

func TestBuilderMissingIsNotExist(t *testing.T) {
	r := newResourceDir(mapLayer("low", "builder/"), mapLayer("high", "machine/m/x"))
	d, err := r.Builder()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)

	if _, err := d.Open(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestBuilderIndependentOfOtherCategories(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "builder/vm.yaml", "artifact/a/config.json"),
		mapLayer("high", "artifact/a/config.json"),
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
	if got := readString(t, u.Fs(), "vm.yaml"); got != "low" {
		t.Errorf("vm.yaml comes from %q, want low", got)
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
		if got := readString(t, u.Fs(), "lima.yaml"); got != want {
			t.Errorf("%s comes from %q, want %q", name, got, want)
		}
	}
}

func TestOpenTwoDirLayers(t *testing.T) {
	builtin := fstest.MapFS{
		"artifact/ps/config.json":  &fstest.MapFile{Data: []byte("builtin")},
		"artifact/ps/overlay/etc":  &fstest.MapFile{Data: []byte("builtin")},
		"builder/Containerfile":    &fstest.MapFile{Data: []byte("builtin")},
		"machine/dev/lima.yaml":    &fstest.MapFile{Data: []byte("builtin")},
		"machine/ci/lima.yaml":     &fstest.MapFile{Data: []byte("builtin")},
		"machine/ci/builtin-extra": &fstest.MapFile{Data: []byte("builtin")},
	}
	low := t.TempDir()
	high := t.TempDir()
	writeFile(t, filepath.Join(low, "artifact", "ps", "config.json"), "low")
	writeFile(t, filepath.Join(low, "machine", "dev", "lima.yaml"), "low")
	writeFile(t, filepath.Join(high, "artifact", "ps", "config.json"), "high")
	writeFile(t, filepath.Join(high, "artifact", "ps", "overlay", "x"), "high")
	writeFile(t, filepath.Join(high, "machine", "qa", "lima.yaml"), "high")

	r, err := Open(builtin, []string{low, high})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)

	artifacts, err := r.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, artifacts)
	ps, err := artifacts.Open("ps")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, ps.Fs(), map[string]string{"config.json": "high", "overlay/x": "high"})

	for name, want := range map[string]string{"dev": "low", "ci": "builtin", "qa": "high"} {
		u, err := openMachine(t, r, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := readString(t, u.Fs(), "lima.yaml"); got != want {
			t.Errorf("%s comes from %q, want %q", name, got, want)
		}
	}

	builder, err := r.Builder()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, builder)
	u, err := builder.Open()
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{"Containerfile": "builtin"})
}

func TestOpenRejectsMissingDir(t *testing.T) {
	_, err := Open(fstest.MapFS{}, []string{filepath.Join(t.TempDir(), "none")})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestOpenRejectsFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "file")
	writeFile(t, p, "")
	if _, err := Open(fstest.MapFS{}, []string{p}); err == nil {
		t.Fatal("Open succeeded with a plain file as resource dir")
	}
}

func TestBuilderContainerfileRaw(t *testing.T) {
	r := newResourceDir(mapLayer("low", "builder/Containerfile"), mapLayer("high", "builder/other"))
	d, err := r.Builder()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	u, err := d.Open()
	if err != nil {
		t.Fatal(err)
	}

	// The high layer replaces builder/ wholesale and lacks the Containerfile.
	_, err = u.ContainerfileRaw()
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "Containerfile in layer high") {
		t.Errorf("err = %v, want fs.ErrNotExist naming Containerfile and layer high", err)
	}

	low, err := newResourceDir(mapLayer("low", "builder/Containerfile")).Builder()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, low)
	u, err = low.Open()
	if err != nil {
		t.Fatal(err)
	}
	f, err := u.ContainerfileRaw()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if b, err := io.ReadAll(f); err != nil || string(b) != "low" {
		t.Errorf("Containerfile = %q, %v; want low", b, err)
	}
}

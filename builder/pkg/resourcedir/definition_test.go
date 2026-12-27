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

// limaConfig is a machine config.json that names lima.yaml by default.
const limaConfig = `{"type":"lima"}`

// mapLayer builds a layer whose keys ending in "/" are empty dirs, whose keys
// ending in config.json hold limaConfig, and whose other keys are files
// holding the layer name.
func mapLayer(name string, paths ...string) vroot.Fs[vroot.File] {
	m := fstest.MapFS{}
	for _, p := range paths {
		if d, ok := strings.CutSuffix(p, "/"); ok {
			m[d] = &fstest.MapFile{Mode: fs.ModeDir | 0o755}
			continue
		}
		data := name
		if filepath.Base(p) == configJsonName {
			data = limaConfig
		}
		m[p] = &fstest.MapFile{Data: []byte(data)}
	}
	return vroot.FromIoFs(m, name)
}

func openMachine(t *testing.T, r *ResourceDir, ref string) (MachineProfile, error) {
	t.Helper()
	d, err := r.MachineProfile()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	parsed, err := ParseRef(ref)
	if err != nil {
		return MachineProfile{}, err
	}
	return d.Open(parsed)
}

func readString(t *testing.T, fsys fs.FS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseRef(t *testing.T) {
	r, err := ParseRef("podman-static/v6.1.2")
	if err != nil {
		t.Fatal(err)
	}
	if r != (Ref{Name: "podman-static", Variant: "v6.1.2"}) || r.String() != "podman-static/v6.1.2" {
		t.Errorf("ParseRef = %+v (%s)", r, r)
	}
	for _, s := range []string{"", "a", "a/", "/b", "a/b/c", "./b", "a/.", "../b", "a/..", "a//b"} {
		if _, err := ParseRef(s); err == nil {
			t.Errorf("ParseRef(%q) succeeded", s)
		}
	}
}

func TestMachineHighestLayerProvidesDefinitionWholesale(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/profile/m/v/config.json", "machine/profile/m/v/lima.yaml", "machine/profile/m/v/extra"),
		mapLayer("high", "machine/profile/m/v/config.json", "machine/profile/m/v/lima.yaml"),
	)

	u, err := openMachine(t, r, "m/v")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs(), "lima.yaml"); got != "high" {
		t.Errorf("lima.yaml comes from %q, want high", got)
	}
	if _, err := fs.Stat(u.Fs(), "extra"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("extra from the lower layer leaked into the definition: err = %v", err)
	}
	if u.Layer() != "high" || u.Ref() != (Ref{"m", "v"}) {
		t.Errorf("Layer = %q, Ref = %v; want high, m/v", u.Layer(), u.Ref())
	}
	if _, ok := u.From(); ok {
		t.Error("From reports a parent for a definition without from")
	}
}

func TestMachineSiblingVariantDoesNotHideLowerVariant(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/profile/jetson/r39.2.1/config.json", "machine/profile/jetson/r39.2.1/lima.yaml"),
		mapLayer("high", "machine/profile/jetson/r39.2.2/config.json", "machine/profile/jetson/r39.2.2/lima.yaml"),
	)

	for ref, want := range map[string]string{"jetson/r39.2.1": "low", "jetson/r39.2.2": "high"} {
		u, err := openMachine(t, r, ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if got := readString(t, u.Fs(), "lima.yaml"); got != want {
			t.Errorf("%s comes from %q, want %q", ref, got, want)
		}
	}
}

func TestMachineEmptyDirShadowsNothing(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/profile/m/v/config.json", "machine/profile/m/v/lima.yaml"),
		mapLayer("high", "machine/profile/m/v/"),
	)

	u, err := openMachine(t, r, "m/v")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs(), "lima.yaml"); got != "low" {
		t.Errorf("lima.yaml comes from %q, want low", got)
	}
}

func TestMachineNonDirectoryIsAnError(t *testing.T) {
	for name, high := range map[string]string{
		"variant": "machine/profile/m/v",
		"name":    "machine/profile/m",
	} {
		t.Run(name, func(t *testing.T) {
			r := newResourceDir(
				mapLayer("low", "machine/profile/m/v/config.json"),
				mapLayer("high", high),
			)
			_, err := openMachine(t, r, "m/v")
			if err == nil || errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "layer high") {
				t.Fatalf("err = %v, want a non-directory error naming layer high", err)
			}
		})
	}
}

func TestMachineDirWithoutConfigShadows(t *testing.T) {
	r := newResourceDir(
		mapLayer("low", "machine/profile/m/v/config.json"),
		mapLayer("high", "machine/profile/m/v/README"),
	)

	_, err := openMachine(t, r, "m/v")
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "in layer high") {
		t.Fatalf("err = %v, want fs.ErrNotExist naming the shadowing layer high", err)
	}
}

func TestMachineMissingIsNotExist(t *testing.T) {
	r := newResourceDir(mapLayer("low", "machine/profile/a/v/config.json", "machine/profile/empty/v/", "machine/profile/b/x/config.json"))

	for _, ref := range []string{"none/v", "empty/v", "a/w", "b/v"} {
		if _, err := openMachine(t, r, ref); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: err = %v, want fs.ErrNotExist", ref, err)
		}
	}
}

func TestMachineInvalidRef(t *testing.T) {
	r := newResourceDir(mapLayer("low", "machine/profile/a/b/config.json"))
	d, err := r.MachineProfile()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)

	for _, ref := range []Ref{{}, {"a", ""}, {"", "b"}, {"a", "b/c"}, {"..", "b"}, {"a", "."}} {
		if _, err := d.Open(ref); err == nil {
			t.Errorf("Open(%+v) succeeded", ref)
		}
	}
}

func TestOpenLayersDirsOverBuiltin(t *testing.T) {
	builtin := fstest.MapFS{
		"machine/profile/m/v/config.json": &fstest.MapFile{Data: []byte(limaConfig)},
		"machine/profile/m/v/lima.yaml":   &fstest.MapFile{Data: []byte("builtin")},
		"machine/profile/n/v/config.json": &fstest.MapFile{Data: []byte(limaConfig)},
		"machine/profile/n/v/lima.yaml":   &fstest.MapFile{Data: []byte("builtin")},
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "machine", "profile", "m", "v", "config.json"), limaConfig)
	writeFile(t, filepath.Join(dir, "machine", "profile", "m", "v", "lima.yaml"), "dir")

	r, err := Open(builtin, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)

	for ref, want := range map[string]string{"m/v": "dir", "n/v": "builtin"} {
		u, err := openMachine(t, r, ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if got := readString(t, u.Fs(), "lima.yaml"); got != want {
			t.Errorf("%s comes from %q, want %q", ref, got, want)
		}
	}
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

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

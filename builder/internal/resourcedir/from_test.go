package resourcedir

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"

	buildingsite "github.com/ngicks/building-site/builder"
	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

const ociImageConfig = `{"type":"oci-image"}`

func fromLayers() []vroot.Fs[vroot.File] {
	return []vroot.Fs[vroot.File]{
		vroot.FromIoFs(fstest.MapFS{
			"artifact/ps/v1/config.json":   file(ociImageConfig),
			"artifact/ps/v1/build.sh":      file("builtin v1 build.sh"),
			"artifact/ps/v1/lima.yaml":     file("builtin v1 lima.yaml"),
			"artifact/ps/v1/overlay/etc/a": file("builtin v1 a"),
			"artifact/ps/v1/overlay/etc/b": file("builtin v1 b"),
		}, "builtin"),
		vroot.FromIoFs(fstest.MapFS{
			"artifact/ps/v2/from":          file("ps/v1\n"),
			"artifact/ps/v2/lima.yaml":     file("user v2 lima.yaml"),
			"artifact/ps/v2/overlay/etc/b": file("user v2 b"),
			"artifact/ps/v2/overlay/etc/c": file("user v2 c"),
		}, "user"),
		vroot.FromIoFs(fstest.MapFS{
			"artifact/ps/v3/from":     file("  ps/v2  "),
			"artifact/ps/v3/build.sh": file("top v3 build.sh"),
		}, "top"),
	}
}

func TestFromChainAcrossLayers(t *testing.T) {
	d := artifactDir(t, fromLayers()...)

	a, err := openArtifact(d, "ps/v3")
	if err != nil {
		t.Fatal(err)
	}
	// The child's files hide the parent's per file, also inside directories
	// both have. The child's own from hides the parent's.
	assertFiles(t, a.Fs(), map[string]string{
		"config.json":   ociImageConfig,
		"from":          "  ps/v2  ",
		"build.sh":      "top v3 build.sh",
		"lima.yaml":     "user v2 lima.yaml",
		"overlay/etc/a": "builtin v1 a",
		"overlay/etc/b": "user v2 b",
		"overlay/etc/c": "user v2 c",
	})
	if from, ok := a.From(); !ok || from != (Ref{"ps", "v2"}) {
		t.Errorf("From = %v, %v; want ps/v2", from, ok)
	}
	if a.Layer() != "top" || a.Ref() != (Ref{"ps", "v3"}) {
		t.Errorf("Layer = %q, Ref = %v; want top, ps/v3", a.Layer(), a.Ref())
	}
}

func TestFromInheritsConfigJson(t *testing.T) {
	d := artifactDir(t, fromLayers()...)
	a, err := openArtifact(d, "ps/v2")
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := a.ConfigJson()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Value().(configjson.OciImage); !ok {
		t.Errorf("config.json holds %T, want the parent's OciImage", cfg.Value())
	}
}

func TestFromErrorsNameTheParentsLayer(t *testing.T) {
	layers := fromLayers()
	layers[0] = vroot.FromIoFs(fstest.MapFS{"artifact/ps/v1/config.json": file("{")}, "builtin")
	d := artifactDir(t, layers...)
	a, err := openArtifact(d, "ps/v3")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := a.ConfigJson(); err == nil || !strings.Contains(err.Error(), "artifact ps/v3: config.json in layer builtin") {
		t.Errorf("err = %v, want it to name the layer that provides config.json", err)
	}
}

func TestFromParentResolvesPerUnit(t *testing.T) {
	// A layer above replaces the parent wholesale. The child inherits the
	// replacement, not the builtin parent.
	replaced := vroot.FromIoFs(fstest.MapFS{"artifact/ps/v1/config.json": file(ociImageConfig)}, "replace")
	d := artifactDir(t, append(fromLayers(), replaced)...)

	a, err := openArtifact(d, "ps/v2")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, a.Fs(), map[string]string{
		"config.json":   ociImageConfig,
		"from":          "ps/v1\n",
		"lima.yaml":     "user v2 lima.yaml",
		"overlay/etc/b": "user v2 b",
		"overlay/etc/c": "user v2 c",
	})
}

func TestFromErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		open  string
		// want are substrings of the error.
		want     []string
		notExist bool
	}{
		"self cycle": {
			files: map[string]string{"artifact/a/v1/from": "a/v1"},
			open:  "a/v1",
			want:  []string{"artifact a/v1: from in layer user", "cycle a/v1 -> a/v1"},
		},
		"cycle": {
			files: map[string]string{"artifact/a/v1/from": "a/v2", "artifact/a/v2/from": "b/v1", "artifact/b/v1/from": "a/v2"},
			open:  "a/v1",
			want:  []string{"artifact b/v1: from in layer user", "cycle a/v2 -> b/v1 -> a/v2"},
		},
		"missing parent": {
			files:    map[string]string{"artifact/a/v1/from": "a/v0"},
			open:     "a/v1",
			want:     []string{"artifact a/v1: from in layer user", "parent a/v0"},
			notExist: true,
		},
		"parent shadowed": {
			files:    map[string]string{"artifact/a/v1/from": "ps/v1"},
			open:     "a/v1",
			want:     []string{"artifact a/v1: from in layer user", "parent ps/v1", "in layer user"},
			notExist: true,
		},
		"one component": {
			files: map[string]string{"artifact/a/v1/from": "a"},
			open:  "a/v1",
			want:  []string{"artifact a/v1: from in layer user", `"a"`},
		},
		"three components": {
			files: map[string]string{"artifact/a/v1/from": "a/b/c"},
			open:  "a/v1",
			want:  []string{"artifact a/v1: from in layer user", `"a/b/c"`},
		},
		"two lines": {
			files: map[string]string{"artifact/a/v1/from": "ps/v1\nps/v2\n"},
			open:  "a/v1",
			want:  []string{"artifact a/v1: from in layer user", "one line"},
		},
		"empty": {
			files: map[string]string{"artifact/a/v1/from": "\n"},
			open:  "a/v1",
			want:  []string{"artifact a/v1: from in layer user"},
		},
		"from is a directory": {
			files: map[string]string{"artifact/a/v1/from/x": "ps/v1"},
			open:  "a/v1",
			want:  []string{"artifact a/v1", "layer user", "from is not a regular file"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := fstest.MapFS{
				// Shadowed by a dir that defines nothing.
				"artifact/ps/v1/README": file(""),
			}
			for p, c := range tc.files {
				m[p] = file(c)
			}
			builtin := vroot.FromIoFs(fstest.MapFS{"artifact/ps/v1/config.json": file(ociImageConfig)}, "builtin")
			d := artifactDir(t, builtin, vroot.FromIoFs(m, "user"))

			_, err := openArtifact(d, tc.open)
			if err == nil {
				t.Fatal("Open succeeded")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %v, want it to contain %q", err, w)
				}
			}
			if got := errors.Is(err, fs.ErrNotExist); got != tc.notExist {
				t.Errorf("errors.Is(err, fs.ErrNotExist) = %v, want %v", got, tc.notExist)
			}
		})
	}
}

// TestRawFileReadAtThroughOverlay opens notable files that an inheriting
// definition in an OS dir takes from the embedded tree and from its own dir.
func TestRawFileReadAtThroughOverlay(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "machine", "profile", "scaffold", "child", "from"), "scaffold/default")
	writeFile(t, filepath.Join(dir, "machine", "profile", "scaffold", "child", "lima.yaml"), "vmType: vz\n")
	r, err := Open(buildingsite.Resource(), []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)
	m, err := openMachine(t, r, "scaffold/child")
	if err != nil {
		t.Fatal(err)
	}

	for name, open := range map[string]func() (RawFile, error){
		"config.json (embedded)": m.ConfigJsonRaw,
		"lima.yaml (os dir)":     m.LimaYamlRaw,
	} {
		f, err := open()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, err := io.ReadAll(f)
		if err != nil {
			t.Fatalf("%s: Read: %v", name, err)
		}
		got := make([]byte, 4)
		if _, err := f.ReadAt(got, 2); err != nil {
			t.Errorf("%s: ReadAt: %v", name, err)
		} else if string(got) != string(want[2:6]) {
			t.Errorf("%s: ReadAt = %q, want %q", name, got, want[2:6])
		}
		if err := f.Close(); err != nil {
			t.Errorf("%s: Close: %v", name, err)
		}
	}
}

func TestMergedViewIsReadOnly(t *testing.T) {
	d := artifactDir(t, fromLayers()...)
	a, err := openArtifact(d, "ps/v2")
	if err != nil {
		t.Fatal(err)
	}

	if err := vroot.WriteFile(a.def.fsys, "lima.yaml", []byte("x"), 0o644); err == nil {
		t.Error("writing through the merged view succeeded")
	}
	if got := readString(t, a.Fs(), "lima.yaml"); got != "user v2 lima.yaml" {
		t.Errorf("lima.yaml = %q after a refused write", got)
	}
}

package resourcedir

import (
	"errors"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"

	buildingsite "github.com/ngicks/building-site/builder"
	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

func file(content string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(content)}
}

func dir() *fstest.MapFile {
	return &fstest.MapFile{Mode: fs.ModeDir | 0o755}
}

func builtinArtifacts() vroot.Fs[vroot.File] {
	return vroot.FromIoFs(fstest.MapFS{
		"artifact/podman-static/v1/config.json":         file("builtin ps v1"),
		"artifact/podman-static/v1/overlay/config.json": file("not an artifact"),
		"artifact/podman-static/v1/overlay/etc/x":       file("builtin overlay"),
		"artifact/podman-static/v2/config.json":         file("builtin ps v2"),
		"artifact/podman-static/README.md":              file("beside the variants"),
		"artifact/group/a/sub/config.json":              file("too deep"),
		"artifact/notes/v1/README.md":                   file("no config here"),
		"artifact/.gitkeep":                             file(""),
	}, "builtin")
}

func artifactDir(t *testing.T, layers ...vroot.Fs[vroot.File]) ArtifactDir {
	t.Helper()
	d, err := newResourceDir(layers...).Artifact()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	return d
}

func refs(t *testing.T, d ArtifactDir) []string {
	t.Helper()
	got, err := d.Refs()
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, r := range got {
		s = append(s, r.String())
	}
	return s
}

func openArtifact(d ArtifactDir, ref string) (Artifact, error) {
	r, err := ParseRef(ref)
	if err != nil {
		return Artifact{}, err
	}
	return d.Open(r)
}

func TestArtifactRefsAreTwoLevels(t *testing.T) {
	d := artifactDir(t, builtinArtifacts())

	// group/a holds config.json only one level deeper; notes/v1 has none.
	if got, want := refs(t, d), []string{"podman-static/v1", "podman-static/v2"}; !slices.Equal(got, want) {
		t.Errorf("Refs() = %v, want %v", got, want)
	}
}

func TestArtifactOpenBuiltin(t *testing.T) {
	d := artifactDir(t, builtinArtifacts())

	u, err := openArtifact(d, "podman-static/v1")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{
		"config.json":         "builtin ps v1",
		"overlay/config.json": "not an artifact",
		"overlay/etc/x":       "builtin overlay",
	})
	if u.Layer() != "builtin" {
		t.Errorf("Layer = %q, want builtin", u.Layer())
	}
}

func TestArtifactOpenNotAnArtifact(t *testing.T) {
	d := artifactDir(t, builtinArtifacts())

	for _, ref := range []string{"group/a", "notes/v1", "podman-static/v3", "missing/v1"} {
		if _, err := openArtifact(d, ref); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open(%q): err = %v, want fs.ErrNotExist", ref, err)
		}
	}
	for _, ref := range []string{"", "podman-static", "podman-static/v1/overlay", "../x/y", "/abs/v"} {
		if _, err := openArtifact(d, ref); err == nil {
			t.Errorf("Open(%q) succeeded", ref)
		}
	}
}

func TestArtifactReplacedWholesalePerVariant(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/podman-static/v1/config.json": file("user ps v1")}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	u, err := openArtifact(d, "podman-static/v1")
	if err != nil {
		t.Fatal(err)
	}
	// The builtin overlay must not leak into the replaced artifact.
	assertFiles(t, u.Fs(), map[string]string{"config.json": "user ps v1"})

	other, err := openArtifact(d, "podman-static/v2")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, other.Fs(), map[string]string{"config.json": "builtin ps v2"})
}

func TestArtifactSiblingVariantDoesNotHideLowerVariant(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/podman-static/v3/config.json": file("user ps v3")}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	want := []string{"podman-static/v1", "podman-static/v2", "podman-static/v3"}
	if got := refs(t, d); !slices.Equal(got, want) {
		t.Errorf("Refs() = %v, want %v", got, want)
	}
	for ref, layer := range map[string]string{"podman-static/v1": "builtin", "podman-static/v3": "user"} {
		u, err := openArtifact(d, ref)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if u.Layer() != layer {
			t.Errorf("%s: Layer = %q, want %q", ref, u.Layer(), layer)
		}
	}
}

func TestArtifactLaterLayerWins(t *testing.T) {
	first := vroot.FromIoFs(fstest.MapFS{"artifact/g/a/config.json": file("first")}, "first")
	second := vroot.FromIoFs(fstest.MapFS{
		"artifact/g/a/config.json": file("second"),
		"artifact/g/a/extra":       file("second extra"),
	}, "second")
	d := artifactDir(t, builtinArtifacts(), first, second)

	u, err := openArtifact(d, "g/a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{"config.json": "second", "extra": "second extra"})
}

func TestArtifactUnitWithOnlyFromIsListed(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/podman-static/v9/from": file("podman-static/v1")}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	if got := refs(t, d); !slices.Contains(got, "podman-static/v9") {
		t.Errorf("Refs() = %v, want podman-static/v9", got)
	}
}

func TestArtifactConfigNotRegularIsAnError(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/x/v/config.json/inner": file("")}, "user")
	d := artifactDir(t, user)

	if _, err := openArtifact(d, "x/v"); err == nil {
		t.Error("Open succeeded with config.json as a directory")
	}
	if _, err := d.Refs(); err == nil {
		t.Error("Refs succeeded with config.json as a directory")
	}
}

func TestArtifactDirLayer(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "artifact", "a", "v", "config.json"), "a")
	writeFile(t, filepath.Join(root, "artifact", "a", "README.md"), "beside the variants")
	writeFile(t, filepath.Join(root, "artifact", "file"), "plain file")
	writeFile(t, filepath.Join(root, "artifact", "c", "f"), "plain file in c")
	r, err := Open(fstest.MapFS{}, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)
	d, err := r.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)

	if got := refs(t, d); !slices.Equal(got, []string{"a/v"}) {
		t.Errorf("Refs() = %v, want [a/v]", got)
	}
	// The OS reports a plain file in the middle of a path as ENOTDIR. Both
	// definition levels are checked as dirs first, so a plain file is an error
	// naming the layer, not a missing definition.
	for _, ref := range []string{"file/x", "c/f"} {
		if _, err := openArtifact(d, ref); err == nil || errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), root) {
			t.Errorf("Open(%q): err = %v, want a non-ErrNotExist error naming %s", ref, err, root)
		}
	}
}

func TestArtifactDirectoryWithoutConfigShadows(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/podman-static/v1/README": file("draft")}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	_, err := openArtifact(d, "podman-static/v1")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	if !strings.Contains(err.Error(), "shadowed by a directory without config.json or from in layer user") {
		t.Errorf("err = %v, want it to name the shadowing layer", err)
	}
	if got, want := refs(t, d), []string{"podman-static/v2"}; !slices.Equal(got, want) {
		t.Errorf("Refs() = %v, want %v", got, want)
	}
}

func TestArtifactEmptyDirShadowsNothing(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{
		"artifact/podman-static/v1": dir(),
		"artifact/other":            dir(),
	}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	if _, err := openArtifact(d, "podman-static/v1"); err != nil {
		t.Errorf("podman-static/v1: %v", err)
	}
}

func TestArtifactNonDirectoryUnitIsAnError(t *testing.T) {
	for name, path := range map[string]string{
		"variant": "artifact/podman-static/v1",
		"name":    "artifact/podman-static",
	} {
		t.Run(name, func(t *testing.T) {
			user := vroot.FromIoFs(fstest.MapFS{path: file("oops")}, "user")
			d := artifactDir(t, builtinArtifacts(), user)

			if _, err := openArtifact(d, "podman-static/v1"); err == nil || errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Open: err = %v, want a non-ErrNotExist error", err)
			}
			if _, err := d.Refs(); err == nil {
				t.Error("Refs succeeded with a plain file over a definition dir")
			}
		})
	}
}

func TestOpenTwoDirLayers(t *testing.T) {
	builtin := fstest.MapFS{
		"artifact/ps/v/config.json": file("builtin"),
		"artifact/ps/v/overlay/etc": file("builtin"),
		"machine/unit/u/v/etc/x":    file("builtin"),
	}
	low := t.TempDir()
	high := t.TempDir()
	writeFile(t, filepath.Join(low, "artifact", "ps", "v", "config.json"), "low")
	writeFile(t, filepath.Join(high, "artifact", "ps", "v", "config.json"), "high")
	writeFile(t, filepath.Join(high, "artifact", "ps", "v", "overlay", "x"), "high")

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
	ps, err := openArtifact(artifacts, "ps/v")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, ps.Fs(), map[string]string{"config.json": "high", "overlay/x": "high"})

	units, err := r.MachineUnit()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, units)
	u, err := units.Open(Ref{"u", "v"})
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{"etc/x": "builtin"})
}

// assertFiles checks that fsys holds exactly the regular files in want, with
// their content.
func assertFiles(t *testing.T, fsys fs.FS, want map[string]string) {
	t.Helper()
	var got []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			got = append(got, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking: %v", err)
	}
	slices.Sort(got)
	wantNames := slices.Sorted(maps.Keys(want))
	if !slices.Equal(got, wantNames) {
		t.Fatalf("files = %v, want %v", got, wantNames)
	}
	for name, content := range want {
		if got := readString(t, fsys, name); got != content {
			t.Errorf("%s = %q, want %q", name, got, content)
		}
	}
}

func openBuiltinArtifact(t *testing.T, ref string) Artifact {
	t.Helper()
	r, err := Open(buildingsite.Resource(), nil)
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)
	d, err := r.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	a, err := openArtifact(d, ref)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestArtifactConfigJsonBuiltin(t *testing.T) {
	a := openBuiltinArtifact(t, "podman-static/v6.1.2")

	cfg, err := a.ConfigJson()
	if err != nil {
		t.Fatal(err)
	}
	oci, ok := cfg.Value().(configjson.OciArtifact)
	if !ok {
		t.Fatalf("config.json holds %T, want OciArtifact", cfg.Value())
	}
	if r, ok := oci.Runner.Value().(configjson.LimaRunner); !ok || r.Profile != "lima.yaml" || r.Script != "build.sh" {
		t.Errorf("runner = %+v", oci.Runner.Value())
	}
	if err := oci.CheckFiles(a.Fs()); err != nil {
		t.Errorf("CheckFiles: %v", err)
	}

	f, err := a.ConfigJsonRaw()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if want := readString(t, a.Fs(), "config.json"); string(raw) != want {
		t.Errorf("ConfigJsonRaw = %q, want %q", raw, want)
	}
}

func TestArtifactConfigJsonErrorsNameTheLayer(t *testing.T) {
	d := artifactDir(t, builtinArtifacts())
	a, err := openArtifact(d, "podman-static/v1")
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's config.json is not JSON.
	if _, err := a.ConfigJson(); err == nil || !strings.Contains(err.Error(), "artifact podman-static/v1: config.json in layer builtin") {
		t.Errorf("err = %v, want a parse error naming the artifact, config.json and layer builtin", err)
	}
}

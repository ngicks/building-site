package resourcedir

import (
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"

	buildingsite "github.com/ngicks/building-site/builder"
	"github.com/ngicks/building-site/builder/internal/artifact"
)

func file(content string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(content)}
}

func dir() *fstest.MapFile {
	return &fstest.MapFile{Mode: fs.ModeDir | 0o755}
}

func builtinArtifacts() vroot.Fs[vroot.File] {
	return vroot.FromIoFs(fstest.MapFS{
		"artifact/podman-static/config.json":         file("builtin ps"),
		"artifact/podman-static/overlay/config.json": file("not an artifact"),
		"artifact/podman-static/overlay/etc/x":       file("builtin overlay"),
		"artifact/group/a/config.json":               file("builtin group/a"),
		"artifact/group/b/sub/config.json":           file("builtin group/b/sub"),
		"artifact/notes/README.md":                   file("no config here"),
		"artifact/.gitkeep":                          file(""),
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

func names(t *testing.T, d ArtifactDir) []string {
	t.Helper()
	got, err := d.Names()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestArtifactNamesFollowLeafRuleAndNesting(t *testing.T) {
	d := artifactDir(t, builtinArtifacts())

	// podman-static/overlay is inside podman-static; notes has no config.json.
	if got, want := names(t, d), []string{"group/a", "group/b/sub", "podman-static"}; !slices.Equal(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
}

func TestArtifactOpenBuiltin(t *testing.T) {
	d := artifactDir(t, builtinArtifacts())

	u, err := d.Open("podman-static")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{
		"config.json":         "builtin ps",
		"overlay/config.json": "not an artifact",
		"overlay/etc/x":       "builtin overlay",
	})
	if u.Layer() != "builtin" {
		t.Errorf("Layer = %q, want builtin", u.Layer())
	}

	nested, err := d.Open("group/b/sub")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, nested.Fs(), map[string]string{"config.json": "builtin group/b/sub"})
}

func TestArtifactOpenNotAnArtifact(t *testing.T) {
	d := artifactDir(t, builtinArtifacts())

	for _, name := range []string{
		"podman-static/overlay", // inside another artifact
		"notes",                 // no config.json
		"group",                 // only descendants have config.json
		"group/b",
		"missing",
	} {
		if _, err := d.Open(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open(%q): err = %v, want fs.ErrNotExist", name, err)
		}
	}
	for _, name := range []string{"", ".", "../x", "/abs", "a//b"} {
		if _, err := d.Open(name); err == nil {
			t.Errorf("Open(%q) succeeded", name)
		}
	}
}

func TestArtifactReplacedWholesalePerName(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/podman-static/config.json": file("user ps")}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	u, err := d.Open("podman-static")
	if err != nil {
		t.Fatal(err)
	}
	// The builtin overlay must not leak into the replaced artifact.
	assertFiles(t, u.Fs(), map[string]string{"config.json": "user ps"})

	other, err := d.Open("group/a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, other.Fs(), map[string]string{"config.json": "builtin group/a"})
}

func TestArtifactLaterLayerWins(t *testing.T) {
	first := vroot.FromIoFs(fstest.MapFS{"artifact/group/a/config.json": file("first")}, "first")
	second := vroot.FromIoFs(fstest.MapFS{
		"artifact/group/a/config.json": file("second"),
		"artifact/group/a/extra":       file("second extra"),
	}, "second")
	d := artifactDir(t, builtinArtifacts(), first, second)

	u, err := d.Open("group/a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{"config.json": "second", "extra": "second extra"})
}

func TestArtifactLayerAddsNames(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{
		"artifact/mine/config.json":       file("mine"),
		"artifact/mine/inner/config.json": file("inside mine"),
		"artifact/other/x/config.json":    file("user other/x"),
	}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	want := []string{"group/a", "group/b/sub", "mine", "other/x", "podman-static"}
	if got := names(t, d); !slices.Equal(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
	if _, err := d.Open("mine/inner"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("mine/inner: err = %v, want fs.ErrNotExist", err)
	}
	if _, err := d.Open("other/x"); err != nil {
		t.Errorf("other/x: %v", err)
	}
}

func TestArtifactConfigNotRegularIsAnError(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/x/config.json/inner": file("")}, "user")
	d := artifactDir(t, user)

	if _, err := d.Open("x"); err == nil {
		t.Error("Open succeeded with config.json as a directory")
	}
	if _, err := d.Names(); err == nil {
		t.Error("Names succeeded with config.json as a directory")
	}
}

func TestArtifactDirLayer(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "artifact", "a", "config.json"), "a")
	writeFile(t, filepath.Join(root, "artifact", "a", "b", "config.json"), "inside a")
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

	if got := names(t, d); !slices.Equal(got, []string{"a"}) {
		t.Errorf("Names() = %v, want [a]", got)
	}
	if _, err := d.Open("file/x"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open under a plain unit file: err = %v, want a non-ErrNotExist error", err)
	}
	// The OS reports a plain file in the middle of a path as ENOTDIR, not as
	// fs.ErrNotExist.
	if _, err := d.Open("c/f/x"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open under a plain file inside a unit: err = %v, want fs.ErrNotExist", err)
	}
}

func TestArtifactDirectoryWithoutConfigShadows(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/podman-static/README": file("draft")}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	_, err := d.Open("podman-static")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	if !strings.Contains(err.Error(), "shadowed by a directory without config.json in layer user") {
		t.Errorf("err = %v, want it to name the shadowing layer", err)
	}
	if got, want := names(t, d), []string{"group/a", "group/b/sub"}; !slices.Equal(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
}

func TestArtifactNestedAdditionHidesWholeUnit(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{
		"artifact/podman-static/bar/config.json": file("user bar"),
		"artifact/group/c/config.json":           file("user group/c"),
	}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	if got, want := names(t, d), []string{"group/c", "podman-static/bar"}; !slices.Equal(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
	for _, name := range []string{"podman-static", "podman-static/overlay", "group/a", "group/b/sub"} {
		if _, err := d.Open(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open(%q): err = %v, want fs.ErrNotExist", name, err)
		}
	}
	u, err := d.Open("podman-static/bar")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{"config.json": "user bar"})
}

func TestArtifactEmptyDirShadowsNothing(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{
		"artifact/podman-static": dir(),
		"artifact/group/a":       dir(),
	}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	if _, err := d.Open("podman-static"); err != nil {
		t.Errorf("podman-static: %v", err)
	}
	// artifact/group is not empty in the user layer: it holds the empty a/.
	if _, err := d.Open("group/a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("group/a: err = %v, want fs.ErrNotExist", err)
	}
}

func TestArtifactNonDirectoryUnitIsAnError(t *testing.T) {
	user := vroot.FromIoFs(fstest.MapFS{"artifact/podman-static": file("oops")}, "user")
	d := artifactDir(t, builtinArtifacts(), user)

	if _, err := d.Open("podman-static"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open: err = %v, want a non-ErrNotExist error", err)
	}
	if _, err := d.Names(); err == nil {
		t.Error("Names succeeded with a plain file over a unit dir")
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

func TestArtifactConfigJsonBuiltin(t *testing.T) {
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
	a, err := d.Open("podman-static")
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := a.ConfigJson()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Runner.Type != artifact.RunnerLima || cfg.Runner.Lima.Profile != "lima.yaml" {
		t.Errorf("runner = %+v", cfg.Runner)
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
	a, err := d.Open("podman-static")
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's config.json is not JSON.
	if _, err := a.ConfigJson(); err == nil || !strings.Contains(err.Error(), "artifact podman-static: config.json in layer builtin") {
		t.Errorf("err = %v, want a parse error naming the artifact, config.json and layer builtin", err)
	}
}

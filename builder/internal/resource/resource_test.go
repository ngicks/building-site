package resource

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

func file(content string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(content)}
}

func dir() *fstest.MapFile {
	return &fstest.MapFile{Mode: fs.ModeDir | 0o755}
}

func builtin() fstest.MapFS {
	return fstest.MapFS{
		"artifact/podman-static/config.json":         file("builtin ps"),
		"artifact/podman-static/overlay/config.json": file("not an artifact"),
		"artifact/podman-static/overlay/etc/x":       file("builtin overlay"),
		"artifact/group/a/config.json":               file("builtin group/a"),
		"artifact/group/b/sub/config.json":           file("builtin group/b/sub"),
		"artifact/notes/README.md":                   file("no config here"),
		"builder/vm.yaml":                            file("builtin builder"),
		"machine/.gitkeep":                           file(""),
		"machine/dev/a.yaml":                         file("builtin dev a"),
		"machine/dev/b.yaml":                         file("builtin dev b"),
		"machine/ci/a.yaml":                          file("builtin ci a"),
		"automation/.gitkeep":                        file(""),
	}
}

// listFiles returns every regular file path in fsys, sorted.
func listFiles(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	var files []string
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking: %v", err)
	}
	slices.Sort(files)
	return files
}

func readFile(t *testing.T, fsys fs.FS, name string) string {
	t.Helper()
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	return string(b)
}

func assertFiles(t *testing.T, fsys fs.FS, want map[string]string) {
	t.Helper()
	wantNames := make([]string, 0, len(want))
	for name := range want {
		wantNames = append(wantNames, name)
	}
	slices.Sort(wantNames)
	if got := listFiles(t, fsys); !slices.Equal(got, wantNames) {
		t.Fatalf("files = %v, want %v", got, wantNames)
	}
	for name, content := range want {
		if got := readFile(t, fsys, name); got != content {
			t.Errorf("%s = %q, want %q", name, got, content)
		}
	}
}

func TestBuilder_layerReplacesWholesale(t *testing.T) {
	user := fstest.MapFS{"builder/other.yaml": file("user builder")}

	got, err := New(builtin()).Builder()
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, got, map[string]string{"vm.yaml": "builtin builder"})

	got, err = New(builtin(), user).Builder()
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, got, map[string]string{"other.yaml": "user builder"})
}

func TestBuilder_independentOfArtifacts(t *testing.T) {
	user := fstest.MapFS{"artifact/podman-static/config.json": file("user ps")}
	got, err := New(builtin(), user).Builder()
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, got, map[string]string{"vm.yaml": "builtin builder"})
}

func TestMachine_replacedPerName(t *testing.T) {
	user := fstest.MapFS{
		"machine/dev/c.yaml": file("user dev c"),
	}
	s := New(builtin(), user)

	dev, err := s.Machine("dev")
	if err != nil {
		t.Fatal(err)
	}
	// builtin dev/a.yaml and dev/b.yaml must not be merged in.
	assertFiles(t, dev, map[string]string{"c.yaml": "user dev c"})

	ci, err := s.Machine("ci")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, ci, map[string]string{"a.yaml": "builtin ci a"})
}

func TestMachine_layerAddsNewName(t *testing.T) {
	user := fstest.MapFS{"machine/prod/a.yaml": file("user prod a")}
	s := New(builtin(), user)

	prod, err := s.Machine("prod")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, prod, map[string]string{"a.yaml": "user prod a"})

	names, err := s.Machines()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ci", "dev", "prod"}; !slices.Equal(names, want) {
		t.Errorf("Machines() = %v, want %v", names, want)
	}
}

func TestMachine_laterLayerWins(t *testing.T) {
	first := fstest.MapFS{"machine/dev/a.yaml": file("first")}
	second := fstest.MapFS{"machine/dev/z.yaml": file("second")}
	dev, err := New(builtin(), first, second).Machine("dev")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, dev, map[string]string{"z.yaml": "second"})
}

func TestMachine_missing(t *testing.T) {
	_, err := New(builtin()).Machine("nope")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestMachine_notDirectory(t *testing.T) {
	if _, err := New(builtin()).Machine(".gitkeep"); err == nil {
		t.Fatal("want error for a plain file under machine/")
	}
}

func TestMachine_invalidName(t *testing.T) {
	for _, name := range []string{"", ".", "..", "dev/a.yaml", "../artifact", "/abs"} {
		if _, err := New(builtin()).Machine(name); err == nil {
			t.Errorf("Machine(%q): want error", name)
		}
	}
}

func TestMachines_ignoresFilesAndDeduplicates(t *testing.T) {
	user := fstest.MapFS{
		"machine/dev/a.yaml": file(""),
		"machine/README.md":  file(""),
	}
	names, err := New(builtin(), user).Machines()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ci", "dev"}; !slices.Equal(names, want) {
		t.Errorf("Machines() = %v, want %v", names, want)
	}
}

func TestMachines_none(t *testing.T) {
	names, err := New(fstest.MapFS{"machine/.gitkeep": file("")}, fstest.MapFS{}).Machines()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Errorf("Machines() = %v, want none", names)
	}
}

func TestOpen_dirLayers(t *testing.T) {
	low := t.TempDir()
	high := t.TempDir()
	writeFile(t, filepath.Join(low, "artifact", "podman-static", "config.json"), "low ps")
	writeFile(t, filepath.Join(low, "machine", "dev", "a.yaml"), "low dev")
	writeFile(t, filepath.Join(high, "artifact", "podman-static", "config.json"), "high ps")
	writeFile(t, filepath.Join(high, "artifact", "podman-static", "overlay", "x"), "high overlay")
	writeFile(t, filepath.Join(high, "machine", "qa", "a.yaml"), "high qa")

	s, err := Open(builtin(), []string{low, high})
	if err != nil {
		t.Fatal(err)
	}

	ps, err := s.Artifact("podman-static")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, ps, map[string]string{"config.json": "high ps", "overlay/x": "high overlay"})

	dev, err := s.Machine("dev")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, dev, map[string]string{"a.yaml": "low dev"})

	builder, err := s.Builder()
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, builder, map[string]string{"vm.yaml": "builtin builder"})

	names, err := s.Machines()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ci", "dev", "qa"}; !slices.Equal(names, want) {
		t.Errorf("Machines() = %v, want %v", names, want)
	}
}

func TestOpen_missingDir(t *testing.T) {
	_, err := Open(builtin(), []string{filepath.Join(t.TempDir(), "nope")})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

func TestOpen_notDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	writeFile(t, path, "")
	if _, err := Open(builtin(), []string{path}); err == nil {
		t.Fatal("want error for a file passed as resource dir")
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

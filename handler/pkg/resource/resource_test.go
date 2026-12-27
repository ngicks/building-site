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

func builtin() fstest.MapFS {
	return fstest.MapFS{
		"kind/a/kind.yaml":  file("builtin a"),
		"kind/a/helper.txt": file("builtin helper"),
		"kind/b/kind.yaml":  file("builtin b"),
		"kind/README.md":    file("not a kind"),
		"other/x/kind.yaml": file("ignored"),
	}
}

func files(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		got[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func assertFiles(t *testing.T, fsys fs.FS, want map[string]string) {
	t.Helper()
	got := files(t, fsys)
	if len(got) != len(want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestKind_builtin(t *testing.T) {
	a, err := New(builtin()).Kind("a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, a, map[string]string{"kind.yaml": "builtin a", "helper.txt": "builtin helper"})
}

func TestKind_replacedWholesalePerName(t *testing.T) {
	user := fstest.MapFS{"kind/a/kind.yaml": file("user a")}
	s := New(builtin(), user)

	a, err := s.Kind("a")
	if err != nil {
		t.Fatal(err)
	}
	// builtin helper.txt must not leak into the replaced kind.
	assertFiles(t, a, map[string]string{"kind.yaml": "user a"})

	b, err := s.Kind("b")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, b, map[string]string{"kind.yaml": "builtin b"})
}

func TestKind_laterLayerWins(t *testing.T) {
	first := fstest.MapFS{"kind/a/kind.yaml": file("first")}
	second := fstest.MapFS{"kind/a/kind.yaml": file("second"), "kind/a/other.yaml": file("second other")}
	third := fstest.MapFS{"kind/b/kind.yaml": file("third b")}
	a, err := New(builtin(), first, second, third).Kind("a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, a, map[string]string{"kind.yaml": "second", "other.yaml": "second other"})
}

func TestKind_layerAddsKind(t *testing.T) {
	user := fstest.MapFS{"kind/c/kind.yaml": file("user c")}
	s := New(builtin(), user)
	c, err := s.Kind("c")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, c, map[string]string{"kind.yaml": "user c"})

	names, err := s.Kinds()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b", "c"}; !slices.Equal(names, want) {
		t.Errorf("Kinds() = %v, want %v", names, want)
	}
}

func TestKind_errors(t *testing.T) {
	s := New(builtin(), fstest.MapFS{"kind/b": file("not a dir")})
	if _, err := s.Kind("nope"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unknown kind: err = %v, want fs.ErrNotExist", err)
	}
	if _, err := s.Kind("b"); err == nil {
		t.Error("non-directory kind entry: want error")
	}
	for _, name := range []string{"", ".", "..", "a/kind.yaml", "../other"} {
		if _, err := s.Kind(name); err == nil {
			t.Errorf("Kind(%q): want error", name)
		}
	}
}

func TestKinds_onlyDirectories(t *testing.T) {
	names, err := New(builtin(), fstest.MapFS{}).Kinds()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b"}; !slices.Equal(names, want) {
		t.Errorf("Kinds() = %v, want %v", names, want)
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "kind", "a", "kind.yaml")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("dir a"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(builtin(), []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Kind("a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, a, map[string]string{"kind.yaml": "dir a"})

	if _, err := Open(builtin(), []string{filepath.Join(dir, "missing")}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing dir: err = %v, want fs.ErrNotExist", err)
	}
	if _, err := Open(builtin(), []string{p}); err == nil {
		t.Error("file as resource dir: want error")
	}
}

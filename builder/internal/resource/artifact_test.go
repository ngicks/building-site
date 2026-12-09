package resource

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

func TestArtifacts_leafRuleAndNesting(t *testing.T) {
	names, err := New(builtin()).Artifacts()
	if err != nil {
		t.Fatal(err)
	}
	// podman-static/overlay is inside podman-static; notes has no config.json.
	if want := []string{"group/a", "group/b/sub", "podman-static"}; !slices.Equal(names, want) {
		t.Errorf("Artifacts() = %v, want %v", names, want)
	}
}

func TestArtifact_builtin(t *testing.T) {
	got, err := New(builtin()).Artifact("podman-static")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, got, map[string]string{
		"config.json":         "builtin ps",
		"overlay/config.json": "not an artifact",
		"overlay/etc/x":       "builtin overlay",
	})

	nested, err := New(builtin()).Artifact("group/b/sub")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, nested, map[string]string{"config.json": "builtin group/b/sub"})
}

func TestArtifact_notAnArtifact(t *testing.T) {
	s := New(builtin())
	for _, name := range []string{
		"podman-static/overlay", // inside another artifact
		"notes",                 // no config.json
		"group",                 // only descendants have config.json
		"group/b",
		"missing",
	} {
		if _, err := s.Artifact(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Artifact(%q): err = %v, want fs.ErrNotExist", name, err)
		}
	}
	for _, name := range []string{"", ".", "../x", "/abs", "a//b"} {
		if _, err := s.Artifact(name); err == nil {
			t.Errorf("Artifact(%q): want error", name)
		}
	}
}

func TestArtifact_replacedWholesalePerName(t *testing.T) {
	user := fstest.MapFS{"artifact/podman-static/config.json": file("user ps")}
	s := New(builtin(), user)

	got, err := s.Artifact("podman-static")
	if err != nil {
		t.Fatal(err)
	}
	// The builtin overlay must not leak into the replaced artifact.
	assertFiles(t, got, map[string]string{"config.json": "user ps"})

	other, err := s.Artifact("group/a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, other, map[string]string{"config.json": "builtin group/a"})
}

func TestArtifact_laterLayerWins(t *testing.T) {
	first := fstest.MapFS{"artifact/group/a/config.json": file("first")}
	second := fstest.MapFS{
		"artifact/group/a/config.json": file("second"),
		"artifact/group/a/extra":       file("second extra"),
	}
	got, err := New(builtin(), first, second).Artifact("group/a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, got, map[string]string{"config.json": "second", "extra": "second extra"})
}

func TestArtifact_layerAddsNames(t *testing.T) {
	user := fstest.MapFS{
		"artifact/mine/config.json":       file("mine"),
		"artifact/mine/inner/config.json": file("inside mine"),
		"artifact/other/x/config.json":    file("user other/x"),
	}
	s := New(builtin(), user)
	names, err := s.Artifacts()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"group/a", "group/b/sub", "mine", "other/x", "podman-static"}
	if !slices.Equal(names, want) {
		t.Errorf("Artifacts() = %v, want %v", names, want)
	}
	if _, err := s.Artifact("mine/inner"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("mine/inner: err = %v, want fs.ErrNotExist", err)
	}
	if _, err := s.Artifact("other/x"); err != nil {
		t.Errorf("other/x: %v", err)
	}
}

func TestArtifact_configNotRegular(t *testing.T) {
	user := fstest.MapFS{"artifact/x/config.json/inner": file("")}
	if _, err := New(user).Artifact("x"); err == nil {
		t.Error("want error when config.json is a directory")
	}
	if _, err := New(user).Artifacts(); err == nil {
		t.Error("Artifacts: want error when config.json is a directory")
	}
}

func TestArtifacts_dirLayer(t *testing.T) {
	d := t.TempDir()
	writeFile(t, filepath.Join(d, "artifact", "a", "config.json"), "a")
	writeFile(t, filepath.Join(d, "artifact", "a", "b", "config.json"), "inside a")
	writeFile(t, filepath.Join(d, "artifact", "file"), "plain file")
	s, err := Open(fstest.MapFS{}, []string{d})
	if err != nil {
		t.Fatal(err)
	}
	names, err := s.Artifacts()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"a"}) {
		t.Errorf("Artifacts() = %v, want [a]", names)
	}
	if _, err := s.Artifact("file/x"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Artifact under a plain file: err = %v, want a non-ErrNotExist error", err)
	}
}

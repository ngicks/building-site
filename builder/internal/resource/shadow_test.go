package resource

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestArtifact_directoryWithoutConfigShadows(t *testing.T) {
	user := fstest.MapFS{"artifact/podman-static/README": file("draft")}
	s := New(builtin(), user)
	_, err := s.Artifact("podman-static")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	if !strings.Contains(err.Error(), "shadowed by a directory without config.json in layer #1") {
		t.Errorf("err = %v, want it to name the shadowing layer", err)
	}
	names, err := s.Artifacts()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"group/a", "group/b/sub"}; !slices.Equal(names, want) {
		t.Errorf("Artifacts() = %v, want %v", names, want)
	}
}

func TestArtifact_nestedAdditionHidesWholeUnit(t *testing.T) {
	user := fstest.MapFS{
		"artifact/podman-static/bar/config.json": file("user bar"),
		"artifact/group/c/config.json":           file("user group/c"),
	}
	s := New(builtin(), user)
	names, err := s.Artifacts()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"group/c", "podman-static/bar"}; !slices.Equal(names, want) {
		t.Errorf("Artifacts() = %v, want %v", names, want)
	}
	for _, name := range []string{"podman-static", "podman-static/overlay", "group/a", "group/b/sub"} {
		if _, err := s.Artifact(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Artifact(%q): err = %v, want fs.ErrNotExist", name, err)
		}
	}
	got, err := s.Artifact("podman-static/bar")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, got, map[string]string{"config.json": "user bar"})
}

func TestArtifact_emptyDirectoryShadowsNothing(t *testing.T) {
	user := fstest.MapFS{"artifact/podman-static": dir(), "artifact/group/a": dir()}
	s := New(builtin(), user)
	if _, err := s.Artifact("podman-static"); err != nil {
		t.Errorf("podman-static: %v", err)
	}
	// artifact/group is not empty in the user layer: it holds the empty a/.
	if _, err := s.Artifact("group/a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("group/a: err = %v, want fs.ErrNotExist", err)
	}
}

func TestArtifact_nonDirectoryUnitIsAnError(t *testing.T) {
	s := New(builtin(), fstest.MapFS{"artifact/podman-static": file("oops")})
	if _, err := s.Artifact("podman-static"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Artifact: err = %v, want a non-ErrNotExist error", err)
	}
	if _, err := s.Artifacts(); err == nil {
		t.Error("Artifacts: want error")
	}
}

func TestMachine_emptyDirectoryShadowsNothing(t *testing.T) {
	user := fstest.MapFS{"machine/dev": dir(), "machine/empty": dir()}
	s := New(builtin(), user)
	dev, err := s.Machine("dev")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, dev, map[string]string{"a.yaml": "builtin dev a", "b.yaml": "builtin dev b"})
	if _, err := s.Machine("empty"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("empty: err = %v, want fs.ErrNotExist", err)
	}
	names, err := s.Machines()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ci", "dev"}; !slices.Equal(names, want) {
		t.Errorf("Machines() = %v, want %v", names, want)
	}
}

func TestBuilder_emptyDirectoryShadowsNothing(t *testing.T) {
	got, err := New(builtin(), fstest.MapFS{"builder": dir()}).Builder()
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, got, map[string]string{"vm.yaml": "builtin builder"})

	if _, err := New(fstest.MapFS{"builder": dir()}).Builder(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("only empty builder/: err = %v, want fs.ErrNotExist", err)
	}
	if _, err := New(builtin(), fstest.MapFS{"builder": file("x")}).Builder(); err == nil {
		t.Error("builder/ as a file: want error")
	}
}

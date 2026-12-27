package resource

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestKind_directoryWithoutDefinitionShadows(t *testing.T) {
	user := fstest.MapFS{"kind/a/README": file("draft")}
	s := New(builtin(), user)
	_, err := s.Kind("a")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	if !strings.Contains(err.Error(), "shadowed by a directory without kind.yaml in layer #1") {
		t.Errorf("err = %v, want it to name the shadowing layer", err)
	}
	names, err := s.Kinds()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"b"}; !slices.Equal(names, want) {
		t.Errorf("Kinds() = %v, want %v", names, want)
	}
}

func TestKind_emptyDirectoryShadowsNothing(t *testing.T) {
	user := fstest.MapFS{"kind/a": {Mode: fs.ModeDir | 0o755}, "kind/c": {Mode: fs.ModeDir | 0o755}}
	s := New(builtin(), user)
	a, err := s.Kind("a")
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, a, map[string]string{"kind.yaml": "builtin a", "helper.txt": "builtin helper"})
	if _, err := s.Kind("c"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("c: err = %v, want fs.ErrNotExist", err)
	}
	names, err := s.Kinds()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b"}; !slices.Equal(names, want) {
		t.Errorf("Kinds() = %v, want %v", names, want)
	}
}

func TestKinds_nonDirectoryShadowIsAnError(t *testing.T) {
	if _, err := New(builtin(), fstest.MapFS{"kind/a": file("x")}).Kinds(); err == nil {
		t.Error("want error")
	}
}

package service

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ngicks/building-site/builder/internal/resourcedir"
)

func writeLayer(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestBuildArtifactOciImageIsNotImplemented(t *testing.T) {
	layer := writeLayer(t, map[string]string{"artifact/img/v1/config.json": `{"type": "oci-image"}`})
	// An empty PATH proves the error comes before any limactl lookup.
	t.Setenv("PATH", "")

	_, err := BuildArtifact(t.Context(), BuildArtifactOption{ResourceDirs: []string{layer}, Name: "img/v1"})
	if !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("err = %v, want ErrNotImplemented", err)
	}
}

func TestBuildArtifactRejectsBadNames(t *testing.T) {
	for _, name := range []string{"podman-static", "podman-static/v6.1.2/x", ""} {
		if _, err := BuildArtifact(t.Context(), BuildArtifactOption{Name: name}); err == nil {
			t.Errorf("BuildArtifact(%q) succeeded", name)
		}
	}
	if _, err := BuildArtifact(t.Context(), BuildArtifactOption{Name: "none/v1"}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unknown artifact: err = %v, want fs.ErrNotExist", err)
	}
}

func TestListArtifacts(t *testing.T) {
	layer := writeLayer(t, map[string]string{"artifact/img/v1/config.json": `{"type": "oci-image"}`})

	got, err := ListArtifacts([]string{layer})
	if err != nil {
		t.Fatal(err)
	}
	want := []resourcedir.Ref{{Name: "img", Variant: "v1"}, {Name: "podman-static", Variant: "v6.1.2"}}
	if !slices.Equal(got, want) {
		t.Errorf("ListArtifacts = %v, want %v", got, want)
	}
}

func TestBuildArtifactResolvesInheritedVariant(t *testing.T) {
	layer := writeLayer(t, map[string]string{
		"artifact/podman-static/v6.1.3/from":      "podman-static/v6.1.2\n",
		"artifact/podman-static/v6.1.3/lima.yaml": "base: template:docker\n",
	})
	// Without limactl the build stops right after the definition resolved
	// and its files were checked.
	t.Setenv("PATH", "")

	_, err := BuildArtifact(t.Context(), BuildArtifactOption{ResourceDirs: []string{layer}, Name: "podman-static/v6.1.3"})
	if err == nil || !strings.Contains(err.Error(), "limactl not found") {
		t.Fatalf("err = %v, want the limactl lookup to fail", err)
	}
}

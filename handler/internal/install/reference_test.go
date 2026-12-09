package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ngicks/building-site/handler"
	"github.com/ngicks/building-site/handler/internal/kind"
	"github.com/ngicks/building-site/handler/internal/step"
	"github.com/ngicks/building-site/handler/internal/testtar"
	"github.com/ngicks/building-site/handler/internal/tmpl"
)

// additional holds files that the overlay copies verbatim. The former
// tree-wide token replace also expanded two comments in them, so they are
// compared with their source instead of testdata.
const additional = "etc/containers/__additional_podman-in-podman/"

// TestPodmanStaticOverlay_matchesReference renders the built-in overlay and
// compares it with testdata/podman-static-overlay. The testdata is the output
// of the former mechanism, a token replace over the vendored configuration
// with the pairs
//
//	${XDG_DATA_HOME}/podman-dist/current -> <DataDir>/podman-static/current
//	${HOME}                              -> <Home>
//	${XDG_DATA_HOME}                     -> <DataHome>
//
// for the values below. DataDir is deliberately not below DataHome so a mix-up
// of the two shows.
func TestPodmanStaticOverlay_matchesReference(t *testing.T) {
	kindDir, err := fs.Sub(handler.Resource(), "kind/podman-static")
	if err != nil {
		t.Fatal(err)
	}
	def, err := kind.Load("podman-static", kindDir)
	if err != nil {
		t.Fatal(err)
	}
	var overlay *kind.OverlayStep
	for _, s := range def.Steps {
		if s.Overlay != nil {
			overlay = s.Overlay
		}
	}
	if overlay == nil {
		t.Fatal("the built-in kind has no overlay step")
	}

	archive := filepath.Join(t.TempDir(), "a.tar.zst")
	testtar.Write(t, archive, map[string]string{"tag": "v1\n"})
	tree := filepath.Join(t.TempDir(), "t")
	_, err = step.Run(t.Context(), archive, kindDir, []kind.Step{
		{Extract: &kind.ExtractStep{To: tree}},
		{Overlay: overlay},
	}, tmpl.Data{Values: map[string]any{
		"Home":     "/home/u",
		"DataHome": "/xdg/data",
		"DataDir":  "/opt/bs-data",
	}})
	if err != nil {
		t.Fatal(err)
	}

	got := treeFiles(t, os.DirFS(tree))
	delete(got, "tag")
	want := treeFiles(t, os.DirFS("testdata/podman-static-overlay"))
	src, err := fs.Sub(kindDir, overlay.From)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range treeFiles(t, src) {
		if strings.HasPrefix(name, additional) {
			want[name] = content
		}
	}
	for name, w := range want {
		if g, ok := got[name]; !ok {
			t.Errorf("%s is missing", name)
		} else if g != w {
			t.Errorf("%s differs:\n got %q\nwant %q", name, g, w)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is unexpected", name)
		}
	}
}

func treeFiles(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		files[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

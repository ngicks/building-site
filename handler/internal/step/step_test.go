package step

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ngicks/building-site/handler/internal/kind"
	"github.com/ngicks/building-site/handler/internal/testtar"
	"github.com/ngicks/building-site/handler/internal/tmpl"
)

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"etc/**", "etc/a", true},
		{"etc/**", "etc/a/b/c", true},
		{"etc/**", "etc", true},
		{"etc/**", "usr/etc/a", false},
		{"**/*.conf", "a/b/x.conf", true},
		{"**/*.conf", "x.conf", true},
		{"usr/lib/*", "usr/lib/a.service", true},
		{"usr/lib/*", "usr/lib/a.service.d/x.conf", false},
		{"a/**/z", "a/z", true},
		{"a/**/z", "a/b/c/z", true},
		{"a/**/z", "a/b/c/y", false},
		{"a", "a/b", false},
	}
	for _, tc := range cases {
		got, err := matchGlob(tc.pattern, tc.name)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("matchGlob(%q, %q) = %v, want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
	if _, err := matchGlob("[", "a"); err == nil {
		t.Error("want error for a malformed pattern")
	}
}

func data(values map[string]any) tmpl.Data {
	return tmpl.Data{Values: values}
}

func archive(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.tar.zst")
	testtar.Write(t, p, files)
	return p
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func extractTo(to string) kind.Step {
	return kind.Step{Extract: &kind.ExtractStep{To: to}}
}

func TestRun_extractAndDest(t *testing.T) {
	base := t.TempDir()
	a := archive(t, map[string]string{"etc/x": "hello", "tag": "v1\n"})
	dest, err := Run(t.Context(), a, nil, []kind.Step{
		extractTo(base + "/{{ .Version }}"),
		{Replace: &kind.ReplaceStep{
			Glob:  []string{"etc/x"},
			Pairs: []kind.Pair{{From: "hello", To: "{{ .Dest }}"}},
		}},
	}, data(map[string]any{"Version": "v1"}))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(base, "v1")
	if dest != want {
		t.Errorf("dest = %q, want %q", dest, want)
	}
	if got := read(t, filepath.Join(want, "etc/x")); got != want {
		t.Errorf("etc/x = %q, want the final path, not the staging path", got)
	}
	assertOnly(t, base, "v1")
}

func TestRun_replace(t *testing.T) {
	base := t.TempDir()
	a := archive(t, map[string]string{
		"etc/a.conf":     "p=${XDG_DATA_HOME}/old/current\nq=${XDG_DATA_HOME}/x\nr=$XDG_RUNTIME_DIR ${PATH} ${HOME:-/x}\n",
		"etc/sub/b.conf": "h=${HOME}\n",
		"etc/link":       "-> a.conf",
		"usr/u/svc":      "Requires=podman.socket\nExecStart=podman run\nExecStop=/bin/sh -c 'podman stop $(podman ps -q)'\n",
		"usr/u/svc.d/x":  "ExecStart=podman\n",
		"other/c.conf":   "h=${HOME}\n",
	})
	_, err := Run(t.Context(), a, nil, []kind.Step{
		extractTo(base + "/t"),
		{Replace: &kind.ReplaceStep{
			Glob: []string{"etc/**"},
			Pairs: []kind.Pair{
				{From: "${XDG_DATA_HOME}/old/current", To: "/new/current"},
				{From: "${HOME}", To: "{{ .Home }}"},
				{From: "${XDG_DATA_HOME}", To: "/data"},
			},
		}},
		{Replace: &kind.ReplaceStep{
			Glob:  []string{"usr/u/*"},
			Lines: "^Exec(Start|Stop)",
			Pairs: []kind.Pair{{From: "podman", To: "/p/podman"}},
		}},
	}, data(map[string]any{"Home": "/h"}))
	if err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(base, "t")
	for name, want := range map[string]string{
		// The longer pair wins at the same position; tokens other than the
		// listed ones stay.
		"etc/a.conf":     "p=/new/current\nq=/data/x\nr=$XDG_RUNTIME_DIR ${PATH} ${HOME:-/x}\n",
		"etc/sub/b.conf": "h=/h\n",
		"usr/u/svc":      "Requires=podman.socket\nExecStart=/p/podman run\nExecStop=/bin/sh -c '/p/podman stop $(/p/podman ps -q)'\n",
		"usr/u/svc.d/x":  "ExecStart=podman\n",
		"other/c.conf":   "h=${HOME}\n",
	} {
		if got := read(t, filepath.Join(tree, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if target, err := os.Readlink(filepath.Join(tree, "etc/link")); err != nil || target != "a.conf" {
		t.Errorf("etc/link = %q, %v; want untouched symlink", target, err)
	}
	if info, err := os.Stat(filepath.Join(tree, "etc/a.conf")); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("etc/a.conf mode = %v, %v; want 0644 kept", info, err)
	}
}

func TestRun_replaceRejectsEscapingGlob(t *testing.T) {
	a := archive(t, map[string]string{"etc/x": "x"})
	for _, g := range []string{"../x", "/etc/x"} {
		_, err := Run(t.Context(), a, nil, []kind.Step{
			extractTo(t.TempDir() + "/t"),
			{Replace: &kind.ReplaceStep{Glob: []string{g}, Pairs: []kind.Pair{{From: "x", To: "y"}}}},
		}, data(nil))
		if err == nil {
			t.Errorf("glob %q: want error", g)
		}
	}
}

func TestRun_symlink(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "current")
	steps := []kind.Step{
		extractTo(base + "/{{ .Version }}"),
		{Symlink: &kind.SymlinkStep{Path: link, Target: "{{ .Version }}"}},
	}
	for _, v := range []string{"v1", "v2"} {
		if _, err := Run(t.Context(), archive(t, map[string]string{"tag": v}), nil, steps,
			data(map[string]any{"Version": v})); err != nil {
			t.Fatal(err)
		}
		if target, err := os.Readlink(link); err != nil || target != v {
			t.Fatalf("current -> %q, %v; want %s", target, err, v)
		}
		if got := read(t, filepath.Join(link, "tag")); got != v {
			t.Errorf("current/tag = %q, want %s", got, v)
		}
	}
	assertOnly(t, base, "current", "v1", "v2")
}

func TestRun_symlinkRefusesDirectory(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "current"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Run(t.Context(), archive(t, map[string]string{"x": "x"}), nil, []kind.Step{
		{Symlink: &kind.SymlinkStep{Path: base + "/current", Target: "v1"}},
	}, data(nil))
	if err == nil {
		t.Error("want error when the link path is a directory")
	}
}

func TestRun_reinstallReplacesTree(t *testing.T) {
	base := t.TempDir()
	steps := []kind.Step{extractTo(base + "/v1")}
	if _, err := Run(t.Context(), archive(t, map[string]string{"old": "1", "same": "old"}), nil, steps, data(nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), archive(t, map[string]string{"same": "new"}), nil, steps, data(nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "v1/old")); err == nil {
		t.Error("file of the previous install survived")
	}
	if got := read(t, filepath.Join(base, "v1/same")); got != "new" {
		t.Errorf("same = %q, want new", got)
	}
	assertOnly(t, base, "v1")
}

func TestRun_failureLeavesNoPartialTree(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "current")
	good := []kind.Step{
		extractTo(base + "/v1"),
		{Symlink: &kind.SymlinkStep{Path: link, Target: "v1"}},
	}
	if _, err := Run(t.Context(), archive(t, map[string]string{"f": "good"}), nil, good, data(nil)); err != nil {
		t.Fatal(err)
	}

	bad := []kind.Step{
		extractTo(base + "/v1"),
		{Replace: &kind.ReplaceStep{Glob: []string{"f"}, Pairs: []kind.Pair{{From: "x", To: "{{ .Missing }}"}}}},
		{Symlink: &kind.SymlinkStep{Path: link, Target: "v1"}},
	}
	if _, err := Run(t.Context(), archive(t, map[string]string{"f": "bad"}), nil, bad, data(nil)); err == nil {
		t.Fatal("want error from the missing template key")
	}
	if got := read(t, filepath.Join(link, "f")); got != "good" {
		t.Errorf("previous install changed: f = %q", got)
	}
	assertOnly(t, base, "current", "v1")
}

func TestRun_extractFailureCleansStaging(t *testing.T) {
	base := t.TempDir()
	bad := filepath.Join(t.TempDir(), "bad.tar.zst")
	if err := os.WriteFile(bad, []byte("not zstd"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), bad, nil, []kind.Step{extractTo(base + "/v1")}, data(nil)); err == nil {
		t.Fatal("want error")
	}
	assertOnly(t, base)
}

func TestRun_relativePathsRejected(t *testing.T) {
	a := archive(t, map[string]string{"x": "x"})
	for name, steps := range map[string][]kind.Step{
		"extract": {extractTo("rel/v1")},
		"symlink": {{Symlink: &kind.SymlinkStep{Path: "rel/current", Target: "v1"}}},
	} {
		if _, err := Run(t.Context(), a, nil, steps, data(nil)); err == nil {
			t.Errorf("%s: want error for a relative path", name)
		}
	}
}

// assertOnly checks that dir holds exactly names, so no staging, backup or
// temporary link is left behind.
func assertOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("%s holds %v, want %v", dir, got, names)
	}
}

package step

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/ngicks/building-site/handler/internal/kind"
)

func TestRun_remove(t *testing.T) {
	base := t.TempDir()
	a := archive(t, map[string]string{
		"etc/containers/storage.conf.d/00.conf":    "drop-in",
		"etc/containers/containers.conf.d/00.conf": "drop-in",
		"etc/containers/storage.conf":              "keep",
		"etc/containers/old.conf":                  "file match",
		"etc/link":                                 "-> containers/storage.conf",
	})
	_, err := Run(t.Context(), a, nil, []kind.Step{
		extractTo(base + "/t"),
		{Remove: &kind.RemoveStep{Glob: []string{
			"etc/containers/*.conf.d",
			"etc/containers/old.conf",
			"etc/link",
			"no/such/**",
		}}},
	}, data(nil))
	if err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(base, "t")
	for _, gone := range []string{"etc/containers/storage.conf.d", "etc/containers/containers.conf.d", "etc/containers/old.conf", "etc/link"} {
		if _, err := os.Lstat(filepath.Join(tree, gone)); err == nil {
			t.Errorf("%s survived", gone)
		}
	}
	if got := read(t, filepath.Join(tree, "etc/containers/storage.conf")); got != "keep" {
		t.Errorf("link target = %q, want it untouched", got)
	}
}

func TestRun_overlay(t *testing.T) {
	base := t.TempDir()
	a := archive(t, map[string]string{
		"etc/a.conf":    "upstream",
		"etc/linked":    "-> target",
		"etc/target":    "upstream target",
		"etc/untouched": "upstream untouched ${HOME}",
	})
	kindDir := fstest.MapFS{
		"kind.yaml":              {Data: []byte("not copied")},
		"ov/etc/a.conf.tmpl":     {Data: []byte("home={{ .Home }} dest={{ .Dest }} keep=${HOME} $XDG_RUNTIME_DIR")},
		"ov/etc/plain":           {Data: []byte("{{ .Home }} stays")},
		"ov/etc/linked":          {Data: []byte("ours")},
		"ov/etc/new/dir/x.conf":  {Data: []byte("new")},
		"ov/bin/tool":            {Data: []byte("#!/bin/sh"), Mode: 0o555},
		"ov/etc/tmpl.d/v.conf":   {Data: []byte("plain")},
		"ov/etc/empty.d/.keep":   {Data: nil},
		"other/etc/never-copied": {Data: []byte("x")},
	}
	_, err := Run(t.Context(), a, kindDir, []kind.Step{
		extractTo(base + "/t"),
		{Overlay: &kind.OverlayStep{From: "ov"}},
	}, data(map[string]any{"Home": "/h"}))
	if err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(base, "t")
	for name, want := range map[string]string{
		"etc/a.conf":         "home=/h dest=" + tree + " keep=${HOME} $XDG_RUNTIME_DIR",
		"etc/plain":          "{{ .Home }} stays",
		"etc/linked":         "ours",
		"etc/target":         "upstream target",
		"etc/untouched":      "upstream untouched ${HOME}",
		"etc/new/dir/x.conf": "new",
		"bin/tool":           "#!/bin/sh",
		"etc/tmpl.d/v.conf":  "plain",
		"etc/empty.d/.keep":  "",
	} {
		if got := read(t, filepath.Join(tree, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, absent := range []string{"etc/a.conf.tmpl", "kind.yaml", "etc/never-copied"} {
		if _, err := os.Lstat(filepath.Join(tree, absent)); err == nil {
			t.Errorf("%s exists", absent)
		}
	}
	if info, err := os.Lstat(filepath.Join(tree, "etc/linked")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("etc/linked = %v, %v; want the symlink replaced by a regular file", info, err)
	}
	for name, want := range map[string]fs.FileMode{"bin/tool": 0o755, "etc/a.conf": 0o644, "etc/plain": 0o644} {
		if info, err := os.Stat(filepath.Join(tree, name)); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s mode = %v, %v; want %v", name, info, err, want)
		}
	}
}

func TestRun_overlayErrors(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"rendered name collides with file": {"ov/x": {}, "ov/x.tmpl": {}},
		"rendered name collides with dir":  {"ov/x/y": {}, "ov/x.tmpl": {}},
		"bare suffix":                      {"ov/.tmpl": {}},
		"missing template key":             {"ov/x.tmpl": {Data: []byte("{{ .Missing }}")}},
		"bad template":                     {"ov/x.tmpl": {Data: []byte("{{ .Home ")}},
		"non-regular source":               {"ov/link": {Data: []byte("x"), Mode: fs.ModeSymlink}},
		"missing from":                     {"other/x": {}},
	}
	for name, kindDir := range cases {
		base := t.TempDir()
		_, err := Run(t.Context(), archive(t, map[string]string{"x": "upstream"}), kindDir, []kind.Step{
			extractTo(base + "/t"),
			{Overlay: &kind.OverlayStep{From: "ov"}},
		}, data(map[string]any{"Home": "/h"}))
		if err == nil {
			t.Errorf("%s: want error", name)
		}
		assertOnly(t, base)
	}
	_, err := Run(t.Context(), archive(t, map[string]string{"x": "x"}), nil, []kind.Step{
		extractTo(t.TempDir() + "/t"),
		{Overlay: &kind.OverlayStep{From: "ov"}},
	}, data(nil))
	if err == nil {
		t.Error("nil kind dir: want error")
	}
}

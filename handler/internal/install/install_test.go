package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ngicks/building-site/handler"
	"github.com/ngicks/building-site/handler/internal/testtar"
)

type testEnv struct {
	home, data, cache string
}

func newTestEnv(t *testing.T) testEnv {
	t.Helper()
	root := t.TempDir()
	return testEnv{
		home:  filepath.Join(root, "home"),
		data:  filepath.Join(root, "data"),
		cache: filepath.Join(root, "cache"),
	}
}

func (e testEnv) getenv(k string) string {
	return map[string]string{"HOME": e.home, "XDG_DATA_HOME": e.data, "XDG_CACHE_HOME": e.cache}[k]
}

func (e testEnv) outDir() string {
	return filepath.Join(e.cache, "ngicks", "building-site", "podman-static", "out")
}

func (e testEnv) installDir() string {
	return filepath.Join(e.data, "ngicks", "building-site", "podman-static")
}

// podmanTree mirrors the builder's podman-static artifact: upstream's tree
// unmodified plus the stamped tag.
func podmanTree(tag string) map[string]string {
	return map[string]string{
		"tag":                                                         tag + "\n",
		"usr/local/bin/podman":                                        "ELF",
		"etc/containers/policy.json":                                  `{"default":[{"type":"insecureAcceptAnything"}]}`,
		"etc/containers/registries.conf":                              "# upstream ${HOME} ${XDG_DATA_HOME} stay\n",
		"etc/containers/storage.conf":                                 "upstream storage\n",
		"etc/containers/containers.conf":                              "upstream containers\n",
		"etc/containers/storage.conf.d/00-podman-static.conf":         "mount_program = \"/usr/local/bin/fuse-overlayfs\"\n",
		"usr/local/lib/systemd/user/podman.service":                   "[Unit]\nRequires=podman.socket\n[Service]\nExecStart=/usr/local/bin/podman $LOGGING system service\n",
		"usr/local/lib/systemd/user/podman-restart.service":           "[Service]\nExecStart=/usr/local/bin/podman $LOGGING start --all\nExecStop=/bin/sh -c '/usr/local/bin/podman $LOGGING stop $(/usr/local/bin/podman container ls -q)'\n",
		"usr/local/lib/systemd/user-generators/podman-user-generator": "-> ../../../libexec/podman/quadlet",
		"usr/local/share/doc/README":                                  "${HOME} stays",
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// builtinOverlay reads a file of the built-in podman-static overlay.
func builtinOverlay(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(handler.Resource(), "kind/podman-static/overlay/"+name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstall_podmanStaticEndToEnd(t *testing.T) {
	env := newTestEnv(t)
	file := filepath.Join(env.outDir(), "podman-static-v6.1.2-linux-arm64.tar.zst")
	testtar.Write(t, file, podmanTree("v6.1.2"))

	res, err := Install(t.Context(), Option{Kind: "podman-static", File: file, Getenv: env.getenv})
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(env.installDir(), "v6.1.2")
	if res.Kind != "podman-static" || res.Dest != dest || res.File != file {
		t.Errorf("result = %+v", res)
	}

	current := filepath.Join(env.installDir(), "current")
	podman := current + "/usr/local/bin/podman"
	for name, want := range map[string]string{
		"tag":                            "v6.1.2\n",
		"etc/containers/policy.json":     `{"default":[{"type":"insecureAcceptAnything"}]}`,
		"etc/containers/registries.conf": "# upstream ${HOME} ${XDG_DATA_HOME} stay\n",
		"etc/containers/__additional_podman-in-podman/storage.conf":    builtinOverlay(t, "etc/containers/__additional_podman-in-podman/storage.conf"),
		"etc/containers/__additional_podman-in-podman/path.sh":         builtinOverlay(t, "etc/containers/__additional_podman-in-podman/path.sh"),
		"usr/local/lib/systemd/user/podman.service.d/10-path-env.conf": builtinOverlay(t, "usr/local/lib/systemd/user/podman.service.d/10-path-env.conf"),
		"usr/local/lib/systemd/user/podman.service":                    "[Unit]\nRequires=podman.socket\n[Service]\nExecStart=" + podman + " $LOGGING system service\n",
		"usr/local/lib/systemd/user/podman-restart.service":            "[Service]\nExecStart=" + podman + " $LOGGING start --all\nExecStop=/bin/sh -c '" + podman + " $LOGGING stop $(" + podman + " container ls -q)'\n",
		"usr/local/share/doc/README":                                   "${HOME} stays",
	} {
		if got := read(t, filepath.Join(dest, name)); got != want {
			t.Errorf("%s =\n%q\nwant\n%q", name, got, want)
		}
	}
	for name, wants := range map[string][]string{
		"etc/containers/storage.conf": {
			"graphroot = \"" + env.data + "/containers/graphroot\"",
			"mount_program = \"" + current + "/usr/local/bin/fuse-overlayfs\"",
			"runroot = \"$XDG_RUNTIME_DIR/containers/storage\"",
		},
		"etc/containers/containers.conf":   {"conmon_path=[\"" + current + "/usr/local/lib/podman/conmon\"]"},
		"etc/containers/path.sh":           {"_c_bin=" + current + "/usr/local/bin\n", `case ":${PATH}:" in`},
		"etc/environment.d/50-podman.conf": {"PODMAN=" + podman + "\n", ":${PATH}\n"},
	} {
		got := read(t, filepath.Join(dest, name))
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s lacks %q:\n%s", name, want, got)
			}
		}
	}
	if _, err := os.Lstat(filepath.Join(dest, "etc/containers/storage.conf.d")); err == nil {
		t.Error("upstream storage.conf.d survived")
	}
	err = filepath.WalkDir(dest, func(p string, d fs.DirEntry, err error) error {
		if strings.HasSuffix(p, ".tmpl") {
			t.Errorf("template left in the tree: %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(current); err != nil || target != "v6.1.2" {
		t.Errorf("current -> %q, %v", target, err)
	}
	if target, err := os.Readlink(filepath.Join(dest, "usr/local/lib/systemd/user-generators/podman-user-generator")); err != nil ||
		target != "../../../libexec/podman/quadlet" {
		t.Errorf("generator symlink = %q, %v", target, err)
	}
}

func TestInstall_anyLocation(t *testing.T) {
	env := newTestEnv(t)
	file := filepath.Join(t.TempDir(), "podman-static-v3-linux-amd64.tar.zst")
	testtar.Write(t, file, podmanTree("v3"))

	res, err := Install(t.Context(), Option{File: file, Kind: "podman-static", Getenv: env.getenv})
	if err != nil {
		t.Fatal(err)
	}
	if res.Dest != filepath.Join(env.installDir(), "v3") {
		t.Errorf("dest = %s", res.Dest)
	}
}

func TestInstall_explicitKindNameMismatch(t *testing.T) {
	env := newTestEnv(t)
	file := filepath.Join(t.TempDir(), "podman.tar.zst")
	testtar.Write(t, file, podmanTree("v3"))
	_, err := Install(t.Context(), Option{File: file, Kind: "podman-static", Getenv: env.getenv})
	if err == nil || !strings.Contains(err.Error(), "does not match source.name") {
		t.Errorf("err = %v", err)
	}
}

func TestInstall_userLayerReplacesKind(t *testing.T) {
	env := newTestEnv(t)
	layer := t.TempDir()
	writeKind(t, layer, "podman-static", `
source:
  name: '^podman-static-(?P<Version>.+)-linux-(?P<Arch>[a-z0-9]+)\.tar\.zst$'
steps:
  - extract:
      to: '{{ env "TARGET" }}/{{ .Kind }}-{{ .Version }}-{{ .Arch }}'
`)
	target := t.TempDir()
	getenv := func(k string) string {
		if k == "TARGET" {
			return target
		}
		return env.getenv(k)
	}
	file := filepath.Join(env.outDir(), "podman-static-v1-linux-arm64.tar.zst")
	testtar.Write(t, file, podmanTree("v1"))
	res, err := Install(t.Context(), Option{Kind: "podman-static", File: file, ResourceDirs: []string{layer}, Getenv: getenv})
	if err != nil {
		t.Fatal(err)
	}
	if res.Dest != filepath.Join(target, "podman-static-v1-arm64") {
		t.Errorf("dest = %s", res.Dest)
	}
	// The replaced definition has no remove or overlay step.
	if got := read(t, filepath.Join(res.Dest, "etc/containers/storage.conf")); got != "upstream storage\n" {
		t.Errorf("storage.conf was overlaid by the built-in kind: %q", got)
	}
}

func TestInstall_groupShadowingBuiltinField(t *testing.T) {
	env := newTestEnv(t)
	layer := t.TempDir()
	writeKind(t, layer, "bad", `
source:
  name: '^(?P<Home>.+)$'
steps: []
`)
	file := filepath.Join(t.TempDir(), "a")
	testtar.Write(t, file, map[string]string{"x": "x"})
	_, err := Install(t.Context(), Option{File: file, Kind: "bad", ResourceDirs: []string{layer}, Getenv: env.getenv})
	if err == nil || !strings.Contains(err.Error(), "shadows") {
		t.Errorf("err = %v", err)
	}
}

func TestInstall_requiresKindAndFile(t *testing.T) {
	env := newTestEnv(t)
	file := filepath.Join(t.TempDir(), "podman-static-v1-linux-amd64.tar.zst")
	testtar.Write(t, file, podmanTree("v1"))
	for name, opt := range map[string]Option{
		"neither":      {Getenv: env.getenv},
		"no kind":      {File: file, Getenv: env.getenv},
		"no file":      {Kind: "podman-static", Getenv: env.getenv},
		"unknown kind": {Kind: "nope", File: file, Getenv: env.getenv},
		"missing file": {Kind: "podman-static", File: file + ".missing", Getenv: env.getenv},
	} {
		if _, err := Install(t.Context(), opt); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestKinds(t *testing.T) {
	layer := t.TempDir()
	writeKind(t, layer, "extra", "source: {name: x}\n")
	names, err := Kinds([]string{layer})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "extra,podman-static" {
		t.Errorf("Kinds() = %v", names)
	}
}

func writeKind(t *testing.T, layer, name, body string) {
	t.Helper()
	dir := filepath.Join(layer, "kind", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kind.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

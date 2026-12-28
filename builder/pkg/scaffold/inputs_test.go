package scaffold

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/ngicks/building-site/builder/pkg/resourcedir"
)

func tarOf(t *testing.T, trees []tree) sentTar {
	t.Helper()
	var buf bytes.Buffer
	if err := writeTar(&buf, trees); err != nil {
		t.Fatal(err)
	}
	entries, err := readTar(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return sentTar{entries: entries}
}

func TestBuildContextLayout(t *testing.T) {
	const config = `{"type":"bootc","units":["podman/rootful","motd/v1"]}`
	tree := testResources()
	tree[builderDir+resourcedir.MachineProfileConfigJson] = file(config)
	tree[builderDir+"rootfs/etc/x"] = file("rootfs")
	tree["machine/unit/podman/rootful/from"] = file("podman/base")
	tree["machine/unit/podman/rootful/etc/a"] = file("rootful a")
	tree["machine/unit/podman/base/etc/a"] = file("base a")
	tree["machine/unit/podman/base/etc/b"] = file("base b")
	tree["machine/unit/motd/v1/etc/motd"] = file("motd")
	tree["machine/unit/other/v1/etc/other"] = file("not listed")

	got := tarOf(t, testInputs(t, tree).context).files()
	want := map[string]string{
		"config.json":               config,
		"lima.yaml":                 "vmType: qemu\n",
		"Containerfile":             "FROM x\n",
		"rootfs/etc/x":              "rootfs",
		"unit/podman/rootful/etc/a": "rootful a",
		"unit/podman/rootful/etc/b": "base b",
		"unit/motd/v1/etc/motd":     "motd",
	}
	if !maps.Equal(got, want) {
		t.Errorf("build context = %v, want %v", got, want)
	}
}

func TestWriteTarMetadata(t *testing.T) {
	dir := t.TempDir()
	files := filepath.Join(dir, filepath.FromSlash(scaffoldDir), resourcedir.MachineProfileRootfsDir)
	if err := os.MkdirAll(filepath.Join(files, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]fs.FileMode{"etc/tool": 0o750, "etc/secret": 0o400} {
		p := filepath.Join(files, name)
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(files, "etc"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/bin/x", filepath.Join(files, "etc", "link")); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		resourcedir.MachineProfileConfigJson: `{"type":"lima","units":["u/v"]}`,
		resourcedir.MachineProfileLimaYaml:   "vmType: qemu\n",
	} {
		if err := os.WriteFile(filepath.Join(files, "..", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tree := testResources()
	tree["machine/unit/u/v/opt"] = &fstest.MapFile{Mode: fs.ModeDir | 0o755}
	tree["machine/unit/u/v/opt/builtin"] = &fstest.MapFile{Mode: 0o755}

	type entry struct {
		name string
		typ  byte
		mode int64
		link string
	}
	var got []entry
	for _, e := range tarOf(t, testInputs(t, tree, dir).rootfs).entries {
		h := e.header
		got = append(got, entry{h.Name, h.Typeflag, h.Mode, h.Linkname})
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s belongs to %d:%d %q:%q, want root", h.Name, h.Uid, h.Gid, h.Uname, h.Gname)
		}
	}
	want := []entry{
		{"opt/", tar.TypeDir, 0o755, ""},
		{"opt/builtin", tar.TypeReg, 0o755, ""},
		{"etc/", tar.TypeDir, 0o700, ""},
		{"etc/link", tar.TypeSymlink, 0o777, "/usr/bin/x"},
		{"etc/secret", tar.TypeReg, 0o400, ""},
		{"etc/tool", tar.TypeReg, 0o750, ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("entries = %+v, want %+v", got, want)
	}
}

func TestHashCoversEveryInput(t *testing.T) {
	resources := func() fstest.MapFS {
		tree := testResources()
		delete(tree, scaffoldDir+resourcedir.MachineProfileConfigJson)
		tree[scaffoldDir+resourcedir.MachineProfileFromFile] = file("scaffold/base")
		tree["machine/profile/scaffold/base/config.json"] = file(`{"type":"lima","units":["a/v","b/v"]}`)
		tree["machine/profile/scaffold/base/extra"] = file("1")
		tree[scaffoldDir+"rootfs/etc/x"] = file("1")
		tree[builderDir+resourcedir.MachineProfileConfigJson] = file(`{"type":"bootc","units":["c/v"]}`)
		tree[builderDir+"rootfs/etc/x"] = file("1")
		tree["machine/unit/a/v/etc/a"] = file("1")
		tree["machine/unit/b/v/from"] = file("b/base")
		tree["machine/unit/b/base/etc/b"] = file("1")
		tree["machine/unit/c/v/from"] = file("c/base")
		tree["machine/unit/c/base/etc/c"] = file("1")
		tree["machine/unit/unused/v/etc/x"] = file("1")
		return tree
	}
	hash := func(tree fstest.MapFS) string { return hashOf(t, ensureOpt(t, "", tree)) }
	base := hash(resources())
	if again := hash(resources()); again != base {
		t.Fatalf("hash is not stable: %s, then %s", base, again)
	}

	for _, p := range []string{
		scaffoldDir + "lima.yaml",
		scaffoldDir + "rootfs/etc/x",
		"machine/profile/scaffold/base/extra",
		builderDir + "Containerfile",
		builderDir + "lima.yaml",
		builderDir + "rootfs/etc/x",
		"machine/unit/a/v/etc/a",
		"machine/unit/b/base/etc/b",
		"machine/unit/c/base/etc/c",
	} {
		tree := resources()
		tree[p] = file("changed")
		if hash(tree) == base {
			t.Errorf("an edit to %s left the hash unchanged", p)
		}
	}

	tree := resources()
	tree["machine/profile/scaffold/base/config.json"] = file(`{"type":"lima","units":["b/v","a/v"]}`)
	if hash(tree) == base {
		t.Error("a new unit order left the hash unchanged")
	}
	tree = resources()
	tree["machine/unit/unused/v/etc/x"] = file("changed")
	if hash(tree) != base {
		t.Error("an edit to a unit no machine lists changed the hash")
	}
}

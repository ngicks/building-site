package resourcedir

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"

	buildingsite "github.com/ngicks/building-site/builder"
)

func machineFrom(t *testing.T, limaYaml string) MachineProfile {
	t.Helper()
	r := newResourceDir(vroot.FromIoFs(fstest.MapFS{
		"machine/profile/m/v/config.json": file(limaConfig),
		"machine/profile/m/v/lima.yaml":   file(limaYaml),
	}, "test"))
	m, err := openMachine(t, r, "m/v")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func limaYamlOf(t *testing.T, body string) LimaYaml {
	t.Helper()
	y, err := machineFrom(t, body).LimaYaml()
	if err != nil {
		t.Fatal(err)
	}
	return y
}

func TestMachineLimaYamlParsesModelledKeys(t *testing.T) {
	y := limaYamlOf(t, `
minimumLimaVersion: 2.0.0
base: template:_images/fedora-45
vmType: qemu
arch: aarch64
cpus: 4
memory: 4GiB
disk: 20GiB
images:
- location: /base.qcow2
  arch: aarch64
  digest: sha256:x
mounts:
- location: /host
  mountPoint: /guest
  writable: true
additionalDisks:
- data
- name: other
  format: true
  fsType: ext4
  mountPoint: /var/lib/containers
containerd:
  system: false
  user: false
provision:
- mode: system
  script: echo hi
`)
	if y.MinimumLimaVersion != "2.0.0" || y.VmType != "qemu" || y.Arch != "aarch64" ||
		y.Cpus == nil || *y.Cpus != 4 || y.Memory != "4GiB" || y.Disk != "20GiB" {
		t.Errorf("scalars = %+v", y)
	}
	if want := (LimaBase{{Url: "template:_images/fedora-45"}}); !slices.EqualFunc(y.Base, want, sameLocator) {
		t.Errorf("base = %+v, want %+v", y.Base, want)
	}
	if len(y.Images) != 1 || y.Images[0].Location != "/base.qcow2" || y.Images[0].Arch != "aarch64" || y.Images[0].Digest != "sha256:x" {
		t.Errorf("images = %+v", y.Images)
	}
	if len(y.Mounts) != 1 || y.Mounts[0].MountPoint != "/guest" || y.Mounts[0].Writable == nil || !*y.Mounts[0].Writable {
		t.Errorf("mounts = %+v", y.Mounts)
	}
	if len(y.AdditionalDisks) != 2 || y.AdditionalDisks[0].Name != "data" ||
		y.AdditionalDisks[1].Name != "other" || y.AdditionalDisks[1].Format == nil || !*y.AdditionalDisks[1].Format ||
		y.AdditionalDisks[1].FsType != "ext4" || y.AdditionalDisks[1].MountPoint != "/var/lib/containers" {
		t.Errorf("additionalDisks = %+v", y.AdditionalDisks)
	}
	if c := y.Containerd; c == nil || c.System == nil || *c.System || c.User == nil || *c.User {
		t.Errorf("containerd = %+v", y.Containerd)
	}
	if len(y.Provision) != 1 || y.Provision[0].Mode != "system" || y.Provision[0].Script != "echo hi" {
		t.Errorf("provision = %+v", y.Provision)
	}
	if len(y.Unknown) != 0 {
		t.Errorf("unknown = %v, want none", y.Unknown)
	}
}

func sameLocator(a, b LimaBaseLocator) bool {
	return a.Url == b.Url && a.Digest == b.Digest && len(a.Unknown) == 0 && len(b.Unknown) == 0
}

func TestMachineLimaYamlBaseForms(t *testing.T) {
	for body, want := range map[string]LimaBase{
		"base: template:docker":                   {{Url: "template:docker"}},
		"base: [template:a, ./b.yaml]":            {{Url: "template:a"}, {Url: "./b.yaml"}},
		"base: {url: ./a.yaml, digest: sha256:x}": {{Url: "./a.yaml", Digest: "sha256:x"}},
		"base:\n- template:a\n- url: ./b.yaml\n":  {{Url: "template:a"}, {Url: "./b.yaml"}},
		"vmType: qemu":                            nil,
	} {
		if got := limaYamlOf(t, body).Base; !slices.EqualFunc(got, want, sameLocator) {
			t.Errorf("%q: base = %+v, want %+v", body, got, want)
		}
	}
}

func TestMachineLimaYamlKeepsUnknownKeys(t *testing.T) {
	y := limaYamlOf(t, `
vmType: qemu
portForwards:
- guestPort: 80
mounts:
- location: /host
  9p:
    cache: mmap
provision:
- mode: data
  path: /etc/x
`)
	if _, ok := y.Unknown["portForwards"]; !ok || len(y.Unknown) != 1 {
		t.Errorf("unknown = %v, want portForwards", y.Unknown)
	}
	if _, ok := y.Mounts[0].Unknown["9p"]; !ok {
		t.Errorf("mount unknown = %v, want 9p", y.Mounts[0].Unknown)
	}
	if y.Provision[0].Unknown["path"] != "/etc/x" {
		t.Errorf("provision unknown = %v, want path", y.Provision[0].Unknown)
	}
}

func TestMachineLimaYamlCommentOnly(t *testing.T) {
	y := limaYamlOf(t, "# nothing here\n")
	if y.VmType != "" || y.Base != nil || len(y.Unknown) != 0 {
		t.Errorf("LimaYaml = %+v, want zero", y)
	}
}

func TestMachineLimaYamlErrorsNameTheLayer(t *testing.T) {
	m := machineFrom(t, "vmType: [")
	if _, err := m.LimaYaml(); err == nil || !strings.Contains(err.Error(), "layer test") {
		t.Errorf("malformed: err = %v, want a parse error naming layer test", err)
	}

	r := newResourceDir(mapLayer("test", "machine/profile/m/v/config.json", "machine/profile/m/v/other"))
	m, err := openMachine(t, r, "m/v")
	if err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"LimaYaml":    func() error { _, err := m.LimaYaml(); return err },
		"LimaYamlRaw": func() error { _, err := m.LimaYamlRaw(); return err },
	} {
		err := call()
		if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "lima.yaml in layer test") {
			t.Errorf("%s: err = %v, want fs.ErrNotExist naming lima.yaml and layer test", name, err)
		}
	}
}

func TestMachineLimaYamlRawRejectsDirectory(t *testing.T) {
	r := newResourceDir(mapLayer("test", "machine/profile/m/v/config.json", "machine/profile/m/v/lima.yaml/inner"))
	m, err := openMachine(t, r, "m/v")
	if err != nil {
		t.Fatal(err)
	}
	if f, err := m.LimaYamlRaw(); err == nil {
		_ = f.Close()
		t.Error("LimaYamlRaw succeeded on a directory")
	}
}

func TestMachineLimaYamlBuiltin(t *testing.T) {
	r, err := Open(buildingsite.Resource(), nil)
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)

	scaffold, err := openMachine(t, r, "scaffold/default")
	if err != nil {
		t.Fatal(err)
	}
	y, err := scaffold.LimaYaml()
	if err != nil {
		t.Fatal(err)
	}
	if y.VmType != "qemu" || !slices.EqualFunc(y.Base, LimaBase{{Url: "template:_images/fedora-45"}}, sameLocator) {
		t.Errorf("scaffold = %+v", y)
	}

	builder, err := openMachine(t, r, "builder/default")
	if err != nil {
		t.Fatal(err)
	}
	y, err = builder.LimaYaml()
	if err != nil {
		t.Fatal(err)
	}
	if y.Disk != "20GiB" || len(y.Images) != 0 || len(y.Provision) != 1 {
		t.Errorf("builder = %+v", y)
	}
}

// TestRawFileReadAt covers every kind of layer: the embedded tree as Open
// wraps it, an OS dir and an fs.FS.
func TestRawFileReadAt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "machine", "profile", "m", "v", "config.json"), limaConfig)
	writeFile(t, filepath.Join(dir, "machine", "profile", "m", "v", "lima.yaml"), "vmType: qemu\n")
	r, err := Open(buildingsite.Resource(), []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)

	builtin, err := openMachine(t, r, "scaffold/default")
	if err != nil {
		t.Fatal(err)
	}
	osDir, err := openMachine(t, r, "m/v")
	if err != nil {
		t.Fatal(err)
	}
	mapFs := machineFrom(t, "vmType: qemu\n")

	for name, m := range map[string]MachineProfile{"embed": builtin, "os": osDir, "fs.FS": mapFs} {
		want := readString(t, m.Fs(), "lima.yaml")
		f, err := m.LimaYamlRaw()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := make([]byte, 4)
		if _, err := f.ReadAt(got, 2); err != nil {
			t.Errorf("%s: ReadAt: %v", name, err)
		} else if string(got) != want[2:6] {
			t.Errorf("%s: ReadAt = %q, want %q", name, got, want[2:6])
		}
		all, err := io.ReadAll(f)
		if err != nil || string(all) != want {
			t.Errorf("%s: Read = %q, %v; want %q", name, all, err, want)
		}
		if err := f.Close(); err != nil {
			t.Errorf("%s: Close: %v", name, err)
		}
	}
}

func TestMachineLimaProfile(t *testing.T) {
	r := newResourceDir(vroot.FromIoFs(fstest.MapFS{
		"machine/profile/m/custom/config.json": file(`{"type":"lima","profile":"vm/x.yaml"}`),
		"machine/profile/m/custom/vm/x.yaml":   file("vmType: vz\n"),
		"machine/profile/m/bootc/config.json":  file(`{"type":"bootc","profile":"vm/y.yaml"}`),
		"machine/profile/m/bad/config.json":    file(`{"type":"qemu"}`),
	}, "test"))

	m, err := openMachine(t, r, "m/custom")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := m.LimaProfile(); err != nil || p != "vm/x.yaml" {
		t.Errorf("LimaProfile = %q, %v; want vm/x.yaml", p, err)
	}
	if y, err := m.LimaYaml(); err != nil || y.VmType != "vz" {
		t.Errorf("LimaYaml = %+v, %v; want the profile config.json names", y, err)
	}

	bootc, err := openMachine(t, r, "m/bootc")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := bootc.LimaProfile(); err != nil || p != "vm/y.yaml" {
		t.Errorf("bootc: LimaProfile = %q, %v; want vm/y.yaml", p, err)
	}

	bad, err := openMachine(t, r, "m/bad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.LimaYamlRaw(); err == nil || !strings.Contains(err.Error(), "machine profile m/bad: config.json in layer test") {
		t.Errorf("err = %v, want an error naming config.json and layer test", err)
	}
}

package build

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	seekable "github.com/SaveTheRbtz/zstd-seekable-format-go/pkg"
	"github.com/klauspost/compress/zstd"

	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/resourcedir"
	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

type fakeInstance struct {
	status string
	mount  string
}

// fakeVm records limactl calls. Its Shell simulates `make singlearch-tar` by
// writing an asset tree into the host work dir that the instance mounts.
type fakeVm struct {
	instances map[string]*fakeInstance
	calls     []string
	created   map[string]limactl.Overrides
	shellArgs map[string][]string
	failShell bool
}

func newFakeVm() *fakeVm {
	return &fakeVm{
		instances: map[string]*fakeInstance{},
		created:   map[string]limactl.Overrides{},
		shellArgs: map[string][]string{},
	}
}

func (f *fakeVm) Status(_ context.Context, name string) (string, error) {
	if inst, ok := f.instances[name]; ok {
		return inst.status, nil
	}
	return "", nil
}

func (f *fakeVm) MountLocation(_ context.Context, name, mountPoint string) (string, error) {
	inst, ok := f.instances[name]
	if !ok || mountPoint != guestWorkDir {
		return "", nil
	}
	return inst.mount, nil
}

func (f *fakeVm) Create(
	_ context.Context,
	name string,
	profile fs.FS,
	profileName string,
	ov limactl.Overrides,
) error {
	f.calls = append(f.calls, "create "+name)
	if _, err := fs.Stat(profile, profileName); err != nil {
		return err
	}
	f.created[name] = ov
	f.instances[name] = &fakeInstance{status: "Running", mount: ov.Mounts[0].Location}
	return nil
}

func (f *fakeVm) Start(_ context.Context, name string) error {
	f.calls = append(f.calls, "start "+name)
	f.instances[name].status = "Running"
	return nil
}

func (f *fakeVm) Stop(_ context.Context, name string) error {
	f.calls = append(f.calls, "stop "+name)
	f.instances[name].status = "Stopped"
	return nil
}

func (f *fakeVm) Delete(_ context.Context, name string) error {
	f.calls = append(f.calls, "delete "+name)
	delete(f.instances, name)
	return nil
}

func (f *fakeVm) Shell(_ context.Context, name string, args ...string) error {
	f.calls = append(f.calls, "shell "+name)
	f.shellArgs[name] = args
	if f.failShell {
		return errors.New("make failed")
	}
	inst := f.instances[name]
	if inst == nil || inst.status != "Running" {
		return errors.New("instance not running")
	}
	// args: bash -c <script> build.sh <repo> <platform>
	repo, platform := args[4], args[5]
	rel, err := filepath.Rel(guestWorkDir, repo)
	if err != nil {
		return err
	}
	arch := strings.TrimPrefix(platform, "linux/")
	asset := filepath.Join(inst.mount, rel, "build", "asset", "podman-linux-"+arch)
	for name, content := range map[string]string{
		"usr/local/bin/podman":                                   "podman-" + arch,
		"etc/containers/storage.conf":                            "upstream storage",
		"etc/containers/policy.json":                             "upstream policy",
		"etc/containers/storage.conf.d/00-podman-static.conf":    "dropin",
		"etc/containers/containers.conf.d/00-podman-static.conf": "dropin",
	} {
		p := filepath.Join(asset, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return err
		}
	}
	gen := filepath.Join(asset, "usr/local/lib/systemd/user-generators")
	if err := os.MkdirAll(gen, 0o755); err != nil {
		return err
	}
	return os.Symlink("../../../libexec/podman/quadlet", filepath.Join(gen, "podman-user-generator"))
}

const testConfig = `{
  "type": "oci-artifact",
  "version": "v9.9.9",
  "archs": ["amd64", "arm64"],
  "source": {"type": "git", "url": "https://example.com/podman-static", "ref": "tags/{{ .Version }}", "dir": "podman-static"},
  "runner": {"type": "lima", "profile": "lima.yaml", "script": "build.sh", "args": ["{{ .GuestSourceDir }}", "{{ .Platform }}"]},
  "assemble": {
    "from": "build/asset/podman-linux-{{ .Arch }}",
    "prune": ["etc/containers/storage.conf.d", "etc/containers/containers.conf.d"],
    "overlay": "overlay",
    "versionFile": "tag"
  },
  "pack": {"format": "tar.zst-seekable", "name": "podman-static-{{ .Version }}-linux-{{ .Arch }}.tar.zst"}
}`

func artifactFS(config string) fstest.MapFS {
	return fstest.MapFS{
		"config.json": {Data: []byte(config)},
		"lima.yaml":   {Data: []byte("base: template:docker\n")},
		"build.sh": {
			Data: []byte("#!/bin/bash\necho build\n"),
			Mode: 0o755,
		},
		"overlay/etc/containers/storage.conf":      {Data: []byte("our storage")},
		"overlay/etc/environment.d/50-podman.conf": {Data: []byte("PATH=...")},
	}
}

// testRef is the artifact the tests build.
var testRef = resourcedir.Ref{Name: "podman-static", Variant: "v1"}

// loadDef parses dir's config.json the way resourcedir does.
func loadDef(dir fstest.MapFS) (*Definition, error) {
	cfg, err := configjson.ParseArtifact(dir["config.json"].Data)
	if err != nil {
		return nil, err
	}
	oci, ok := cfg.Value().(configjson.OciArtifact)
	if !ok {
		return nil, fmt.Errorf("config.json holds %T", cfg.Value())
	}
	return NewDefinition(testRef, dir, oci)
}

func testDef(t *testing.T, dir fstest.MapFS) *Definition {
	t.Helper()
	def, err := loadDef(dir)
	if err != nil {
		t.Fatal(err)
	}
	return def
}

type checkoutCall struct {
	dir, url, ref string
}

func newTestBuilder(vm *fakeVm, checkouts *[]checkoutCall) *Builder {
	return &Builder{
		limactl: vm,
		checkout: func(_ context.Context, dir, url, ref string) error {
			*checkouts = append(*checkouts, checkoutCall{dir, url, ref})
			return os.MkdirAll(dir, 0o755)
		},
		cpus:   3,
		memory: func() (string, error) { return "2048MiB", nil },
	}
}

// readArtifact returns the archive's regular files by name, with symlinks
// rendered as "-> <target>".
func readArtifact(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	r, err := seekable.NewReader(f, dec)
	if err != nil {
		t.Fatalf("not a seekable zstd stream: %v", err)
	}
	defer func() { _ = r.Close() }()

	files := map[string]string{}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch hdr.Typeflag {
		case tar.TypeReg:
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			files[hdr.Name] = string(b)
		case tar.TypeSymlink:
			files[hdr.Name] = "-> " + hdr.Linkname
		}
	}
	return files
}

package artifact

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	buildingsite "github.com/ngicks/building-site/builder"
)

const valid = `{
  "version": "v1",
  "archs": ["amd64", "arm64"],
  "source": {"type": "git", "url": "https://example.com/r", "ref": "tags/{{ .Version }}", "dir": "src"},
  "runner": {"type": "lima", "lima": {"profile": "lima.yaml", "script": "build.sh", "args": ["{{ .GuestSourceDir }}"]}},
  "assemble": {"from": "out/{{ .Arch }}", "prune": ["a/b"], "overlay": "overlay", "versionFile": "tag"},
  "pack": {"format": "tar.zst-seekable", "name": "x-{{ .Version }}-{{ .Arch }}.tar.zst"}
}`

// newDefinition parses dir's config.json the way resourcedir does.
func newDefinition(name string, dir fs.FS) (*Definition, error) {
	b, err := fs.ReadFile(dir, "config.json")
	if err != nil {
		return nil, err
	}
	cfg, err := Parse(b)
	if err != nil {
		return nil, err
	}
	return NewDefinition(name, dir, cfg)
}

func TestNewDefinition_builtinPodmanStatic(t *testing.T) {
	dir, err := fs.Sub(buildingsite.Resource(), "artifact/podman-static")
	if err != nil {
		t.Fatal(err)
	}
	def, err := newDefinition("podman-static", dir)
	if err != nil {
		t.Fatal(err)
	}
	c := def.Config
	if c.Version != "v6.1.2" || !slices.Equal(c.Archs, []string{"amd64", "arm64"}) {
		t.Errorf("version/archs = %s %v", c.Version, c.Archs)
	}
	if c.Runner.Type != RunnerLima || c.Runner.Lima.Profile != "lima.yaml" || c.Runner.Lima.Script != "build.sh" {
		t.Errorf("runner = %+v", c.Runner)
	}
}

func TestParse_valid(t *testing.T) {
	c, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.Source.Url != "https://example.com/r" || c.Assemble.VersionFile != "tag" {
		t.Errorf("config = %+v", c)
	}
}

func TestParse_optionalAssembleFields(t *testing.T) {
	body := strings.Replace(valid,
		`"assemble": {"from": "out/{{ .Arch }}", "prune": ["a/b"], "overlay": "overlay", "versionFile": "tag"}`,
		`"assemble": {"from": "out"}`, 1)
	if _, err := Parse([]byte(body)); err != nil {
		t.Fatal(err)
	}
}

func TestParse_errors(t *testing.T) {
	r := func(old, new string) string {
		if !strings.Contains(valid, old) {
			t.Fatalf("fixture lacks %q", old)
		}
		return strings.Replace(valid, old, new, 1)
	}
	cases := map[string]string{
		"not json":              "{",
		"unknown top member":    r(`"version": "v1",`, `"version": "v1", "tag": "x",`),
		"unknown nested member": r(`"dir": "src"`, `"dir": "src", "branch": "main"`),
		"unknown runner block":  r(`"lima": {"profile"`, `"qemu": {}, "lima": {"profile"`),
		"missing version":       r(`"version": "v1",`, ``),
		"empty archs":           r(`["amd64", "arm64"]`, `[]`),
		"bad arch":              r(`["amd64", "arm64"]`, `["riscv64"]`),
		"other source type":     r(`"type": "git"`, `"type": "http"`),
		"missing url":           r(`"url": "https://example.com/r", `, ``),
		"escaping source dir":   r(`"dir": "src"`, `"dir": "../src"`),
		"other runner type":     r(`"type": "lima", "lima"`, `"type": "docker", "lima"`),
		"lima block missing":    r(`, "lima": {"profile": "lima.yaml", "script": "build.sh", "args": ["{{ .GuestSourceDir }}"]}`, ``),
		"missing script":        r(`"script": "build.sh", `, ``),
		"absolute profile":      r(`"profile": "lima.yaml"`, `"profile": "/lima.yaml"`),
		"missing from":          r(`"from": "out/{{ .Arch }}", `, ``),
		"escaping prune":        r(`["a/b"]`, `["../a"]`),
		"empty prune entry":     r(`["a/b"]`, `[""]`),
		"escaping overlay":      r(`"overlay": "overlay"`, `"overlay": "../o"`),
		"other pack format":     r(`"tar.zst-seekable"`, `"tar.gz"`),
		"pack name with slash":  r(`"name": "x-`, `"name": "d/x-`),
		"missing pack name":     r(`, "name": "x-{{ .Version }}-{{ .Arch }}.tar.zst"`, ``),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(body)); err == nil {
				t.Error("want error")
			}
		})
	}
}

func TestNewDefinition_missingFiles(t *testing.T) {
	cfg, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	full := fstest.MapFS{
		"lima.yaml":     {Data: []byte("x")},
		"build.sh":      {Data: []byte("x")},
		"overlay/etc/x": {Data: []byte("x")},
	}
	if _, err := NewDefinition("x", full, cfg); err != nil {
		t.Fatal(err)
	}
	for _, missing := range []string{"lima.yaml", "build.sh", "overlay/etc/x"} {
		t.Run(missing, func(t *testing.T) {
			dir := fstest.MapFS{}
			for k, v := range full {
				if k != missing {
					dir[k] = v
				}
			}
			if _, err := NewDefinition("x", dir, cfg); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("err = %v, want fs.ErrNotExist", err)
			}
		})
	}
	notDir := fstest.MapFS{
		"lima.yaml": {Data: []byte("x")},
		"build.sh":  {Data: []byte("x")},
		"overlay":   {Data: []byte("a file")},
	}
	if _, err := NewDefinition("x", notDir, cfg); err == nil {
		t.Error("overlay as a file: want error")
	}
}

func TestTargetArchs(t *testing.T) {
	c := Config{Archs: []string{"amd64", "arm64"}}
	got, err := c.TargetArchs(nil)
	if err != nil || !slices.Equal(got, []Arch{Amd64, Arm64}) {
		t.Errorf("TargetArchs(nil) = %v, %v", got, err)
	}
	got, err = c.TargetArchs([]string{"aarch64", "arm64"})
	if err != nil || !slices.Equal(got, []Arch{Arm64}) {
		t.Errorf("TargetArchs(aarch64, arm64) = %v, %v", got, err)
	}
	if _, err := c.TargetArchs([]string{"riscv64"}); err == nil {
		t.Error("want error for an unsupported arch")
	}
}

func TestParseArch(t *testing.T) {
	for in, want := range map[string]Arch{"amd64": Amd64, "x86_64": Amd64, "arm64": Arm64, "aarch64": Arm64} {
		got, err := ParseArch(in)
		if err != nil || got != want {
			t.Errorf("ParseArch(%q) = %q, %v; want %q", in, got, err, want)
		}
		if got.Platform() != "linux/"+string(want) {
			t.Errorf("Platform() = %q", got.Platform())
		}
	}
	if Amd64.LimaArch() != "x86_64" || Arm64.LimaArch() != "aarch64" {
		t.Error("LimaArch mismatch")
	}
}

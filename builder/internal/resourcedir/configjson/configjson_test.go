package configjson

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/kama/kamaruntime/validator"

	"github.com/ngicks/building-site/builder/internal/artifact"
)

const valid = `{
  "type": "oci-artifact",
  "version": "v1",
  "archs": ["amd64", "arm64"],
  "source": {"type": "git", "url": "https://example.com/r", "ref": "tags/{{ .Version }}", "dir": "src"},
  "runner": {"type": "lima", "profile": "lima.yaml", "script": "build.sh", "args": ["{{ .GuestSourceDir }}"]},
  "assemble": {"from": "out/{{ .Arch }}", "prune": ["a/b"], "overlay": "overlay", "versionFile": "tag"},
  "pack": {"format": "tar.zst-seekable", "name": "x-{{ .Version }}-{{ .Arch }}.tar.zst"}
}`

func replace(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(valid, old) {
		t.Fatalf("fixture lacks %q", old)
	}
	return strings.Replace(valid, old, new, 1)
}

func parseOci(t *testing.T, body string) OciArtifact {
	t.Helper()
	a, err := ParseArtifact([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	oci, ok := a.Value().(OciArtifact)
	if !ok {
		t.Fatalf("Value() = %T, want OciArtifact", a.Value())
	}
	return oci
}

// captureWarnings returns what slog's default logger receives until the test
// ends.
func captureWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestParseArtifact_ociArtifact(t *testing.T) {
	warnings := captureWarnings(t)
	c := parseOci(t, valid)

	src, ok := c.Source.Value().(GitSource)
	if !ok || src.Url != "https://example.com/r" || src.Dir != "src" {
		t.Errorf("source = %+v", c.Source.Value())
	}
	r, ok := c.Runner.Value().(LimaRunner)
	if !ok || r.Profile != "lima.yaml" || r.Script != "build.sh" || !slices.Equal(r.Args, []string{"{{ .GuestSourceDir }}"}) {
		t.Errorf("runner = %+v", c.Runner.Value())
	}
	if c.Assemble.VersionFile != "tag" || c.Pack.Format != PackTarZstSeek {
		t.Errorf("config = %+v", c)
	}
	// The tagged codec hands the tag to the variant, whose Unknown keeps it.
	if _, ok := c.Unknown["type"]; !ok {
		t.Errorf("unknown = %v, want the tag", c.Unknown)
	}
	if warnings.Len() != 0 {
		t.Errorf("warnings = %s, want none for the tag", warnings)
	}
}

func TestParseArtifact_ociImage(t *testing.T) {
	a, err := ParseArtifact([]byte(`{"type": "oci-image"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Value().(OciImage); !ok {
		t.Errorf("Value() = %T, want OciImage", a.Value())
	}
}

func TestParseArtifact_optionalAssembleFields(t *testing.T) {
	parseOci(t, replace(t,
		`"assemble": {"from": "out/{{ .Arch }}", "prune": ["a/b"], "overlay": "overlay", "versionFile": "tag"}`,
		`"assemble": {"from": "out"}`))
}

func TestParseArtifact_unknownMembersWarn(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		key  string
	}{
		"top":       {replace(t, `"version": "v1",`, `"version": "v1", "tag": "x",`), "tag"},
		"source":    {replace(t, `"dir": "src"`, `"dir": "src", "branch": "main"`), "source.branch"},
		"runner":    {replace(t, `"script": "build.sh",`, `"script": "build.sh", "cpus": 2,`), "runner.cpus"},
		"assemble":  {replace(t, `"versionFile": "tag"`, `"versionFile": "tag", "type": "x"`), "assemble.type"},
		"pack":      {replace(t, `"format": "tar.zst-seekable",`, `"format": "tar.zst-seekable", "level": 3,`), "pack.level"},
		"oci-image": {`{"type": "oci-image", "base": "x"}`, "base"},
	} {
		t.Run(name, func(t *testing.T) {
			warnings := captureWarnings(t)
			if _, err := ParseArtifact([]byte(tc.body)); err != nil {
				t.Fatal(err)
			}
			if got := warnings.String(); !strings.Contains(got, "unknown members") || !strings.Contains(got, tc.key) {
				t.Errorf("warnings = %q, want one naming %s", got, tc.key)
			}
		})
	}
}

func TestParseArtifact_unknownTypeIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"artifact type": `{"type": "tarball"}`,
		"no type":       `{"version": "v1"}`,
		"source type":   replace(t, `"type": "git"`, `"type": "http"`),
		"runner type":   replace(t, `"type": "lima", "profile"`, `"type": "docker", "profile"`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseArtifact([]byte(body)); !errors.Is(err, validator.ErrOneOf) {
				t.Errorf("err = %v, want validator.ErrOneOf", err)
			}
		})
	}
}

func TestParseArtifact_errors(t *testing.T) {
	cases := map[string]string{
		"not json":             "{",
		"missing version":      replace(t, `"version": "v1",`, ``),
		"empty archs":          replace(t, `["amd64", "arm64"]`, `[]`),
		"bad arch":             replace(t, `["amd64", "arm64"]`, `["riscv64"]`),
		"missing url":          replace(t, `"url": "https://example.com/r", `, ``),
		"escaping source dir":  replace(t, `"dir": "src"`, `"dir": "../src"`),
		"missing script":       replace(t, `"script": "build.sh", `, ``),
		"absolute profile":     replace(t, `"profile": "lima.yaml"`, `"profile": "/lima.yaml"`),
		"missing from":         replace(t, `"from": "out/{{ .Arch }}", `, ``),
		"escaping prune":       replace(t, `["a/b"]`, `["../a"]`),
		"empty prune entry":    replace(t, `["a/b"]`, `[""]`),
		"escaping overlay":     replace(t, `"overlay": "overlay"`, `"overlay": "../o"`),
		"other pack format":    replace(t, `"tar.zst-seekable"`, `"tar.gz"`),
		"pack name with slash": replace(t, `"name": "x-`, `"name": "d/x-`),
		"missing pack name":    replace(t, `, "name": "x-{{ .Version }}-{{ .Arch }}.tar.zst"`, ``),
		"source not an object": replace(t, `"source": {"type": "git", "url": "https://example.com/r", "ref": "tags/{{ .Version }}", "dir": "src"}`, `"source": "git"`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseArtifact([]byte(body)); err == nil {
				t.Error("want error")
			}
		})
	}
}

func TestArtifactRoundTrip(t *testing.T) {
	a, err := ParseArtifact([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte(`{"type":"oci-artifact",`)) || bytes.Count(b, []byte(`"type":"oci-artifact"`)) != 1 {
		t.Errorf("Marshal = %s, want the tag once and first", b)
	}
	again, err := ParseArtifact(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Value().(OciArtifact); got.Version != "v1" || got.Runner.Value().(LimaRunner).Script != "build.sh" {
		t.Errorf("round trip = %+v", got)
	}
}

func TestParseMachine(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want any
	}{
		"lima": {
			`{"type": "lima", "profile": "vm/lima.yaml", "units": ["b/v", "a/v"]}`,
			LimaMachine{Profile: "vm/lima.yaml", Units: []string{"b/v", "a/v"}},
		},
		"lima defaults": {`{"type": "lima"}`, LimaMachine{}},
		"bootc": {
			`{"type": "bootc", "containerfile": "image/Containerfile", "profile": "vm.yaml", "units": ["b/v", "a/v"]}`,
			BootcMachine{Containerfile: "image/Containerfile", Profile: "vm.yaml", Units: []string{"b/v", "a/v"}},
		},
		"bootc defaults": {`{"type": "bootc"}`, BootcMachine{}},
	} {
		t.Run(name, func(t *testing.T) {
			warnings := captureWarnings(t)
			m, err := ParseMachine([]byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			got := m.Value()
			// Unknown holds the tag.
			switch v := got.(type) {
			case LimaMachine:
				v.Unknown = nil
				got = v
			case BootcMachine:
				v.Unknown = nil
				got = v
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Value() = %+v, want %+v", got, tc.want)
			}
			if warnings.Len() != 0 {
				t.Errorf("warnings = %s, want none", warnings)
			}
		})
	}
}

func TestParseMachine_errors(t *testing.T) {
	if _, err := ParseMachine([]byte(`{"type": "qemu"}`)); !errors.Is(err, validator.ErrOneOf) {
		t.Errorf("unknown type: err = %v, want validator.ErrOneOf", err)
	}
	for _, body := range []string{
		`{"type": "lima", "profile": "../x.yaml"}`,
		`{"type": "bootc", "profile": "../x.yaml"}`,
		`{"type": "bootc", "containerfile": "/Containerfile"}`,
		`{"type": "lima", "units": "a/v"}`,
	} {
		if _, err := ParseMachine([]byte(body)); err == nil {
			t.Errorf("%s: want error", body)
		}
	}
}

func TestParseMachine_unknownMembersWarn(t *testing.T) {
	for _, body := range []string{
		`{"type": "lima", "cpus": 2}`,
		`{"type": "bootc", "cpus": 2}`,
	} {
		t.Run(body, func(t *testing.T) {
			warnings := captureWarnings(t)
			if _, err := ParseMachine([]byte(body)); err != nil {
				t.Fatal(err)
			}
			if got := warnings.String(); !strings.Contains(got, "cpus") || strings.Contains(got, "type") {
				t.Errorf("warnings = %q, want cpus only", got)
			}
		})
	}
}

func TestCheckFiles(t *testing.T) {
	c := parseOci(t, valid)
	full := fstest.MapFS{
		"lima.yaml":     {Data: []byte("x")},
		"build.sh":      {Data: []byte("x")},
		"overlay/etc/x": {Data: []byte("x")},
	}
	if err := c.CheckFiles(full); err != nil {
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
			if err := c.CheckFiles(dir); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("err = %v, want fs.ErrNotExist", err)
			}
		})
	}
	notDir := fstest.MapFS{
		"lima.yaml": {Data: []byte("x")},
		"build.sh":  {Data: []byte("x")},
		"overlay":   {Data: []byte("a file")},
	}
	if err := c.CheckFiles(notDir); err == nil {
		t.Error("overlay as a file: want error")
	}
}

func TestTargetArchs(t *testing.T) {
	c := OciArtifact{Archs: []string{"amd64", "arm64"}}
	got, err := c.TargetArchs(nil)
	if err != nil || !slices.Equal(got, []artifact.Arch{artifact.Amd64, artifact.Arm64}) {
		t.Errorf("TargetArchs(nil) = %v, %v", got, err)
	}
	got, err = c.TargetArchs([]string{"aarch64", "arm64"})
	if err != nil || !slices.Equal(got, []artifact.Arch{artifact.Arm64}) {
		t.Errorf("TargetArchs(aarch64, arm64) = %v, %v", got, err)
	}
	if _, err := c.TargetArchs([]string{"riscv64"}); err == nil {
		t.Error("want error for an unsupported arch")
	}
}

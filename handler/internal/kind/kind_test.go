package kind

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/building-site/handler"
)

const minimal = `
source:
  name: '^x-(?P<Version>[^-]+)-(?P<Arch>[a-z0-9]+)\.tar\.zst$'
steps:
  - extract:
      to: "/d/{{ .Version }}"
  - replace:
      glob: ["etc/**"]
      pairs:
        - from: a
          to: b
  - symlink:
      path: /d/current
      target: "{{ .Version }}"
`

func TestParse_builtinPodmanStatic(t *testing.T) {
	sub, err := fs.Sub(handler.Resource(), "kind/podman-static")
	if err != nil {
		t.Fatal(err)
	}
	def, err := Load("podman-static", sub)
	if err != nil {
		t.Fatal(err)
	}
	if def.ArtifactType != "application/vnd.ngicks.building-site.podman-static.v1" {
		t.Errorf("artifactType = %q", def.ArtifactType)
	}
	var types []string
	for _, s := range def.Steps {
		types = append(types, s.typeName())
	}
	if got := strings.Join(types, ","); got != "extract,remove,overlay,replace,symlink" {
		t.Errorf("steps = %s", got)
	}
}

func TestMatchName(t *testing.T) {
	def, err := Parse("x", []byte(minimal))
	if err != nil {
		t.Fatal(err)
	}
	groups, ok := def.MatchName("x-v1.2.3-arm64.tar.zst")
	if !ok {
		t.Fatal("want match")
	}
	if groups["Version"] != "v1.2.3" || groups["Arch"] != "arm64" || len(groups) != 2 {
		t.Errorf("groups = %v", groups)
	}
	if _, ok := def.MatchName("y-v1-arm64.tar.zst"); ok {
		t.Error("want no match for another prefix")
	}
}

func TestMatchName_builtinPodmanStatic(t *testing.T) {
	sub, err := fs.Sub(handler.Resource(), "kind/podman-static")
	if err != nil {
		t.Fatal(err)
	}
	def, err := Load("podman-static", sub)
	if err != nil {
		t.Fatal(err)
	}
	groups, ok := def.MatchName("podman-static-v6.1.2-linux-amd64.tar.zst")
	if !ok || groups["Version"] != "v6.1.2" || groups["Arch"] != "amd64" {
		t.Errorf("groups = %v, %v", groups, ok)
	}
	for _, bad := range []string{
		"podman-static-v6.1.2-linux-amd64.tar.gz",
		".podman-static-v6.1.2-linux-amd64.tar.zst.123",
		"podman-static-v6.1.2-amd64.tar.zst",
	} {
		if _, ok := def.MatchName(bad); ok {
			t.Errorf("MatchName(%q) matched", bad)
		}
	}
}

func TestParse_errors(t *testing.T) {
	src := "source:\n  name: '^x$'\n"
	cases := map[string]string{
		"empty":             "",
		"unknown top field": src + "extra: 1\n",
		"unknown step":      src + "steps:\n  - copy: {}\n",
		"unknown step field": src +
			"steps:\n  - extract:\n      to: /x\n      mode: 1\n",
		"two keys in a step": src +
			"steps:\n  - extract: {to: /x}\n    symlink: {path: /a, target: b}\n",
		"empty step":          src + "steps:\n  - {}\n",
		"source.dir removed":  "source:\n  dir: /d\n  name: '^x$'\n",
		"missing name":        "source: {}\n",
		"bad name regexp":     "source:\n  name: '('\n",
		"extract without to":  src + "steps:\n  - extract: {}\n",
		"two extracts":        src + "steps:\n  - extract: {to: /a}\n  - extract: {to: /b}\n",
		"replace first":       src + "steps:\n  - replace: {glob: [a], pairs: [{from: a, to: b}]}\n",
		"replace no pairs":    src + "steps:\n  - extract: {to: /a}\n  - replace: {glob: [a]}\n",
		"replace empty from":  src + "steps:\n  - extract: {to: /a}\n  - replace: {glob: [a], pairs: [{to: b}]}\n",
		"replace bad lines":   src + "steps:\n  - extract: {to: /a}\n  - replace: {glob: [a], lines: '(', pairs: [{from: a}]}\n",
		"symlink no target":   src + "steps:\n  - symlink: {path: /a}\n",
		"pairs as a map":      src + "steps:\n  - extract: {to: /a}\n  - replace: {glob: [a], pairs: {a: b}}\n",
		"remove first":        src + "steps:\n  - remove: {glob: [a]}\n",
		"remove no glob":      src + "steps:\n  - extract: {to: /a}\n  - remove: {}\n",
		"remove root":         src + "steps:\n  - extract: {to: /a}\n  - remove: {glob: [.]}\n",
		"remove escaping":     src + "steps:\n  - extract: {to: /a}\n  - remove: {glob: [../a]}\n",
		"remove absolute":     src + "steps:\n  - extract: {to: /a}\n  - remove: {glob: [/a]}\n",
		"remove bad pattern":  src + "steps:\n  - extract: {to: /a}\n  - remove: {glob: ['[']}\n",
		"remove extra field":  src + "steps:\n  - extract: {to: /a}\n  - remove: {glob: [a], lines: x}\n",
		"overlay first":       src + "steps:\n  - overlay: {from: o}\n",
		"overlay no from":     src + "steps:\n  - extract: {to: /a}\n  - overlay: {}\n",
		"overlay escaping":    src + "steps:\n  - extract: {to: /a}\n  - overlay: {from: ../o}\n",
		"overlay kind root":   src + "steps:\n  - extract: {to: /a}\n  - overlay: {from: .}\n",
		"overlay extra field": src + "steps:\n  - extract: {to: /a}\n  - overlay: {from: o, to: x}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse("x", []byte(body)); err == nil {
				t.Error("want error")
			} else if strings.TrimSpace(err.Error()) == "" {
				t.Error("empty error message")
			}
		})
	}
}

func TestParse_removeAndOverlay(t *testing.T) {
	body := "source:\n  name: '^x$'\nsteps:\n" +
		"  - extract: {to: /a}\n" +
		"  - remove: {glob: [etc/a.d, '**/*.bak']}\n" +
		"  - overlay: {from: files/overlay}\n"
	def, err := Parse("x", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if got := def.Steps[1].Remove.Glob; strings.Join(got, ",") != "etc/a.d,**/*.bak" {
		t.Errorf("remove.glob = %v", got)
	}
	if got := def.Steps[2].Overlay.From; got != "files/overlay" {
		t.Errorf("overlay.from = %q", got)
	}
}

func TestLoad_overlaySourceChecked(t *testing.T) {
	body := "source:\n  name: '^x$'\nsteps:\n  - extract: {to: /a}\n  - overlay: {from: ov}\n"
	for name, dir := range map[string]fstest.MapFS{
		"missing": {FileName: {Data: []byte(body)}},
		"not dir": {FileName: {Data: []byte(body)}, "ov": {Data: []byte("file")}},
	} {
		if _, err := Load("x", dir); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	ok := fstest.MapFS{FileName: {Data: []byte(body)}, "ov/a": {}}
	if _, err := Load("x", ok); err != nil {
		t.Errorf("existing overlay dir: %v", err)
	}
}

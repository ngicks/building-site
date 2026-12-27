package resourcedir

import (
	"io"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"
)

// newResourceDir returns a ResourceDir over layers, lowest precedence first,
// without the built-in layer that Open always adds.
func newResourceDir(layers ...vroot.Fs[vroot.File]) *ResourceDir {
	return &ResourceDir{layers: layers}
}

func layer(name string, files ...string) vroot.Fs[vroot.File] {
	m := fstest.MapFS{}
	for _, f := range files {
		m[f] = &fstest.MapFile{}
	}
	return vroot.FromIoFs(m, name)
}

// present returns which of names each opened layer holds, so a test can tell
// the layers apart and check their order.
func present(t *testing.T, layers []vroot.Fs[vroot.File], names ...string) [][]string {
	t.Helper()
	var got [][]string
	for _, l := range layers {
		var has []string
		for _, n := range names {
			if _, err := l.Stat(n); err == nil {
				has = append(has, n)
			}
		}
		got = append(got, has)
	}
	return got
}

func closeOnCleanup(t *testing.T, c io.Closer) {
	t.Helper()
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
}

func TestCategoryOpensEveryLayerThatHasIt(t *testing.T) {
	r := newResourceDir(
		layer("low", "artifact/a/v/config.json", "machine/profile/m/x"),
		layer("mid", "machine/profile/m/y"),
		layer("high", "artifact/b/v/config.json"),
	)

	artifact, err := r.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, artifact)
	want := [][]string{{"a"}, {"b"}}
	if got := present(t, artifact.d.layers, "a", "b"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("artifact layers hold %v, want %v", got, want)
	}

	machine, err := r.MachineProfile()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, machine)
	want = [][]string{{"m/x"}, {"m/y"}}
	if got := present(t, machine.d.layers, "m/x", "m/y"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("machine layers hold %v, want %v", got, want)
	}
}

func TestCategoryInNoLayerOpensEmpty(t *testing.T) {
	r := newResourceDir(layer("low", "artifact/a/v/config.json"))

	unit, err := r.MachineUnit()
	if err != nil {
		t.Fatal(err)
	}
	if len(unit.d.layers) != 0 {
		t.Errorf("unit has %d layers, want 0", len(unit.d.layers))
	}
}

func TestNonDirectoryCategoryIsAnError(t *testing.T) {
	open := map[string]func(*ResourceDir) error{
		"MachineProfile":    func(r *ResourceDir) error { _, err := r.MachineProfile(); return err },
		"MachineUnit":       func(r *ResourceDir) error { _, err := r.MachineUnit(); return err },
		"AutomationProfile": func(r *ResourceDir) error { _, err := r.AutomationProfile(); return err },
		"AutomationUnit":    func(r *ResourceDir) error { _, err := r.AutomationUnit(); return err },
	}
	for file, names := range map[string][]string{
		"machine":            {"MachineProfile", "MachineUnit"},
		"machine/profile":    {"MachineProfile"},
		"machine/unit":       {"MachineProfile", "MachineUnit"}, // a profile takes its units from there
		"automation":         {"AutomationProfile", "AutomationUnit"},
		"automation/profile": {"AutomationProfile"},
		"automation/unit":    {"AutomationProfile", "AutomationUnit"},
	} {
		for _, name := range names {
			err := open[name](newResourceDir(layer("low"), layer("high", file)))
			if err == nil || !strings.Contains(err.Error(), "layer high") {
				t.Errorf("%s with a plain file at %s: err = %v, want one naming layer high", name, file, err)
			}
		}
	}
}

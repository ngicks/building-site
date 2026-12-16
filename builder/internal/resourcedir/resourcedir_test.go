package resourcedir

import (
	"io"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"
)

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
	r := New(
		layer("low", "artifact/a/config.json", "machine/m/x"),
		layer("mid", "machine/m/y"),
		layer("high", "artifact/b/config.json"),
	)

	artifact, err := r.Artifact()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, artifact)
	want := [][]string{{"a"}, {"b"}}
	if got := present(t, artifact.layers, "a", "b"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("artifact layers hold %v, want %v", got, want)
	}

	machine, err := r.Machine()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, machine)
	want = [][]string{{"m/x"}, {"m/y"}}
	if got := present(t, machine.layers, "m/x", "m/y"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("machine layers hold %v, want %v", got, want)
	}
}

func TestCategoryInNoLayerOpensEmpty(t *testing.T) {
	r := New(layer("low", "artifact/a/config.json"))

	builder, err := r.Builder()
	if err != nil {
		t.Fatal(err)
	}
	if len(builder.layers) != 0 {
		t.Errorf("builder has %d layers, want 0", len(builder.layers))
	}

	automation, err := r.Automation()
	if err != nil {
		t.Fatal(err)
	}
	if len(automation.layers) != 0 {
		t.Errorf("automation has %d layers, want 0", len(automation.layers))
	}
}

func TestNonDirectoryCategoryIsAnError(t *testing.T) {
	r := New(
		layer("low", "builder/Containerfile"),
		layer("high", "builder"),
	)

	if _, err := r.Builder(); err == nil {
		t.Fatal("Builder() succeeded with a plain file at builder in a layer")
	}
}

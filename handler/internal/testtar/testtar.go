// Package testtar writes zstd-compressed tar archives for tests.
package testtar

import (
	"archive/tar"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// Write writes a tar.zst at path holding files. A value starting with "-> "
// becomes a symlink to the rest of the value. Parent directories get their own
// entries, as tar.Writer.AddFS writes them in the builder.
func Write(t *testing.T, path string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw, err := zstd.NewWriter(f)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)

	dirs := map[string]bool{}
	for name := range files {
		for d := filepath.ToSlash(filepath.Dir(name)); d != "."; d = filepath.ToSlash(filepath.Dir(d)) {
			dirs[d] = true
		}
	}
	for _, d := range slices.Sorted(maps.Keys(dirs)) {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d + "/", Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		body := files[name]
		if target, ok := strings.CutPrefix(body, "-> "); ok {
			err = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeSymlink, Name: name, Linkname: target})
		} else {
			err = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Size: int64(len(body))})
			if err == nil {
				_, err = tw.Write([]byte(body))
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []func() error{tw.Close, zw.Close, f.Close} {
		if err := c(); err != nil {
			t.Fatal(err)
		}
	}
}

package resourcetar

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ngicks/go-fsys-helper/tarfs"
)

type entry struct {
	name string
	typ  byte
	mode int64
	link string
	body string
}

func pack(t *testing.T, fsys fs.FS) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Pack(&buf, fsys); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func entriesOf(t *testing.T, b []byte) []entry {
	t.Helper()
	var got []entry
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return got
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if h.Format != tar.FormatUSTAR || h.ModTime.Unix() != 0 || h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s carries data of the machine: %+v", h.Name, h)
		}
		got = append(got, entry{h.Name, h.Typeflag, h.Mode, h.Linkname, string(body)})
	}
}

// A checkout under another umask at another time packs to the same bytes.
func TestPackDependsOnlyOnTrackedData(t *testing.T) {
	checkout := func(dirPerm, plain, exec fs.FileMode, mtime time.Time) fs.FS {
		dir := t.TempDir()
		for _, d := range []string{"a", "a/b", "empty", "empty/nested"} {
			if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for name, perm := range map[string]fs.FileMode{
			"a/b/run.sh": exec, "a/b/_x": plain, "a/.gitkeep": plain, "a-b": plain,
		} {
			p := filepath.Join(dir, name)
			if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(p, perm); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(p, mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink("../a-b", filepath.Join(dir, "a", "link")); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "a"), dirPerm); err != nil {
			t.Fatal(err)
		}
		return os.DirFS(dir)
	}
	loose := pack(t, checkout(0o775, 0o664, 0o775, time.Unix(1_000_000_000, 5)))
	strict := pack(t, checkout(0o700, 0o600, 0o700, time.Unix(1_700_000_000, 0)))
	if !bytes.Equal(loose, strict) {
		t.Error("two checkouts of the same tree pack to different bytes")
	}

	want := []entry{
		{"./", tar.TypeDir, 0o755, "", ""},
		{"a/", tar.TypeDir, 0o755, "", ""},
		{"a-b", tar.TypeReg, 0o644, "", "a-b"},
		{"a/.gitkeep", tar.TypeReg, 0o644, "", "a/.gitkeep"},
		{"a/b/", tar.TypeDir, 0o755, "", ""},
		{"a/b/_x", tar.TypeReg, 0o644, "", "a/b/_x"},
		{"a/b/run.sh", tar.TypeReg, 0o755, "", "a/b/run.sh"},
		{"a/link", tar.TypeSymlink, 0o777, "../a-b", ""},
	}
	if got := entriesOf(t, loose); !slices.Equal(got, want) {
		t.Errorf("entries = %+v, want %+v", got, want)
	}

	fsys, err := tarfs.New(bytes.NewReader(loose), &tarfs.FsOption{HandleSymlink: true})
	if err != nil {
		t.Fatal(err)
	}
	if target, err := fsys.ReadLink("a/link"); err != nil || target != "../a-b" {
		t.Errorf("ReadLink = %q, %v", target, err)
	}
	if body, err := fs.ReadFile(fsys, "a/link"); err != nil || string(body) != "a-b" {
		t.Errorf("reading through the symlink = %q, %v", body, err)
	}
}

func TestPackRejects(t *testing.T) {
	for name, fsys := range map[string]fstest.MapFS{
		"a name USTAR cannot hold": {strings.Repeat("x", 101): {}},
		"a special file":           {"pipe": {Mode: fs.ModeNamedPipe}},
	} {
		if err := Pack(io.Discard, fsys); err == nil {
			t.Errorf("Pack accepted %s", name)
		}
	}
}

func TestWriteFileKeepsOldTarOnFailure(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "out.tar")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(dst, filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("WriteFile succeeded without a source dir")
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "old" {
		t.Errorf("out.tar = %q, %v", b, err)
	}
}

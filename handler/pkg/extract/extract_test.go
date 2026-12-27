package extract

import (
	"archive/tar"
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	seekable "github.com/SaveTheRbtz/zstd-seekable-format-go/pkg"
	"github.com/klauspost/compress/zstd"
)

type entry struct {
	hdr  tar.Header
	body string
}

func writeTarZst(t *testing.T, entries []entry) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.tar.zst")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw, err := zstd.NewWriter(f)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		hdr := e.hdr
		hdr.Size = int64(len(e.body))
		if err := tw.WriteHeader(&hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []func() error{tw.Close, zw.Close, f.Close} {
		if err := c(); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func dirEntry(name string) entry {
	return entry{hdr: tar.Header{Typeflag: tar.TypeDir, Name: name, Mode: 0o755}}
}

func fileEntry(name, body string, mode int64) entry {
	return entry{hdr: tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: mode}, body: body}
}

func TestTarZst(t *testing.T) {
	archive := writeTarZst(t, []entry{
		dirEntry("./"),
		dirEntry("usr/"),
		fileEntry("usr/local/bin/podman", "bin", 0o755),
		fileEntry("etc/containers/storage.conf", "conf", 0o644),
		{hdr: tar.Header{Typeflag: tar.TypeSymlink, Name: "usr/local/lib/gen", Linkname: "../bin/podman"}},
		{hdr: tar.Header{Typeflag: tar.TypeLink, Name: "usr/local/bin/podman2", Linkname: "usr/local/bin/podman"}},
		{hdr: tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header"}},
	})
	dst := t.TempDir()
	if err := TarZst(t.Context(), archive, dst); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(dst, "usr/local/bin/podman"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("podman mode = %v, want 0755", info.Mode().Perm())
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "etc/containers/storage.conf")); string(b) != "conf" {
		t.Errorf("storage.conf = %q", b)
	}
	if target, err := os.Readlink(filepath.Join(dst, "usr/local/lib/gen")); err != nil || target != "../bin/podman" {
		t.Errorf("symlink = %q, %v", target, err)
	}
	a, _ := os.Stat(filepath.Join(dst, "usr/local/bin/podman"))
	b, _ := os.Stat(filepath.Join(dst, "usr/local/bin/podman2"))
	if !os.SameFile(a, b) {
		t.Error("hardlink is not the same file")
	}
}

func TestTarZst_rejectsUnsafeEntries(t *testing.T) {
	cases := map[string][]entry{
		"dotdot":            {fileEntry("../escape", "x", 0o644)},
		"nested dotdot":     {fileEntry("a/../../escape", "x", 0o644)},
		"absolute":          {fileEntry("/etc/passwd", "x", 0o644)},
		"absolute symlink":  {{hdr: tar.Header{Typeflag: tar.TypeSymlink, Name: "l", Linkname: "/etc"}}},
		"escaping symlink":  {{hdr: tar.Header{Typeflag: tar.TypeSymlink, Name: "a/l", Linkname: "../../x"}}},
		"escaping hardlink": {{hdr: tar.Header{Typeflag: tar.TypeLink, Name: "l", Linkname: "../x"}}},
		"device":            {{hdr: tar.Header{Typeflag: tar.TypeChar, Name: "dev"}}},
		"fifo":              {{hdr: tar.Header{Typeflag: tar.TypeFifo, Name: "fifo"}}},
		// A symlink inside the tree pointing at a directory is fine to create,
		// but writing through it must not leave the root.
		"write through symlink": {
			{hdr: tar.Header{Typeflag: tar.TypeSymlink, Name: "a", Linkname: "."}},
			{hdr: tar.Header{Typeflag: tar.TypeSymlink, Name: "a/b", Linkname: "../.."}},
		},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			dst := filepath.Join(parent, "dst")
			if err := os.Mkdir(dst, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := TarZst(t.Context(), writeTarZst(t, entries), dst); err == nil {
				t.Fatal("want error")
			}
			if _, err := os.Lstat(filepath.Join(parent, "escape")); err == nil {
				t.Error("entry escaped the destination")
			}
		})
	}
}

func TestTarZst_notZstd(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(p, []byte("plain text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := TarZst(t.Context(), p, t.TempDir()); err == nil {
		t.Error("want error for a non-zstd file")
	}
}

// The builder writes seekable zstd: ordinary frames plus a skippable seek
// table frame, written in ~1 MiB frames.
func TestTarZst_seekableFormat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.tar.zst")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	sw, err := seekable.NewWriter(f, enc)
	if err != nil {
		t.Fatal(err)
	}
	bw := bufio.NewWriterSize(sw, 1<<20)
	tw := tar.NewWriter(bw)
	big := strings.Repeat("0123456789abcdef", 1<<17) // 2 MiB, several frames
	for name, body := range map[string]string{"a/big": big, "tag": "v1\n"} {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []func() error{tw.Close, bw.Flush, sw.Close, enc.Close, f.Close} {
		if err := c(); err != nil {
			t.Fatal(err)
		}
	}

	dst := t.TempDir()
	if err := TarZst(t.Context(), p, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "a/big")); string(b) != big {
		t.Errorf("a/big has %d bytes, want %d", len(b), len(big))
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "tag")); string(b) != "v1\n" {
		t.Errorf("tag = %q", b)
	}
}

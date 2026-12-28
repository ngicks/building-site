// Package resourcetar packs a resource tree into a reproducible tar.
package resourcetar

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
)

// WriteFile packs the directory src into the tar file dst.
func WriteFile(dst, src string) error {
	// The whole tar is built first, so a failure leaves the old dst alone.
	var buf bytes.Buffer
	if err := Pack(&buf, os.DirFS(src)); err != nil {
		return fmt.Errorf("packing %s: %w", src, err)
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", dst, err)
	}
	return nil
}

// Pack writes the tree fsys to w as a tar. Entry paths are relative to the
// root of fsys, and the root itself is the entry "./".
//
// Every checkout of the same commit gives the same bytes, so Pack keeps only
// what git tracks: names, contents, symlink targets and whether a file is
// executable. It leaves out a dir without any file below it, since a checkout
// does not have it.
func Pack(w io.Writer, fsys fs.FS) error {
	entries, err := collect(fsys)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	// A dir sorts before everything below it.
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		if err := writeEntry(tw, fsys, name, entries[name]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return tw.Close()
}

// collect returns the mode of every file of fsys and of the dirs above them.
func collect(fsys fs.FS) (map[string]fs.FileMode, error) {
	// tarfs stamps a missing root entry with the current time.
	entries := map[string]fs.FileMode{".": fs.ModeDir}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entries[name] = info.Mode()
		// tarfs panics on a dir that has no entry of its own.
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			entries[dir] = fs.ModeDir
		}
		return nil
	})
	return entries, err
}

func writeEntry(tw *tar.Writer, fsys fs.FS, name string, mode fs.FileMode) error {
	// tar.FileInfoHeader is not used, since it takes the owner and the times
	// from the OS. USTAR has no extended records: a name it cannot hold is an
	// error instead of a silent switch to another format.
	h := &tar.Header{Name: name, Format: tar.FormatUSTAR}
	switch {
	case mode.IsDir():
		h.Typeflag = tar.TypeDir
		h.Name += "/"
		h.Mode = 0o755
		return tw.WriteHeader(h)
	case mode&fs.ModeSymlink != 0:
		target, err := fs.ReadLink(fsys, name)
		if err != nil {
			return err
		}
		h.Typeflag = tar.TypeSymlink
		h.Linkname = target
		h.Mode = 0o777
		return tw.WriteHeader(h)
	case mode.IsRegular():
		return writeRegular(tw, fsys, h, mode)
	default:
		return fmt.Errorf("unsupported file type %v", mode.Type())
	}
}

func writeRegular(tw *tar.Writer, fsys fs.FS, h *tar.Header, mode fs.FileMode) error {
	body, err := fs.ReadFile(fsys, h.Name)
	if err != nil {
		return err
	}
	h.Typeflag = tar.TypeReg
	h.Size = int64(len(body))
	h.Mode = 0o644
	if mode&0o111 != 0 {
		h.Mode = 0o755
	}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	_, err = tw.Write(body)
	return err
}

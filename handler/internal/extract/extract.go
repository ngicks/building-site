// Package extract unpacks zstd-compressed tar archives safely.
package extract

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// TarZst unpacks the zstd-compressed tar at archivePath into the existing
// directory dir.
//
// The builder writes seekable zstd, which is a sequence of ordinary zstd
// frames plus a skippable seek-table frame, so a streaming decoder reads it
// without the seekable library.
//
// All writes go through an os.Root on dir, so no entry can escape dir through
// "..", an absolute name or a symlink planted by an earlier entry. Symlink and
// hardlink targets must also stay inside dir. Only directories, regular files,
// symlinks and hardlinks are accepted.
func TarZst(ctx context.Context, archivePath, dir string) (err error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	dec, err := zstd.NewReader(f)
	if err != nil {
		return err
	}
	defer dec.Close()

	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := root.Close(); err == nil {
			err = cerr
		}
	}()

	tr := tar.NewReader(dec)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading %s: %w", archivePath, err)
		}
		if err := writeEntry(root, hdr, tr); err != nil {
			return fmt.Errorf("extracting %q: %w", hdr.Name, err)
		}
	}
}

func writeEntry(root *os.Root, hdr *tar.Header, r io.Reader) error {
	if hdr.Typeflag == tar.TypeXGlobalHeader {
		return nil
	}
	name, err := entryName(hdr.Name)
	if err != nil {
		return err
	}
	if name == "." {
		return nil
	}
	if dir := path.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	perm := fs.FileMode(hdr.Mode).Perm()
	switch hdr.Typeflag {
	case tar.TypeDir:
		// The owner keeps write access so later entries and steps can fill the
		// directory.
		if err := root.MkdirAll(name, perm|0o700); err != nil {
			return err
		}
		return root.Chmod(name, perm|0o700)
	case tar.TypeReg:
		out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, r); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		// OpenFile's perm is filtered by the umask.
		return root.Chmod(name, perm)
	case tar.TypeSymlink:
		if !linkStaysInside(name, hdr.Linkname) {
			return fmt.Errorf("symlink target %q leaves the tree", hdr.Linkname)
		}
		return root.Symlink(hdr.Linkname, name)
	case tar.TypeLink:
		target, err := entryName(hdr.Linkname)
		if err != nil {
			return fmt.Errorf("hardlink target: %w", err)
		}
		return root.Link(target, name)
	default:
		return fmt.Errorf("unsupported entry type %q", hdr.Typeflag)
	}
}

// entryName cleans a tar entry name and rejects names that are absolute or
// climb out of the tree.
func entryName(name string) (string, error) {
	cleaned := path.Clean(strings.TrimPrefix(name, "./"))
	if path.IsAbs(name) || !fs.ValidPath(cleaned) {
		return "", fmt.Errorf("unsafe path %q", name)
	}
	return cleaned, nil
}

// linkStaysInside reports whether a symlink at name pointing to target
// resolves lexically inside the tree. os.Root would refuse to follow an
// escaping link anyway, but users of the installed tree would not.
func linkStaysInside(name, target string) bool {
	if target == "" || path.IsAbs(target) {
		return false
	}
	return fs.ValidPath(path.Join(path.Dir(name), target))
}

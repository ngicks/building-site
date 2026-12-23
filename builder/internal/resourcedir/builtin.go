package resourcedir

import (
	"io/fs"
	"syscall"
)

// builtinFs makes the embedded resource tree a layer.
//
// It adds fs.ReadLinkFS, which vroot.FromIoFs wants. The tree has no symlinks.
//
// Dirty workaround: embed.FS drops file modes and reports 0444 for files and
// 0555 for dirs. Stat and Lstat report 0644 and 0755 instead, since a machine
// takes the modes of its units and rootfs from the layer. Any other mode of an
// embedded file, such as an exec bit, stays lost.
type builtinFs struct {
	fs.FS
}

func (f builtinFs) ReadLink(name string) (string, error) {
	if _, err := f.Lstat(name); err != nil {
		return "", err
	}
	return "", &fs.PathError{Op: "readlink", Path: name, Err: syscall.EINVAL}
}

func (f builtinFs) Lstat(name string) (fs.FileInfo, error) { return f.Stat(name) }

func (f builtinFs) Stat(name string) (fs.FileInfo, error) {
	info, err := fs.Stat(f.FS, name)
	if err != nil {
		return nil, err
	}
	return builtinInfo{info}, nil
}

type builtinInfo struct {
	fs.FileInfo
}

func (i builtinInfo) Mode() fs.FileMode {
	if i.IsDir() {
		return i.FileInfo.Mode().Type() | 0o755
	}
	return i.FileInfo.Mode().Type() | 0o644
}

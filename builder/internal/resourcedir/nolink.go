package resourcedir

import (
	"io/fs"
	"syscall"
)

// noLinkFs adds fs.ReadLinkFS to an fs.FS that has no symlinks, such as
// embed.FS, so that vroot.FromIoFs accepts it.
type noLinkFs struct {
	fs.FS
}

func (f noLinkFs) ReadLink(name string) (string, error) {
	if _, err := f.Lstat(name); err != nil {
		return "", err
	}
	return "", &fs.PathError{Op: "readlink", Path: name, Err: syscall.EINVAL}
}

func (f noLinkFs) Lstat(name string) (fs.FileInfo, error) {
	return fs.Stat(f.FS, name)
}

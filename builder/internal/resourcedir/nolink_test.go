package resourcedir

import (
	"embed"
	"errors"
	"io/fs"
	"testing"

	"github.com/ngicks/go-fsys-helper/vroot"
)

//go:embed testdata
var testdata embed.FS

func TestNoLinkFsAdaptsEmbedFs(t *testing.T) {
	l := vroot.FromIoFs(noLinkFs{testdata}, "embed")

	info, err := l.Lstat("testdata/machine/m/lima.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Errorf("Lstat mode = %v, want a regular file", info.Mode())
	}
	if _, err := l.Lstat("testdata/none"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Lstat of a missing file: err = %v, want fs.ErrNotExist", err)
	}
	if _, err := l.ReadLink("testdata/machine/m/lima.yaml"); err == nil {
		t.Error("ReadLink of a regular file succeeded")
	}
	if _, err := l.ReadLink("testdata/none"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadLink of a missing file: err = %v, want fs.ErrNotExist", err)
	}

	sub, err := fs.Sub(testdata, "testdata")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Open(sub, nil)
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, r)
	u, err := openMachine(t, r, "m")
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, u.Fs(), "lima.yaml"); got != "embedded\n" {
		t.Errorf("lima.yaml = %q", got)
	}
}

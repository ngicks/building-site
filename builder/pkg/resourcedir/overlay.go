package resourcedir

import (
	"github.com/ngicks/go-fsys-helper/fsutil/errdef"
	"github.com/ngicks/go-fsys-helper/vroot"
	"github.com/ngicks/go-fsys-helper/vroot-adapter/overlayfs"
	"github.com/ngicks/go-fsys-helper/vroot/memfs"
)

// newMergedView stacks the definition dirs of chain, child first, into one
// read-only tree. A file of a dir hides the same path of the dirs after it.
// The view leaves out the paths in hidden, whichever dir has them. Closing the
// view leaves the definition dirs open.
//
// overlayfs needs a writable canonical top. The top here is an empty memfs
// with a store that holds hidden as whiteouts and refuses every new mark, so
// building the view touches no disk. The view is wrapped read-only, so nothing
// is ever copied up into the top.
func newMergedView(chain []definitionDir, hidden ...string) (vroot.Fs[vroot.File], error) {
	top, err := overlayfs.NewDataSourceCanonicalStore(memfs.New("merged"), fixedMarkStore{whiteouts: hidden})
	if err != nil {
		return nil, err
	}
	lowers := make([]*overlayfs.DataSource, 0, len(chain))
	for _, d := range chain {
		// The overlay closes its layers, but the definition dirs belong to the
		// category dir, which closes them itself.
		lowers = append(lowers, overlayfs.NewDataSource[vroot.File](noCloseFs{d.fsys}))
	}
	ovl, err := overlayfs.New(top, lowers, nil)
	if err != nil {
		_ = top.Close()
		return nil, err
	}
	return vroot.Widen(vroot.NewReadOnlyFs[vroot.File](ovl)), nil
}

type noCloseFs struct {
	vroot.Fs[vroot.File]
}

func (noCloseFs) Close() error { return nil }

// fixedMarkStore is an overlayfs.MetadataStore that holds whiteouts and refuses
// every change.
type fixedMarkStore struct {
	whiteouts []string
}

func (s fixedMarkStore) Load() (whiteouts, opaques []string, err error) {
	return s.whiteouts, nil, nil
}
func (fixedMarkStore) SetWhiteout(string) error   { return errdef.EROFS }
func (fixedMarkStore) ClearWhiteout(string) error { return errdef.EROFS }
func (fixedMarkStore) SetOpaque(string) error     { return errdef.EROFS }
func (fixedMarkStore) ClearOpaque(string) error   { return errdef.EROFS }
func (fixedMarkStore) Close() error               { return nil }

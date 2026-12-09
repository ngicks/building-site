package step

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ngicks/building-site/handler/internal/kind"
	"github.com/ngicks/building-site/handler/internal/tmpl"
)

// symlink creates a temporary link next to path and renames it over path, so
// readers see either the old or the new target and never a missing link.
func (r *runner) symlink(s *kind.SymlinkStep) error {
	p, err := tmpl.Render("symlink.path", s.Path, r.data)
	if err != nil {
		return err
	}
	target, err := tmpl.Render("symlink.target", s.Target, r.data)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(p) {
		return fmt.Errorf("symlink.path %q is not absolute", p)
	}
	if info, err := os.Lstat(p); err == nil && info.IsDir() {
		return fmt.Errorf("symlink.path %s is an existing directory", p)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(p), "."+filepath.Base(p)+".tmp-"+rand.Text())
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

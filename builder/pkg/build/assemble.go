package build

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ngicks/building-site/builder/pkg/resourcedir/configjson"
)

// assemble prunes, overlays and stamps the built tree at treeDir as the
// artifact's assemble block declares. overlay is nil when the block names no
// overlay.
func assemble(ctx context.Context, treeDir string, a configjson.Assemble, overlay fs.FS, version string) error {
	if info, err := os.Stat(treeDir); err != nil {
		return fmt.Errorf("built tree: %w", err)
	} else if !info.IsDir() {
		return fmt.Errorf("built tree %s is not a directory", treeDir)
	}
	for _, dir := range a.Prune {
		if err := os.RemoveAll(filepath.Join(treeDir, filepath.FromSlash(dir))); err != nil {
			return fmt.Errorf("pruning %s: %w", dir, err)
		}
	}
	if overlay != nil {
		if err := copyOver(ctx, overlay, treeDir); err != nil {
			return fmt.Errorf("copying overlay: %w", err)
		}
	}
	if a.VersionFile != "" {
		// The stamped version rides in the archive so a consumer can tell
		// which version it holds without trusting the file name.
		p := filepath.Join(treeDir, filepath.FromSlash(a.VersionFile))
		if err := os.WriteFile(p, []byte(version+"\n"), 0o644); err != nil {
			return fmt.Errorf("stamping version: %w", err)
		}
	}
	return nil
}

// copyOver copies every regular file in src into dst, overwriting existing
// files. It does not use os.CopyFS, which refuses to overwrite.
func copyOver(ctx context.Context, src fs.FS, dst string) error {
	return fs.WalkDir(src, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(dst, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("overlay contains non-regular file: %s", path)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		// The other bits of a layer dir depend on the umask of its checkout, so
		// only the exec bit of the source mode is meaningful.
		perm := os.FileMode(0o644)
		if info.Mode().Perm()&0o111 != 0 {
			perm = 0o755
		}
		// Remove first so the new perm applies and an upstream symlink is
		// replaced instead of written through. WriteFile keeps an existing
		// file's mode.
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return os.WriteFile(target, data, perm)
	})
}

package step

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/ngicks/building-site/handler/internal/kind"
	"github.com/ngicks/building-site/handler/internal/tmpl"
)

// TemplateSuffix marks an overlay file that is rendered as a template and
// written without the suffix.
const TemplateSuffix = ".tmpl"

type overlayEntry struct {
	src, dst string
	dir      bool
	template bool
	exec     bool
}

// overlay copies a directory of the kind directory over the tree. It creates
// directories, overwrites files and replaces an existing symlink instead of
// writing through it.
func (r *runner) overlay(ctx context.Context, s *kind.OverlayStep) error {
	if r.final == "" {
		return errors.New("overlay needs a preceding extract step")
	}
	if r.kindDir == nil {
		return errors.New("overlay needs the kind directory")
	}
	src, err := fs.Sub(r.kindDir, s.From)
	if err != nil {
		return fmt.Errorf("overlay.from: %w", err)
	}
	// Planning the whole overlay first means a bad source fails the step
	// before it writes anything.
	entries, err := planOverlay(src)
	if err != nil {
		return fmt.Errorf("overlay %s: %w", s.From, err)
	}

	root, err := os.OpenRoot(r.treeDir())
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.dir {
			if err := root.MkdirAll(e.dst, 0o755); err != nil {
				return err
			}
			continue
		}
		b, err := fs.ReadFile(src, e.src)
		if err != nil {
			return err
		}
		if e.template {
			out, err := tmpl.Render("overlay "+path.Join(s.From, e.src), string(b), r.data)
			if err != nil {
				return err
			}
			b = []byte(out)
		}
		perm := os.FileMode(0o644)
		if e.exec {
			perm = 0o755
		}
		// Remove first so the new perm applies and an upstream symlink is
		// replaced instead of written through. WriteFile keeps an existing
		// file's mode.
		if err := root.Remove(e.dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := root.WriteFile(e.dst, b, perm); err != nil {
			return err
		}
	}
	return nil
}

// planOverlay lists src in walk order, so every directory precedes its
// contents, and maps each file to its destination name.
func planOverlay(src fs.FS) ([]overlayEntry, error) {
	var entries []overlayEntry
	sources := map[string]string{}
	err := fs.WalkDir(src, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if d.IsDir() {
			sources[name] = name
			entries = append(entries, overlayEntry{src: name, dst: name, dir: true})
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", name)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		e := overlayEntry{
			src: name,
			dst: name,
			// embed.FS reports every file as 0444, so only the exec bit of
			// the source mode is meaningful.
			exec: info.Mode().Perm()&0o111 != 0,
		}
		if trimmed, ok := strings.CutSuffix(name, TemplateSuffix); ok {
			if path.Base(name) == TemplateSuffix {
				return fmt.Errorf("%s has no name before %s", name, TemplateSuffix)
			}
			e.dst, e.template = trimmed, true
		}
		if other, ok := sources[e.dst]; ok {
			return fmt.Errorf("%s and %s both write %s", other, name, e.dst)
		}
		sources[e.dst] = name
		entries = append(entries, e)
		return nil
	})
	return entries, err
}

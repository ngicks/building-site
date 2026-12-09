package step

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"github.com/ngicks/building-site/handler/internal/kind"
)

// remove deletes every entry of the tree that a glob matches, recursively. A
// glob that matches nothing is fine: it masks something upstream may or may
// not ship.
func (r *runner) remove(ctx context.Context, s *kind.RemoveStep) error {
	if r.final == "" {
		return errors.New("remove needs a preceding extract step")
	}
	root, err := os.OpenRoot(r.treeDir())
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	// Matches are collected first so the walk never reads a directory it has
	// already deleted.
	var matched []string
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		ok, err := matchAny("remove.glob", s.Glob, name)
		if err != nil || !ok {
			return err
		}
		matched = append(matched, name)
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, name := range matched {
		// RemoveAll on a symlink removes the link, never its target.
		if err := root.RemoveAll(name); err != nil {
			return err
		}
	}
	return nil
}

// Package step runs the steps of a kind definition. It is kind-agnostic:
// everything it does is driven by the definition.
package step

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ngicks/building-site/handler/internal/extract"
	"github.com/ngicks/building-site/handler/internal/kind"
	"github.com/ngicks/building-site/handler/internal/tmpl"
)

// Run executes steps against the artifact at archive and returns the final
// path of the extracted tree, or "" when no step extracts. kindDir is the kind
// directory that overlay steps copy from.
//
// The extracted tree is staged next to its destination. It replaces the
// destination before the first symlink step or after the last step,
// whichever comes first, so a failure leaves neither a partial tree nor a
// link to one.
func Run(ctx context.Context, archive string, kindDir fs.FS, steps []kind.Step, data tmpl.Data) (dest string, err error) {
	r := runner{archive: archive, kindDir: kindDir, data: data}
	defer func() {
		if r.staging != "" {
			_ = os.RemoveAll(r.staging)
		}
	}()
	for i, s := range steps {
		if err := r.run(ctx, s); err != nil {
			return "", fmt.Errorf("steps[%d]: %w", i, err)
		}
	}
	if err := r.commit(); err != nil {
		return "", err
	}
	return r.final, nil
}

type runner struct {
	archive string
	kindDir fs.FS
	data    tmpl.Data
	// staging holds the extracted tree until commit moves it to final.
	staging string
	final   string
}

func (r *runner) run(ctx context.Context, s kind.Step) error {
	switch {
	case s.Extract != nil:
		return r.extract(ctx, s.Extract)
	case s.Remove != nil:
		return r.remove(ctx, s.Remove)
	case s.Overlay != nil:
		return r.overlay(ctx, s.Overlay)
	case s.Replace != nil:
		return r.replace(ctx, s.Replace)
	case s.Symlink != nil:
		if err := r.commit(); err != nil {
			return err
		}
		return r.symlink(s.Symlink)
	default:
		return errors.New("empty step")
	}
}

func (r *runner) extract(ctx context.Context, s *kind.ExtractStep) error {
	if r.final != "" {
		return errors.New("only one extract step is allowed")
	}
	to, err := tmpl.Render("extract.to", s.To, r.data)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(to) {
		return fmt.Errorf("extract.to %q is not absolute", to)
	}
	to = filepath.Clean(to)
	parent := filepath.Dir(to)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, "."+filepath.Base(to)+".tmp-*")
	if err != nil {
		return err
	}
	r.staging = staging
	r.final = to
	if err := extract.TarZst(ctx, r.archive, staging); err != nil {
		return err
	}
	// MkdirTemp creates 0700; an installed tree is not private.
	if err := os.Chmod(staging, 0o755); err != nil {
		return err
	}
	r.data = r.data.With("Dest", to)
	return nil
}

// treeDir is where the extracted tree currently lives.
func (r *runner) treeDir() string {
	if r.staging != "" {
		return r.staging
	}
	return r.final
}

// commit moves the staged tree to its final path. An existing tree at that
// path, such as a previous install of the same version, is moved aside first
// and removed only after the new tree is in place.
func (r *runner) commit() error {
	if r.staging == "" {
		return nil
	}
	parent := filepath.Dir(r.final)
	var old string
	if _, err := os.Lstat(r.final); err == nil {
		// A random name instead of a reserved empty directory: renaming a
		// directory onto an empty one fails with EEXIST on some filesystems.
		old = filepath.Join(parent, "."+filepath.Base(r.final)+".old-"+rand.Text())
		if err := os.Rename(r.final, old); err != nil {
			return fmt.Errorf("moving aside %s: %w", r.final, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(r.staging, r.final); err != nil {
		if old != "" {
			_ = os.Rename(old, r.final)
		}
		return fmt.Errorf("publishing %s: %w", r.final, err)
	}
	r.staging = ""
	if old != "" {
		if err := os.RemoveAll(old); err != nil {
			return fmt.Errorf("removing previous tree: %w", err)
		}
	}
	return nil
}

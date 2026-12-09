package step

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/ngicks/building-site/handler/internal/kind"
	"github.com/ngicks/building-site/handler/internal/tmpl"
)

func (r *runner) replace(ctx context.Context, s *kind.ReplaceStep) error {
	if r.final == "" {
		return errors.New("replace needs a preceding extract step")
	}
	var globs []string
	for _, g := range s.Glob {
		rendered, err := tmpl.Render("replace.glob", g, r.data)
		if err != nil {
			return err
		}
		if !fs.ValidPath(rendered) {
			return fmt.Errorf("replace.glob %q must be relative to the tree", rendered)
		}
		globs = append(globs, rendered)
	}
	args := make([]string, 0, 2*len(s.Pairs))
	for _, p := range s.Pairs {
		from, err := tmpl.Render("replace.from", p.From, r.data)
		if err != nil {
			return err
		}
		to, err := tmpl.Render("replace.to", p.To, r.data)
		if err != nil {
			return err
		}
		args = append(args, from, to)
	}
	// strings.Replacer prefers the earliest listed pair at a given position,
	// which is the order the definition promises.
	rep := strings.NewReplacer(args...)
	var lines *regexp.Regexp
	if s.Lines != "" {
		var err error
		if lines, err = regexp.Compile(s.Lines); err != nil {
			return fmt.Errorf("replace.lines: %w", err)
		}
	}

	root, err := os.OpenRoot(r.treeDir())
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	return fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Symlinks are skipped so a rewrite never reaches through a link.
		if !d.Type().IsRegular() {
			return nil
		}
		ok, err := matchAny("replace.glob", globs, name)
		if err != nil || !ok {
			return err
		}
		b, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		out := rewrite(string(b), rep, lines)
		if out == string(b) {
			return nil
		}
		// WriteFile on an existing file keeps its mode.
		return root.WriteFile(name, []byte(out), 0)
	})
}

func matchAny(field string, globs []string, name string) (bool, error) {
	for _, g := range globs {
		ok, err := matchGlob(g, name)
		if err != nil {
			return false, fmt.Errorf("%s %q: %w", field, g, err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func rewrite(content string, rep *strings.Replacer, lines *regexp.Regexp) string {
	if lines == nil {
		return rep.Replace(content)
	}
	ls := strings.Split(content, "\n")
	for i, l := range ls {
		if lines.MatchString(l) {
			ls[i] = rep.Replace(l)
		}
	}
	return strings.Join(ls, "\n")
}

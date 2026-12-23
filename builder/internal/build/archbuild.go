package build

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
	"github.com/ngicks/building-site/builder/internal/tmpl"
)

// runner runs the build script of one arch somewhere the host can read the
// result back from. A new runner type implements this interface and gets a
// case in Builder.newRunner.
type runner interface {
	// prepare makes the environment for j ready before the source checkout.
	prepare(ctx context.Context, j job) error
	// run runs the build for j against the checked-out source.
	run(ctx context.Context, j job) error
	// finish releases resources after j's output is packed. It only logs
	// failures: a finished build stays valid.
	finish(ctx context.Context, j job)
}

// job is one arch of one artifact build.
type job struct {
	name    string
	arch    artifact.Arch
	workDir string
	// sourceDir is the checkout's path relative to workDir.
	sourceDir string
	data      tmpl.Data
}

type archBuild struct {
	b       *Builder
	cfg     configjson.OciArtifact
	runner  runner
	overlay fs.FS
	log     io.Writer
	job     job
	outDir  string
}

func (a archBuild) run(ctx context.Context) (string, error) {
	j := a.job
	if err := a.runner.prepare(ctx, j); err != nil {
		return "", err
	}

	src := filepath.Join(j.workDir, filepath.FromSlash(j.sourceDir))
	if err := a.fetch(ctx, src, j); err != nil {
		return "", err
	}

	_, _ = fmt.Fprintf(a.log, "building %s %s for %s\n", j.name, j.data["Version"], j.data["Platform"])
	if err := a.runner.run(ctx, j); err != nil {
		return "", err
	}

	from, err := tmpl.Render("assemble.from", a.cfg.Assemble.From, j.data)
	if err != nil {
		return "", err
	}
	if !fs.ValidPath(from) {
		return "", fmt.Errorf("assemble.from %q must be a relative slash path without a .. element", from)
	}
	tree := filepath.Join(src, filepath.FromSlash(from))
	version, _ := j.data["Version"].(string)
	if err := assemble(ctx, tree, a.cfg.Assemble, a.overlay, version); err != nil {
		return "", err
	}

	name, err := tmpl.Render("pack.name", a.cfg.Pack.Name, j.data)
	if err != nil {
		return "", err
	}
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return "", fmt.Errorf("pack.name %q must render to a file name", name)
	}
	out := filepath.Join(a.outDir, name)
	if err := pack(a.cfg.Pack.Format, tree, out); err != nil {
		return "", fmt.Errorf("packing: %w", err)
	}
	_, _ = fmt.Fprintf(a.log, "wrote %s\n", out)

	a.runner.finish(ctx, j)
	return out, nil
}

// fetch checks the source out into src.
func (a archBuild) fetch(ctx context.Context, src string, j job) error {
	switch s := a.cfg.Source.Value().(type) {
	case configjson.GitSource:
		// git runs on the host, so the build environment needs no git and no
		// network credentials. The checkout sits in the work dir the runner
		// shares with the host.
		ref, err := tmpl.Render("source.ref", s.Ref, j.data)
		if err != nil {
			return err
		}
		if err := a.b.checkout(ctx, src, s.Url, ref); err != nil {
			return fmt.Errorf("checking out %s at %s: %w", s.Url, ref, err)
		}
		return nil
	default:
		return fmt.Errorf("source %T is not supported", s)
	}
}

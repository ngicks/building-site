// Package build runs artifact builds as their config.json declares. It holds
// no artifact-specific code: a new kind of build needs a new generic
// capability here, selected by config.
package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/tmpl"
)

type Option struct {
	Def *artifact.Definition
	// BaseDir is the artifact's cache dir. Work dirs go to
	// <BaseDir>/work/<arch> and packed artifacts to <BaseDir>/out.
	BaseDir string
	// Archs overrides the config's archs.
	Archs []string
	// Version overrides the config's version.
	Version  string
	Recreate bool
	// Confirm is asked before a VM is created or recreated. Nil skips the
	// prompt. A false answer aborts the build.
	Confirm func(prompt string) (bool, error)
	// Log receives progress messages. Nil discards them.
	Log io.Writer
}

type Builder struct {
	// limactl is nil when Lima is not installed; only a lima runner needs it.
	limactl  vmDriver
	checkout func(ctx context.Context, dir, url, ref string) error
	cpus     int
	memory   func() (string, error)
}

// NewBuilder returns a Builder. cli may be nil when no artifact to build
// uses the lima runner.
func NewBuilder(cli *limactl.Cli) *Builder {
	b := &Builder{
		checkout: gitCheckout,
		cpus:     runtime.NumCPU(),
		memory:   limactl.HostSizedMemory,
	}
	// A nil *limactl.Cli stored in the interface would compare non-nil and hide
	// the missing-limactl error behind a nil dereference.
	if cli != nil {
		b.limactl = cli
	}
	return b
}

// Build builds one packed artifact per target arch and returns their paths in
// arch order.
//
// The archs are built one after another. Each VM takes up to half of the
// host's RAM, and parallel builds would also interleave their output and
// confirm prompts on the terminal.
func (b *Builder) Build(ctx context.Context, opt Option) ([]string, error) {
	if opt.Def == nil {
		return nil, errors.New("artifact definition is required")
	}
	if opt.BaseDir == "" {
		return nil, errors.New("base dir is required")
	}
	cfg := opt.Def.Config
	archs, err := cfg.TargetArchs(opt.Archs)
	if err != nil {
		return nil, err
	}
	version := cfg.Version
	if opt.Version != "" {
		version = opt.Version
	}
	baseDir, err := filepath.Abs(opt.BaseDir)
	if err != nil {
		return nil, err
	}
	if opt.Log == nil {
		opt.Log = io.Discard
	}
	run, err := b.newRunner(opt)
	if err != nil {
		return nil, err
	}
	var overlay fs.FS
	if cfg.Assemble.Overlay != "" {
		if overlay, err = fs.Sub(opt.Def.Dir, cfg.Assemble.Overlay); err != nil {
			return nil, err
		}
	}
	outputs := make([]string, 0, len(archs))
	for _, arch := range archs {
		a := archBuild{
			b:       b,
			cfg:     cfg,
			runner:  run,
			overlay: overlay,
			log:     opt.Log,
			job: job{
				name:      opt.Def.Name,
				arch:      arch,
				workDir:   filepath.Join(baseDir, "work", arch.String()),
				sourceDir: cfg.Source.Dir,
				data: tmpl.Data{
					"Name":     opt.Def.Name,
					"Version":  version,
					"Arch":     arch.String(),
					"Platform": arch.Platform(),
				},
			},
			outDir: filepath.Join(baseDir, "out"),
		}
		out, err := a.run(ctx)
		if err != nil {
			return outputs, fmt.Errorf("%s: %w", arch, err)
		}
		outputs = append(outputs, out)
	}
	return outputs, nil
}

// InstanceName returns the VM instance name used for the artifact name and
// arch.
func InstanceName(name string, arch artifact.Arch) string {
	return "building-site-" + strings.ReplaceAll(name, "/", "-") + "-" + arch.String()
}

func (b *Builder) newRunner(opt Option) (runner, error) {
	r := opt.Def.Config.Runner
	switch r.Type {
	case artifact.RunnerLima:
		if b.limactl == nil {
			return nil, errors.New("runner lima needs limactl")
		}
		script, err := fs.ReadFile(opt.Def.Dir, r.Lima.Script)
		if err != nil {
			return nil, err
		}
		return &limaRunner{
			vm:       b.limactl,
			cpus:     b.cpus,
			memory:   b.memory,
			def:      opt.Def,
			cfg:      *r.Lima,
			script:   string(script),
			recreate: opt.Recreate,
			confirm:  opt.Confirm,
			log:      opt.Log,
		}, nil
	default:
		return nil, fmt.Errorf("runner.type %q is not supported", r.Type)
	}
}

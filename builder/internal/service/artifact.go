// Package service composes resource resolution, cache paths and the build
// engine into the operations the CLI exposes.
package service

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	buildingsite "github.com/ngicks/building-site/builder"
	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/build"
	"github.com/ngicks/building-site/builder/internal/cfg"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/resource"
)

type BuildArtifactOption struct {
	// ResourceDirs are extra resource layers, lowest precedence first, on top
	// of the built-in resource tree.
	ResourceDirs []string
	// Name is the artifact name, a slash path relative to resource/artifact.
	Name string
	// Archs overrides the artifact's default archs.
	Archs []string
	// Version overrides the artifact's default version.
	Version  string
	Recreate bool
	// Confirm is asked before a VM is created or recreated. Nil skips the
	// prompt.
	Confirm func(prompt string) (bool, error)
	// Log receives progress messages. Nil discards them.
	Log io.Writer
}

// BuildArtifact builds the named artifact and returns the packed outputs.
func BuildArtifact(ctx context.Context, opt BuildArtifactOption) ([]string, error) {
	set, err := resource.Open(buildingsite.Resource(), opt.ResourceDirs)
	if err != nil {
		return nil, err
	}
	dir, err := set.Artifact(opt.Name)
	if err != nil {
		return nil, err
	}
	def, err := artifact.Load(opt.Name, dir)
	if err != nil {
		return nil, err
	}
	base, err := cfg.CacheDir()
	if err != nil {
		return nil, err
	}

	var cli *limactl.Cli
	if def.Config.Runner.Type == artifact.RunnerLima {
		if cli, err = limactl.Find(); err != nil {
			return nil, err
		}
	}

	outputs, err := build.NewBuilder(cli).Build(ctx, build.Option{
		Def:      def,
		BaseDir:  filepath.Join(base, filepath.FromSlash(opt.Name)),
		Archs:    opt.Archs,
		Version:  opt.Version,
		Recreate: opt.Recreate,
		Confirm:  opt.Confirm,
		Log:      opt.Log,
	})
	if err != nil {
		return outputs, fmt.Errorf("building %s: %w", opt.Name, err)
	}
	return outputs, nil
}

// ListArtifacts returns the artifact names over the resource layers.
func ListArtifacts(resourceDirs []string) ([]string, error) {
	set, err := resource.Open(buildingsite.Resource(), resourceDirs)
	if err != nil {
		return nil, err
	}
	return set.Artifacts()
}

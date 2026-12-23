// Package service composes resource resolution, cache paths and the build
// engine into the operations the CLI exposes.
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	buildingsite "github.com/ngicks/building-site/builder"
	"github.com/ngicks/building-site/builder/internal/build"
	"github.com/ngicks/building-site/builder/internal/cfg"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/resourcedir"
	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

type BuildArtifactOption struct {
	// ResourceDirs are extra resource layers, lowest precedence first, on top
	// of the built-in resource tree.
	ResourceDirs []string
	// Name is the artifact's <name>/<variant>.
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

// ErrNotImplemented reports an artifact type that nothing builds yet.
var ErrNotImplemented = errors.New("not implemented")

// BuildArtifact builds the named artifact and returns the packed outputs.
func BuildArtifact(ctx context.Context, opt BuildArtifactOption) ([]string, error) {
	ref, err := resourcedir.ParseRef(opt.Name)
	if err != nil {
		return nil, err
	}
	rd, err := resourcedir.Open(buildingsite.Resource(), opt.ResourceDirs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rd.Close() }()

	artifacts, err := rd.Artifact()
	if err != nil {
		return nil, err
	}
	// The build reads the definition's files until it returns, so the
	// artifact dir stays open until then.
	defer func() { _ = artifacts.Close() }()
	unit, err := artifacts.Open(ref)
	if err != nil {
		return nil, err
	}
	config, err := unit.ConfigJson()
	if err != nil {
		return nil, err
	}
	var def *build.Definition
	switch c := config.Value().(type) {
	case configjson.OciArtifact:
		if def, err = build.NewDefinition(ref, unit.Fs(), c); err != nil {
			return nil, err
		}
	case configjson.OciImage:
		return nil, fmt.Errorf("building %s: type oci-image: %w", ref, ErrNotImplemented)
	default:
		return nil, fmt.Errorf("building %s: type %T: %w", ref, c, ErrNotImplemented)
	}
	base, err := cfg.CacheDir()
	if err != nil {
		return nil, err
	}

	var cli *limactl.Cli
	if _, ok := def.Config.Runner.Value().(configjson.LimaRunner); ok {
		if cli, err = limactl.Find(); err != nil {
			return nil, err
		}
	}

	outputs, err := build.NewBuilder(cli).Build(ctx, build.Option{
		Def:      def,
		BaseDir:  filepath.Join(base, ref.Name, ref.Variant),
		Archs:    opt.Archs,
		Version:  opt.Version,
		Recreate: opt.Recreate,
		Confirm:  opt.Confirm,
		Log:      opt.Log,
	})
	if err != nil {
		return outputs, fmt.Errorf("building %s: %w", ref, err)
	}
	return outputs, nil
}

// ListArtifacts returns the artifact refs over the resource layers.
func ListArtifacts(resourceDirs []string) ([]resourcedir.Ref, error) {
	rd, err := resourcedir.Open(buildingsite.Resource(), resourceDirs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rd.Close() }()

	artifacts, err := rd.Artifact()
	if err != nil {
		return nil, err
	}
	defer func() { _ = artifacts.Close() }()
	return artifacts.Refs()
}

// Package install installs built artifacts by running the steps of their kind
// definition.
//
// An artifact carries no metadata of its own. The caller names its kind, and
// its version and arch come from the named groups of the kind's source.name
// regexp.
package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/ngicks/building-site/handler"
	"github.com/ngicks/building-site/handler/internal/cfg"
	"github.com/ngicks/building-site/handler/internal/kind"
	"github.com/ngicks/building-site/handler/internal/resource"
	"github.com/ngicks/building-site/handler/internal/step"
	"github.com/ngicks/building-site/handler/internal/tmpl"
)

type Option struct {
	// ResourceDirs are extra resource layers, lowest precedence first, on top
	// of the built-in resource tree.
	ResourceDirs []string
	// Kind names the artifact's kind.
	Kind string
	// File is the artifact to install.
	File string
	// Getenv reads HOME and the XDG variables and backs the `env` template
	// func. Nil means os.Getenv.
	Getenv func(string) string
}

type Result struct {
	Kind string
	File string
	// Dest is the installed tree, or "" when the kind has no extract step.
	Dest string
}

// Install runs the steps of opt.Kind against opt.File.
func Install(ctx context.Context, opt Option) (Result, error) {
	if opt.Kind == "" || opt.File == "" {
		return Result{}, errors.New("both a kind and a file are required")
	}
	getenv := opt.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	dirs, err := cfg.Resolve(getenv)
	if err != nil {
		return Result{}, err
	}
	set, err := resource.Open(handler.Resource(), opt.ResourceDirs)
	if err != nil {
		return Result{}, err
	}
	kindDir, err := set.Kind(opt.Kind)
	if err != nil {
		return Result{}, err
	}
	def, err := kind.Load(opt.Kind, kindDir)
	if err != nil {
		return Result{}, err
	}

	file, err := filepath.Abs(opt.File)
	if err != nil {
		return Result{}, err
	}
	if info, err := os.Stat(file); err != nil {
		return Result{}, err
	} else if !info.Mode().IsRegular() {
		return Result{}, fmt.Errorf("%s is not a regular file", file)
	}
	groups, ok := def.MatchName(filepath.Base(file))
	if !ok {
		return Result{}, fmt.Errorf(
			"file name %q does not match source.name %q of kind %s",
			filepath.Base(file), def.Source.Name, def.Name)
	}

	data := tmpl.Data{
		Values: map[string]any{
			"Kind":     def.Name,
			"HostArch": runtime.GOARCH,
			"Home":     dirs.Home,
			"DataHome": dirs.DataHome,
			"CacheDir": dirs.CacheDir,
			"DataDir":  dirs.DataDir,
		},
		Getenv: getenv,
	}
	for g, v := range groups {
		if _, reserved := data.Values[g]; reserved || g == "Dest" {
			return Result{}, fmt.Errorf("kind %s: source.name group %q shadows a built-in template field", def.Name, g)
		}
		data = data.With(g, v)
	}
	dest, err := step.Run(ctx, file, kindDir, def.Steps, data)
	if err != nil {
		return Result{}, fmt.Errorf("installing %s as %s: %w", file, def.Name, err)
	}
	return Result{Kind: def.Name, File: file, Dest: dest}, nil
}

// Kinds returns the names of all kinds over the resource layers.
func Kinds(resourceDirs []string) ([]string, error) {
	set, err := resource.Open(handler.Resource(), resourceDirs)
	if err != nil {
		return nil, err
	}
	return set.Kinds()
}

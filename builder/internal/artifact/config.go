// Package artifact parses artifact definitions.
//
// An artifact definition is a directory under resource/artifact that holds
// config.json. README.md documents every config.json field, since JSON cannot
// carry comments.
package artifact

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// ConfigFile is the definition file inside an artifact directory.
const ConfigFile = "config.json"

// Supported type values. Adding a runner, source or pack format means adding a
// constant here, its validation below and its implementation in the build
// package.
const (
	SourceGit      = "git"
	RunnerLima     = "lima"
	PackTarZstSeek = "tar.zst-seekable"
)

// Definition is a resolved artifact: its name, its directory and its config.
type Definition struct {
	Name   string
	Dir    fs.FS
	Config Config
}

type Config struct {
	Version  string   `json:"version"`
	Archs    []string `json:"archs"`
	Source   Source   `json:"source"`
	Runner   Runner   `json:"runner"`
	Assemble Assemble `json:"assemble"`
	Pack     Pack     `json:"pack"`
}

type Source struct {
	Type string `json:"type"`
	Url  string `json:"url"`
	Ref  string `json:"ref"`
	Dir  string `json:"dir"`
}

// Runner holds one block per runner type. Only the block named by Type may be
// set, so each runner keeps its own strictly checked fields.
type Runner struct {
	Type string      `json:"type"`
	Lima *LimaRunner `json:"lima"`
}

type LimaRunner struct {
	Profile string   `json:"profile"`
	Script  string   `json:"script"`
	Args    []string `json:"args"`
}

type Assemble struct {
	From        string   `json:"from"`
	Prune       []string `json:"prune"`
	Overlay     string   `json:"overlay"`
	VersionFile string   `json:"versionFile"`
}

type Pack struct {
	Format string `json:"format"`
	Name   string `json:"name"`
}

// Load reads and validates ConfigFile from an artifact directory.
func Load(name string, dir fs.FS) (*Definition, error) {
	b, err := fs.ReadFile(dir, ConfigFile)
	if err != nil {
		return nil, fmt.Errorf("artifact %s: %w", name, err)
	}
	cfg, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("artifact %s: %s: %w", name, ConfigFile, err)
	}
	if err := cfg.checkFiles(dir); err != nil {
		return nil, fmt.Errorf("artifact %s: %w", name, err)
	}
	return &Definition{Name: name, Dir: dir, Config: cfg}, nil
}

// Parse decodes and validates a config.json body. Unknown members are errors:
// a misspelled key in a declarative build would otherwise silently drop part
// of the build.
func Parse(body []byte) (Config, error) {
	var cfg Config
	if err := json.Unmarshal(body, &cfg, json.RejectUnknownMembers(true)); err != nil {
		return Config{}, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// TargetArchs returns the parsed archs, or the default archs when override is
// empty.
func (c Config) TargetArchs(override []string) ([]Arch, error) {
	names := override
	if len(names) == 0 {
		names = c.Archs
	}
	archs := make([]Arch, 0, len(names))
	for _, n := range names {
		a, err := ParseArch(n)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(archs, a) {
			archs = append(archs, a)
		}
	}
	return archs, nil
}

func (c Config) validate() error {
	var errs []error
	req := func(field, v string) {
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", field))
		}
	}
	rel := func(field, v string) {
		if v != "" && !fs.ValidPath(v) {
			errs = append(errs, fmt.Errorf("%s %q must be a relative slash path without a .. element", field, v))
		}
	}

	req("version", c.Version)
	if len(c.Archs) == 0 {
		errs = append(errs, errors.New("archs is required"))
	}
	if _, err := c.TargetArchs(nil); err != nil {
		errs = append(errs, fmt.Errorf("archs: %w", err))
	}

	switch c.Source.Type {
	case SourceGit:
		req("source.url", c.Source.Url)
		req("source.ref", c.Source.Ref)
		req("source.dir", c.Source.Dir)
		rel("source.dir", c.Source.Dir)
	default:
		errs = append(errs, fmt.Errorf("source.type %q is not supported; want %q", c.Source.Type, SourceGit))
	}

	switch c.Runner.Type {
	case RunnerLima:
		if c.Runner.Lima == nil {
			errs = append(errs, errors.New("runner.lima is required for runner.type lima"))
			break
		}
		req("runner.lima.profile", c.Runner.Lima.Profile)
		rel("runner.lima.profile", c.Runner.Lima.Profile)
		req("runner.lima.script", c.Runner.Lima.Script)
		rel("runner.lima.script", c.Runner.Lima.Script)
	default:
		errs = append(errs, fmt.Errorf("runner.type %q is not supported; want %q", c.Runner.Type, RunnerLima))
	}

	// from is a template; its rendered value is checked at build time.
	req("assemble.from", c.Assemble.From)
	for _, p := range c.Assemble.Prune {
		req("assemble.prune entry", p)
		rel("assemble.prune entry", p)
	}
	rel("assemble.overlay", c.Assemble.Overlay)
	rel("assemble.versionFile", c.Assemble.VersionFile)

	if c.Pack.Format != PackTarZstSeek {
		errs = append(errs, fmt.Errorf("pack.format %q is not supported; want %q", c.Pack.Format, PackTarZstSeek))
	}
	req("pack.name", c.Pack.Name)
	if strings.Contains(c.Pack.Name, "/") {
		errs = append(errs, fmt.Errorf("pack.name %q must be a file name", c.Pack.Name))
	}
	return errors.Join(errs...)
}

// checkFiles fails before any slow VM work when a referenced file is absent.
// A layer that replaces the artifact must carry all of its files.
func (c Config) checkFiles(dir fs.FS) error {
	var files []string
	if c.Runner.Lima != nil {
		files = append(files, c.Runner.Lima.Profile, c.Runner.Lima.Script)
	}
	for _, f := range files {
		info, err := fs.Stat(dir, f)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", f)
		}
	}
	if c.Assemble.Overlay != "" {
		info, err := fs.Stat(dir, c.Assemble.Overlay)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("assemble.overlay %s is not a directory", c.Assemble.Overlay)
		}
	}
	return nil
}

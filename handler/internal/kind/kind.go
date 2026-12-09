// Package kind parses kind definitions and matches artifact files to them.
//
// The schema is documented in the built-in
// resource/kind/podman-static/kind.yaml.
package kind

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"

	"go.yaml.in/yaml/v4"
)

// FileName is the definition file inside a kind directory.
const FileName = "kind.yaml"

// Definition is a parsed kind.yaml.
type Definition struct {
	Name         string `yaml:"-"`
	ArtifactType string `yaml:"artifactType"`
	Source       Source `yaml:"source"`
	Steps        []Step `yaml:"steps"`

	nameRe *regexp.Regexp
}

type Source struct {
	Name string `yaml:"name"`
}

// Step holds exactly one step. Using one pointer field per step type lets the
// strict decoder reject unknown step keys.
type Step struct {
	Extract *ExtractStep `yaml:"extract"`
	Remove  *RemoveStep  `yaml:"remove"`
	Overlay *OverlayStep `yaml:"overlay"`
	Replace *ReplaceStep `yaml:"replace"`
	Symlink *SymlinkStep `yaml:"symlink"`
}

type ExtractStep struct {
	To string `yaml:"to"`
}

type RemoveStep struct {
	Glob []string `yaml:"glob"`
}

// OverlayStep copies From, a directory of the kind directory, over the
// extracted tree.
type OverlayStep struct {
	From string `yaml:"from"`
}

type ReplaceStep struct {
	Glob  []string `yaml:"glob"`
	Lines string   `yaml:"lines"`
	Pairs []Pair   `yaml:"pairs"`
}

type Pair struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

type SymlinkStep struct {
	Path   string `yaml:"path"`
	Target string `yaml:"target"`
}

// Load reads and validates FileName from a kind directory.
func Load(name string, dir fs.FS) (*Definition, error) {
	b, err := fs.ReadFile(dir, FileName)
	if err != nil {
		return nil, fmt.Errorf("kind %s: %w", name, err)
	}
	def, err := Parse(name, b)
	if err != nil {
		return nil, fmt.Errorf("kind %s: %w", name, err)
	}
	// Checking overlay sources here fails the install before it extracts
	// anything.
	for i, s := range def.Steps {
		if s.Overlay == nil {
			continue
		}
		info, err := fs.Stat(dir, s.Overlay.From)
		if err != nil {
			return nil, fmt.Errorf("kind %s: steps[%d]: overlay.from: %w", name, i, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("kind %s: steps[%d]: overlay.from %s is not a directory", name, i, s.Overlay.From)
		}
	}
	return def, nil
}

// Parse decodes a kind.yaml body. Unknown fields are errors: a misspelled key
// in a declarative install would otherwise silently skip a step's effect.
func Parse(name string, body []byte) (*Definition, error) {
	var def Definition
	dec := yaml.NewDecoder(bytes.NewReader(body))
	dec.KnownFields(true)
	if err := dec.Decode(&def); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("empty definition")
		}
		return nil, err
	}
	def.Name = name
	if err := def.validate(); err != nil {
		return nil, err
	}
	return &def, nil
}

// MatchName matches a file's base name against source.name and returns the
// named groups.
func (d *Definition) MatchName(base string) (map[string]string, bool) {
	m := d.nameRe.FindStringSubmatch(base)
	if m == nil {
		return nil, false
	}
	groups := map[string]string{}
	for i, g := range d.nameRe.SubexpNames() {
		if g != "" {
			groups[g] = m[i]
		}
	}
	return groups, true
}

func (d *Definition) validate() error {
	if d.Source.Name == "" {
		return errors.New("source.name is required")
	}
	re, err := regexp.Compile(d.Source.Name)
	if err != nil {
		return fmt.Errorf("source.name: %w", err)
	}
	d.nameRe = re
	extracts := 0
	for i, s := range d.Steps {
		if err := s.validate(); err != nil {
			return fmt.Errorf("steps[%d]: %w", i, err)
		}
		if s.Extract != nil {
			extracts++
		}
		if extracts == 0 && s.needsTree() {
			return fmt.Errorf("steps[%d]: %s needs a preceding extract step", i, s.typeName())
		}
	}
	if extracts > 1 {
		return errors.New("at most one extract step is allowed")
	}
	return nil
}

func (s Step) needsTree() bool {
	return s.Remove != nil || s.Overlay != nil || s.Replace != nil
}

func (s Step) typeName() string {
	switch {
	case s.Extract != nil:
		return "extract"
	case s.Remove != nil:
		return "remove"
	case s.Overlay != nil:
		return "overlay"
	case s.Replace != nil:
		return "replace"
	case s.Symlink != nil:
		return "symlink"
	}
	return ""
}

// validGlob rejects patterns that cannot name a path inside the tree or that
// would match the tree root itself.
func validGlob(g string) error {
	if !fs.ValidPath(g) || g == "." {
		return fmt.Errorf("%q must be relative to the tree and not the tree root", g)
	}
	if _, err := path.Match(g, ""); err != nil {
		return fmt.Errorf("%q: %w", g, err)
	}
	return nil
}

func (s Step) validate() error {
	n := 0
	for _, set := range []bool{s.Extract != nil, s.Remove != nil, s.Overlay != nil, s.Replace != nil, s.Symlink != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("want exactly one of extract, remove, overlay, replace, symlink; got %d", n)
	}
	switch {
	case s.Extract != nil:
		if s.Extract.To == "" {
			return errors.New("extract.to is required")
		}
	case s.Remove != nil:
		if len(s.Remove.Glob) == 0 {
			return errors.New("remove needs glob")
		}
		for _, g := range s.Remove.Glob {
			if err := validGlob(g); err != nil {
				return fmt.Errorf("remove.glob: %w", err)
			}
		}
	case s.Overlay != nil:
		if !fs.ValidPath(s.Overlay.From) || s.Overlay.From == "." {
			return fmt.Errorf("overlay.from %q must be a directory below the kind directory", s.Overlay.From)
		}
	case s.Replace != nil:
		if len(s.Replace.Glob) == 0 || len(s.Replace.Pairs) == 0 {
			return errors.New("replace needs glob and pairs")
		}
		if s.Replace.Lines != "" {
			if _, err := regexp.Compile(s.Replace.Lines); err != nil {
				return fmt.Errorf("replace.lines: %w", err)
			}
		}
		for _, p := range s.Replace.Pairs {
			if p.From == "" {
				return errors.New("replace pair with empty from")
			}
		}
	case s.Symlink != nil:
		if s.Symlink.Path == "" || s.Symlink.Target == "" {
			return errors.New("symlink needs path and target")
		}
	}
	return nil
}

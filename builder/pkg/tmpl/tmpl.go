// Package tmpl renders the text/template strings of artifact definitions.
package tmpl

import (
	"fmt"
	"maps"
	"strings"
	"text/template"
)

// Data is a template's dot. A map instead of a struct lets a runner add its
// own fields, such as GuestSourceDir, without a struct per runner.
type Data map[string]any

// With returns a copy of d with key set to value.
func (d Data) With(key string, value any) Data {
	out := maps.Clone(d)
	if out == nil {
		out = Data{}
	}
	out[key] = value
	return out
}

// Render executes text as a template over d with missingkey=error, so a typo
// in a field name fails the build instead of rendering "<no value>".
func Render(name, text string, d Data) (string, error) {
	t, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("parsing %s template: %w", name, err)
	}
	var sb strings.Builder
	if err := t.Execute(&sb, map[string]any(d)); err != nil {
		return "", fmt.Errorf("rendering %s: %w", name, err)
	}
	return sb.String(), nil
}

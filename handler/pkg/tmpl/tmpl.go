// Package tmpl renders the text/template strings of kind definitions.
package tmpl

import (
	"fmt"
	"maps"
	"strings"
	"text/template"
)

// Data is the input of a template.
type Data struct {
	// Values is the template's dot. A map instead of a struct exposes every
	// named group of source.name without declaring it.
	Values map[string]any
	// Getenv backs the `env` template func. Nil makes env return "".
	Getenv func(string) string
}

// With returns a copy of d with key set to value.
func (d Data) With(key string, value any) Data {
	values := maps.Clone(d.Values)
	if values == nil {
		values = map[string]any{}
	}
	values[key] = value
	return Data{Values: values, Getenv: d.Getenv}
}

// Render executes text as a template over d with missingkey=error, so a typo
// in a field name fails the install instead of rendering "<no value>".
func Render(name, text string, d Data) (string, error) {
	t, err := template.New(name).
		Option("missingkey=error").
		Funcs(template.FuncMap{
			"env": func(key string) string {
				if d.Getenv == nil {
					return ""
				}
				return d.Getenv(key)
			},
		}).
		Parse(text)
	if err != nil {
		return "", fmt.Errorf("parsing %s template: %w", name, err)
	}
	var sb strings.Builder
	if err := t.Execute(&sb, d.Values); err != nil {
		return "", fmt.Errorf("rendering %s: %w", name, err)
	}
	return sb.String(), nil
}

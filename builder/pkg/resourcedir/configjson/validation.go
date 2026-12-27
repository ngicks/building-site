package configjson

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"slices"
)

// tagMember is the member the tagged unions are told apart by. The generated
// decoder hands the whole object to the variant, tag included, so the Unknown
// of a variant always holds it.
const tagMember = "type"

func warnUnknownVariant(where string, unknown map[string]any) {
	warnUnknown(where, unknown, tagMember)
}

// warnUnknown logs the members of unknown except skip. where is the dotted
// path of the object, "" for the top level.
func warnUnknown(where string, unknown map[string]any, skip ...string) {
	var keys []string
	for _, k := range slices.Sorted(maps.Keys(unknown)) {
		if slices.Contains(skip, k) {
			continue
		}
		if where != "" {
			k = where + "." + k
		}
		keys = append(keys, k)
	}
	if len(keys) > 0 {
		slog.Warn("config.json: unknown members", slog.Any("keys", keys))
	}
}

type validation struct {
	errs []error
}

func (v *validation) add(err error) {
	v.errs = append(v.errs, err)
}

func (v *validation) required(field, value string) {
	if value == "" {
		v.add(fmt.Errorf("%s is required", field))
	}
}

// relative checks a path inside a definition's tree. An empty value passes.
func (v *validation) relative(field, value string) {
	if value != "" && (!fs.ValidPath(value) || path.Clean(value) != value) {
		v.add(fmt.Errorf("%s %q must be a relative slash path without a .. element", field, value))
	}
}

func (v *validation) err() error {
	return errors.Join(v.errs...)
}

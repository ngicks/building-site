package resourcedir

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/ngicks/go-fsys-helper/vroot"
)

// Every category shares these names. Each dir type exports them under its own
// name.
const (
	configJsonName = "config.json"
	fromFileName   = "from"
)

// variantDir is a category dir over the layers that have it. Its definitions
// live at <name>/<variant>.
type variantDir struct {
	// kind names the category in messages, e.g. "machine profile".
	kind string
	// bare says that a definition is a plain file tree without config.json.
	// Every non-empty dir then is a definition, and its resolved tree leaves
	// the from file out.
	bare bool
	// layers is ordered lowest precedence first.
	layers []vroot.Fs[vroot.File]
	// views holds the merged views of the definitions opened so far. The zero
	// variantDir has none and nothing to close.
	views *openViews
}

func newVariantDir(category string, layers []vroot.Fs[vroot.File]) variantDir {
	return variantDir{kind: strings.ReplaceAll(category, "/", " "), layers: layers, views: &openViews{}}
}

// openViews closes the merged views a variantDir handed out, since the
// definitions themselves have no Close.
type openViews struct {
	mu      sync.Mutex
	closers []io.Closer
}

func (o *openViews) add(c io.Closer) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closers = append(o.closers, c)
}

func (o *openViews) close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	var errs []error
	for _, c := range o.closers {
		errs = append(errs, c.Close())
	}
	o.closers = nil
	return errors.Join(errs...)
}

func (d variantDir) close() error {
	var err error
	if d.views != nil {
		err = d.views.close()
	}
	return errors.Join(err, closeAll(d.layers))
}

// refs returns the sorted refs of every definition over the layers. Each
// <name>/<variant> is listed when the layer that provides it holds config.json
// or the from file there. It does not resolve the from file.
func (d variantDir) refs() ([]Ref, error) {
	names, err := dirNames(d.layers, ".")
	if err != nil {
		return nil, err
	}
	var refs []Ref
	for _, name := range names {
		variants, err := dirNames(d.layers, name)
		if err != nil {
			return nil, err
		}
		for _, variant := range variants {
			ref := Ref{Name: name, Variant: variant}
			dir, err := d.definitionDir(ref)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				return nil, err
			}
			ok, err := hasMarker(dir.fsys)
			if err != nil {
				return nil, fmt.Errorf("%s %s in layer %s: %w", d.kind, ref, dir.layer, err)
			}
			if ok {
				refs = append(refs, ref)
			}
		}
	}
	return refs, nil
}

// open resolves ref and its from chain into a definition.
//
// The layer that provides <name>/<variant> decides alone: its dir is a
// definition when it holds config.json or the from file, or when d is bare. Otherwise
// ref is unknown, even when a lower layer defines it, and the error wraps
// fs.ErrNotExist. The parent a from file names resolves through the layers by
// the same rule.
func (d variantDir) open(ref Ref) (definition, error) {
	if !ref.valid() {
		return definition{}, fmt.Errorf("invalid %s name %q: want <name>/<variant>", d.kind, ref)
	}
	var (
		// chain[len(chain)-1] is the dir whose from file named cur.
		chain   []definitionDir
		own     Ref
		hasFrom bool
	)
	for cur := ref; ; {
		dir, err := d.definitionDir(cur)
		if err == nil {
			err = d.check(dir)
		}
		if err != nil {
			if len(chain) == 0 {
				return definition{}, fmt.Errorf("unknown %s %s: %w", d.kind, cur, err)
			}
			return definition{}, d.fromErr(chain[len(chain)-1], fmt.Errorf("parent %s: %w", cur, err))
		}
		chain = append(chain, dir)

		parent, ok, err := readFrom(dir.fsys)
		if err != nil {
			return definition{}, d.fromErr(dir, err)
		}
		if !ok {
			break
		}
		if len(chain) == 1 {
			own, hasFrom = parent, true
		}
		if i := slices.IndexFunc(chain, func(c definitionDir) bool { return c.ref == parent }); i >= 0 {
			cycle := make([]string, 0, len(chain)-i+1)
			for _, c := range chain[i:] {
				cycle = append(cycle, c.ref.String())
			}
			cycle = append(cycle, parent.String())
			return definition{}, d.fromErr(dir, fmt.Errorf("inheritance cycle %s", strings.Join(cycle, " -> ")))
		}
		cur = parent
	}

	def := definition{kind: d.kind, ref: ref, from: own, hasFrom: hasFrom, fsys: chain[0].fsys, chain: chain}
	if len(chain) > 1 || d.bare {
		var hidden []string
		if d.bare {
			// The tree is laid over the root of a machine, where the from file
			// would become a stray /from.
			hidden = append(hidden, fromFileName)
		}
		view, err := newMergedView(chain, hidden...)
		if err != nil {
			return definition{}, fmt.Errorf("%s %s: merging the inherited trees: %w", d.kind, ref, err)
		}
		d.views.add(view)
		def.fsys = view
	}
	// Unless d is bare, the resolved tree has config.json: the chain ends in a
	// dir without the from file, which check admits only with config.json.
	return def, nil
}

// definitionDir returns the dir of the highest-precedence layer that has ref as
// a non-empty dir. The error wraps fs.ErrNotExist when no layer has it.
func (d variantDir) definitionDir(ref Ref) (definitionDir, error) {
	l, err := top(d.layers, ref)
	if err != nil {
		return definitionDir{}, err
	}
	sub, err := vroot.Sub(l, ref.String())
	if err != nil {
		return definitionDir{}, fmt.Errorf("%s %s in layer %s: %w", d.kind, ref, l.Name(), err)
	}
	return definitionDir{ref: ref, layer: l.Name(), fsys: sub}, nil
}

// check fails when dir holds neither config.json nor the from file, unless d is bare.
// The error wraps fs.ErrNotExist, since dir then is no definition but shadows
// the lower layers.
func (d variantDir) check(dir definitionDir) error {
	if d.bare {
		return nil
	}
	ok, err := hasMarker(dir.fsys)
	if err != nil {
		return fmt.Errorf("layer %s: %w", dir.layer, err)
	}
	if !ok {
		return fmt.Errorf("shadowed by a directory without %s or %s in layer %s: %w",
			configJsonName, fromFileName, dir.layer, fs.ErrNotExist)
	}
	return nil
}

func (d variantDir) fromErr(dir definitionDir, err error) error {
	return fmt.Errorf("%s %s: %s in layer %s: %w", d.kind, dir.ref, fromFileName, dir.layer, err)
}

func hasMarker(fsys vroot.Fs[vroot.File]) (bool, error) {
	for _, name := range []string{configJsonName, fromFileName} {
		ok, err := hasRegular(fsys, name)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// readFrom reads the from file of a definition dir: one line <name>/<variant>.
func readFrom(fsys vroot.Fs[vroot.File]) (Ref, bool, error) {
	ok, err := hasRegular(fsys, fromFileName)
	if err != nil || !ok {
		return Ref{}, false, err
	}
	b, err := vroot.ReadFile(fsys, fromFileName)
	if err != nil {
		return Ref{}, false, err
	}
	b = bytes.TrimSpace(b)
	if bytes.ContainsAny(b, "\r\n") {
		return Ref{}, false, errors.New("want one line <name>/<variant>")
	}
	ref, err := ParseRef(string(b))
	if err != nil {
		return Ref{}, false, err
	}
	return ref, true, nil
}

package configjson

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"encoding/json/jsontext"
	"encoding/xml"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/kama/kamaruntime/validator"
)

// PackTarZstSeek is the only supported pack.format.
const PackTarZstSeek = "tar.zst-seekable"

// ParseArtifact decodes and validates the config.json of an artifact. A type
// that names no kind is an error. Unknown members are logged as warnings.
func ParseArtifact(body []byte) (Artifact, error) {
	var a Artifact
	if err := json.Unmarshal(body, &a); err != nil {
		return Artifact{}, err
	}
	if err := a.Validate(false); err != nil {
		return Artifact{}, err
	}
	return a, nil
}

// artifactKind is the body of an artifact's config.json.
//
//kama:enum tagged, name=Artifact, tag="type",
//kama:enum OciArtifact="oci-artifact", OciImage="oci-image"
type artifactKind interface {
	isArtifact()
}

// Artifact holds one variant of artifactKind. Its JSON and XML forms carry the
// tag "type".
//
//kama:generated kama:enum
type Artifact struct {
	value artifactKind
}

// NewArtifact returns a Artifact holding v.
//
//kama:generated kama:enum
func NewArtifact(v artifactKind) Artifact {
	return Artifact{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v Artifact) Value() artifactKind {
	return v.value
}

// Artifact_Unknown is a Artifact whose tag is missing or names no variant. Tag
// is the tag read, HasTag tells whether it was present, and Json is the JSON
// value read.
//
//kama:generated kama:enum
type Artifact_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// isArtifact makes Artifact_Unknown a artifactKind. It does nothing.
//
//kama:generated kama:enum
func (Artifact_Unknown) isArtifact() {}

// Validate reports a Artifact holding no variant or a Artifact_Unknown, and
// calls the Validate method of the variant v holds where it has one.
//
//kama:generated kama:enum
func (v Artifact) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "Artifact holds no variant")
	case Artifact_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "Artifact holds an unknown variant")
	case OciArtifact:
		return x.Validate(stopOnFirstError)
	case OciImage:
		return x.Validate(stopOnFirstError)
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "type" as its first member. It writes the Json of a Artifact_Unknown as it
// is.
//
//kama:generated kama:enum
func (v Artifact) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case OciArtifact:
		return kamaEnumMarshalJson(enc, "type", "oci-artifact", x)
	case OciImage:
		return kamaEnumMarshalJson(enc, "type", "oci-image", x)
	case Artifact_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "Artifact_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "Artifact holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "type" names. A value whose tag
// is missing, is no string or names no variant decodes into Artifact_Unknown.
//
//kama:generated kama:enum
func (v *Artifact) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "Artifact", "type")
	if err == nil {
		switch tag {
		case "oci-artifact":
			var x OciArtifact

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Artifact{value: x}

			return err
		case "oci-image":
			var x OciImage

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Artifact{value: x}

			return err
		}

		err = kamaEnumUnknownTag("Artifact", "type", tag, has)
	}

	u := Artifact_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = Artifact{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "type" as
// an attribute.
//
//kama:generated kama:enum
func (v Artifact) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case OciArtifact:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "oci-artifact"))
	case OciImage:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "oci-image"))
	case Artifact_Unknown:
		return validator.New(validator.ErrEncode, "Artifact_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "Artifact holds no variant")
}

// UnmarshalXML decodes the variant the attribute "type" names. An element whose
// tag is missing or names no variant is skipped and decodes into
// Artifact_Unknown.
//
//kama:generated kama:enum
func (v *Artifact) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "type")
	if has {
		switch tag {
		case "oci-artifact":
			var x OciArtifact

			err := d.DecodeElement(&x, &start)
			*v = Artifact{value: x}

			return err
		case "oci-image":
			var x OciImage

			err := d.DecodeElement(&x, &start)
			*v = Artifact{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("Artifact", "type", tag, has)
	*v = Artifact{value: Artifact_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// OciArtifact is an artifact built from a source checkout and packed into an
// archive. The archive is the interim form of an OCI artifact.
type OciArtifact struct {
	Version  string   `json:"version"`
	Archs    []string `json:"archs"`
	Source   Source   `json:"source"`
	Runner   Runner   `json:"runner"`
	Assemble Assemble `json:"assemble"`
	Pack     Pack     `json:"pack"`

	Unknown map[string]any `json:",embed"`
}

func (OciArtifact) isArtifact() {}

// OciImage is an artifact built as an OCI image. No build is implemented for
// it yet, so it declares no members.
type OciImage struct {
	Unknown map[string]any `json:",embed"`
}

func (OciImage) isArtifact() {}

func (i OciImage) Validate(bool) error {
	warnUnknownVariant("", i.Unknown)
	return nil
}

type Assemble struct {
	From        string   `json:"from"`
	Prune       []string `json:"prune"`
	Overlay     string   `json:"overlay"`
	VersionFile string   `json:"versionFile"`

	Unknown map[string]any `json:",embed"`
}

type Pack struct {
	Format string `json:"format"`
	Name   string `json:"name"`

	Unknown map[string]any `json:",embed"`
}

func (c OciArtifact) Validate(stopOnFirstError bool) error {
	warnUnknownVariant("", c.Unknown)
	warnUnknown("assemble", c.Assemble.Unknown)
	warnUnknown("pack", c.Pack.Unknown)

	var v validation
	v.required("version", c.Version)
	if len(c.Archs) == 0 {
		v.add(errors.New("archs is required"))
	}
	if _, err := c.TargetArchs(nil); err != nil {
		v.add(fmt.Errorf("archs: %w", err))
	}
	if err := c.Source.Validate(stopOnFirstError); err != nil {
		v.add(fmt.Errorf("source: %w", err))
	}
	if err := c.Runner.Validate(stopOnFirstError); err != nil {
		v.add(fmt.Errorf("runner: %w", err))
	}

	// from is a template; its rendered value is checked at build time.
	v.required("assemble.from", c.Assemble.From)
	for _, p := range c.Assemble.Prune {
		v.required("assemble.prune entry", p)
		v.relative("assemble.prune entry", p)
	}
	v.relative("assemble.overlay", c.Assemble.Overlay)
	v.relative("assemble.versionFile", c.Assemble.VersionFile)

	if c.Pack.Format != PackTarZstSeek {
		v.add(fmt.Errorf("pack.format %q is not supported; want %q", c.Pack.Format, PackTarZstSeek))
	}
	v.required("pack.name", c.Pack.Name)
	if strings.Contains(c.Pack.Name, "/") {
		v.add(fmt.Errorf("pack.name %q must be a file name", c.Pack.Name))
	}
	return v.err()
}

// TargetArchs returns the parsed archs, or the default archs when override is
// empty.
func (c OciArtifact) TargetArchs(override []string) ([]artifact.Arch, error) {
	names := override
	if len(names) == 0 {
		names = c.Archs
	}
	archs := make([]artifact.Arch, 0, len(names))
	for _, n := range names {
		a, err := artifact.ParseArch(n)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(archs, a) {
			archs = append(archs, a)
		}
	}
	return archs, nil
}

// CheckFiles fails when a file c refers to is missing from dir, the
// artifact's resolved tree. It lets a build fail before any slow VM work.
func (c OciArtifact) CheckFiles(dir fs.FS) error {
	var files []string
	if r, ok := c.Runner.Value().(LimaRunner); ok {
		files = append(files, r.Profile, r.Script)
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

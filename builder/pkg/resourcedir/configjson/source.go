package configjson

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"

	"github.com/ngicks/kama/kamaruntime/validator"
)

// sourceKind is where an artifact's source comes from.
//
//kama:enum tagged, name=Source, tag="type", GitSource="git"
type sourceKind interface {
	isSource()
}

// Source holds one variant of sourceKind. Its JSON and XML forms carry the tag
// "type".
//
//kama:generated kama:enum
type Source struct {
	value sourceKind
}

// NewSource returns a Source holding v.
//
//kama:generated kama:enum
func NewSource(v sourceKind) Source {
	return Source{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v Source) Value() sourceKind {
	return v.value
}

// Source_Unknown is a Source whose tag is missing or names no variant. Tag is
// the tag read, HasTag tells whether it was present, and Json is the JSON value
// read.
//
//kama:generated kama:enum
type Source_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// isSource makes Source_Unknown a sourceKind. It does nothing.
//
//kama:generated kama:enum
func (Source_Unknown) isSource() {}

// Validate reports a Source holding no variant or a Source_Unknown, and calls
// the Validate method of the variant v holds where it has one.
//
//kama:generated kama:enum
func (v Source) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "Source holds no variant")
	case Source_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "Source holds an unknown variant")
	case GitSource:
		return x.Validate(stopOnFirstError)
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "type" as its first member. It writes the Json of a Source_Unknown as it is.
//
//kama:generated kama:enum
func (v Source) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case GitSource:
		return kamaEnumMarshalJson(enc, "type", "git", x)
	case Source_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "Source_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "Source holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "type" names. A value whose tag
// is missing, is no string or names no variant decodes into Source_Unknown.
//
//kama:generated kama:enum
func (v *Source) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "Source", "type")
	if err == nil {
		switch tag {
		case "git":
			var x GitSource

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Source{value: x}

			return err
		}

		err = kamaEnumUnknownTag("Source", "type", tag, has)
	}

	u := Source_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = Source{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "type" as
// an attribute.
//
//kama:generated kama:enum
func (v Source) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case GitSource:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "git"))
	case Source_Unknown:
		return validator.New(validator.ErrEncode, "Source_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "Source holds no variant")
}

// UnmarshalXML decodes the variant the attribute "type" names. An element whose
// tag is missing or names no variant is skipped and decodes into
// Source_Unknown.
//
//kama:generated kama:enum
func (v *Source) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "type")
	if has {
		switch tag {
		case "git":
			var x GitSource

			err := d.DecodeElement(&x, &start)
			*v = Source{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("Source", "type", tag, has)
	*v = Source{value: Source_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// GitSource is a git repository checked out at Ref, which is a template.
type GitSource struct {
	Url string `json:"url"`
	Ref string `json:"ref"`
	Dir string `json:"dir"`

	Unknown map[string]any `json:",embed"`
}

func (GitSource) isSource() {}

func (s GitSource) Validate(bool) error {
	warnUnknownVariant("source", s.Unknown)
	var v validation
	v.required("source.url", s.Url)
	v.required("source.ref", s.Ref)
	v.required("source.dir", s.Dir)
	v.relative("source.dir", s.Dir)
	return v.err()
}

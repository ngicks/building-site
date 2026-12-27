package configjson

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"

	"github.com/ngicks/kama/kamaruntime/validator"
)

// runnerKind is where an artifact's build script runs.
//
//kama:enum tagged, name=Runner, tag="type", LimaRunner="lima"
type runnerKind interface {
	isRunner()
}

// Runner holds one variant of runnerKind. Its JSON and XML forms carry the tag
// "type".
//
//kama:generated kama:enum
type Runner struct {
	value runnerKind
}

// NewRunner returns a Runner holding v.
//
//kama:generated kama:enum
func NewRunner(v runnerKind) Runner {
	return Runner{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v Runner) Value() runnerKind {
	return v.value
}

// Runner_Unknown is a Runner whose tag is missing or names no variant. Tag is
// the tag read, HasTag tells whether it was present, and Json is the JSON value
// read.
//
//kama:generated kama:enum
type Runner_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// isRunner makes Runner_Unknown a runnerKind. It does nothing.
//
//kama:generated kama:enum
func (Runner_Unknown) isRunner() {}

// Validate reports a Runner holding no variant or a Runner_Unknown, and calls
// the Validate method of the variant v holds where it has one.
//
//kama:generated kama:enum
func (v Runner) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "Runner holds no variant")
	case Runner_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "Runner holds an unknown variant")
	case LimaRunner:
		return x.Validate(stopOnFirstError)
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "type" as its first member. It writes the Json of a Runner_Unknown as it is.
//
//kama:generated kama:enum
func (v Runner) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case LimaRunner:
		return kamaEnumMarshalJson(enc, "type", "lima", x)
	case Runner_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "Runner_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "Runner holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "type" names. A value whose tag
// is missing, is no string or names no variant decodes into Runner_Unknown.
//
//kama:generated kama:enum
func (v *Runner) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "Runner", "type")
	if err == nil {
		switch tag {
		case "lima":
			var x LimaRunner

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Runner{value: x}

			return err
		}

		err = kamaEnumUnknownTag("Runner", "type", tag, has)
	}

	u := Runner_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = Runner{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "type" as
// an attribute.
//
//kama:generated kama:enum
func (v Runner) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case LimaRunner:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "lima"))
	case Runner_Unknown:
		return validator.New(validator.ErrEncode, "Runner_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "Runner holds no variant")
}

// UnmarshalXML decodes the variant the attribute "type" names. An element whose
// tag is missing or names no variant is skipped and decodes into
// Runner_Unknown.
//
//kama:generated kama:enum
func (v *Runner) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "type")
	if has {
		switch tag {
		case "lima":
			var x LimaRunner

			err := d.DecodeElement(&x, &start)
			*v = Runner{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("Runner", "type", tag, has)
	*v = Runner{value: Runner_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// LimaRunner runs Script in a Lima VM made from Profile, one VM per arch.
// Profile and Script are paths in the artifact's resolved tree.
type LimaRunner struct {
	Profile string   `json:"profile"`
	Script  string   `json:"script"`
	Args    []string `json:"args"`

	Unknown map[string]any `json:",embed"`
}

func (LimaRunner) isRunner() {}

func (r LimaRunner) Validate(bool) error {
	warnUnknownVariant("runner", r.Unknown)
	var v validation
	v.required("runner.profile", r.Profile)
	v.relative("runner.profile", r.Profile)
	v.required("runner.script", r.Script)
	v.relative("runner.script", r.Script)
	return v.err()
}

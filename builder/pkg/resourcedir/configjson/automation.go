package configjson

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"
	"fmt"
	"slices"

	"github.com/ngicks/kama/kamaruntime/validator"
)

// ParseAutomationProfile decodes and validates the config.json of an automation
// profile. A type that names no kind is an error. Unknown members are logged as
// warnings.
func ParseAutomationProfile(body []byte) (AutomationProfile, error) {
	var p AutomationProfile
	if err := json.Unmarshal(body, &p); err != nil {
		return AutomationProfile{}, err
	}
	if err := p.Validate(false); err != nil {
		return AutomationProfile{}, err
	}
	return p, nil
}

// ParseAutomationUnit decodes and validates the config.json of an automation
// unit. A type that names no kind is an error. Unknown members are logged as
// warnings.
func ParseAutomationUnit(body []byte) (AutomationUnit, error) {
	var u AutomationUnit
	if err := json.Unmarshal(body, &u); err != nil {
		return AutomationUnit{}, err
	}
	if err := u.Validate(false); err != nil {
		return AutomationUnit{}, err
	}
	return u, nil
}

// automationProfileKind is the body of an automation profile's config.json.
//
//kama:enum tagged, name=AutomationProfile, tag="type", AnsibleProfile="ansible"
type automationProfileKind interface {
	isAutomationProfile()
}

// AutomationProfile holds one variant of automationProfileKind. Its JSON and
// XML forms carry the tag "type".
//
//kama:generated kama:enum
type AutomationProfile struct {
	value automationProfileKind
}

// NewAutomationProfile returns a AutomationProfile holding v.
//
//kama:generated kama:enum
func NewAutomationProfile(v automationProfileKind) AutomationProfile {
	return AutomationProfile{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v AutomationProfile) Value() automationProfileKind {
	return v.value
}

// AutomationProfile_Unknown is a AutomationProfile whose tag is missing or
// names no variant. Tag is the tag read, HasTag tells whether it was present,
// and Json is the JSON value read.
//
//kama:generated kama:enum
type AutomationProfile_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// isAutomationProfile makes AutomationProfile_Unknown a automationProfileKind.
// It does nothing.
//
//kama:generated kama:enum
func (AutomationProfile_Unknown) isAutomationProfile() {}

// Validate reports a AutomationProfile holding no variant or a
// AutomationProfile_Unknown, and calls the Validate method of the variant v
// holds where it has one.
//
//kama:generated kama:enum
func (v AutomationProfile) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "AutomationProfile holds no variant")
	case AutomationProfile_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "AutomationProfile holds an unknown variant")
	case AnsibleProfile:
		return x.Validate(stopOnFirstError)
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "type" as its first member. It writes the Json of a AutomationProfile_Unknown
// as it is.
//
//kama:generated kama:enum
func (v AutomationProfile) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case AnsibleProfile:
		return kamaEnumMarshalJson(enc, "type", "ansible", x)
	case AutomationProfile_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "AutomationProfile_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "AutomationProfile holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "type" names. A value whose tag
// is missing, is no string or names no variant decodes into
// AutomationProfile_Unknown.
//
//kama:generated kama:enum
func (v *AutomationProfile) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "AutomationProfile", "type")
	if err == nil {
		switch tag {
		case "ansible":
			var x AnsibleProfile

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = AutomationProfile{value: x}

			return err
		}

		err = kamaEnumUnknownTag("AutomationProfile", "type", tag, has)
	}

	u := AutomationProfile_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = AutomationProfile{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "type" as
// an attribute.
//
//kama:generated kama:enum
func (v AutomationProfile) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case AnsibleProfile:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "ansible"))
	case AutomationProfile_Unknown:
		return validator.New(validator.ErrEncode, "AutomationProfile_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "AutomationProfile holds no variant")
}

// UnmarshalXML decodes the variant the attribute "type" names. An element whose
// tag is missing or names no variant is skipped and decodes into
// AutomationProfile_Unknown.
//
//kama:generated kama:enum
func (v *AutomationProfile) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "type")
	if has {
		switch tag {
		case "ansible":
			var x AnsibleProfile

			err := d.DecodeElement(&x, &start)
			*v = AutomationProfile{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("AutomationProfile", "type", tag, has)
	*v = AutomationProfile{value: AutomationProfile_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// automationUnitKind is the body of an automation unit's config.json.
//
//kama:enum tagged, name=AutomationUnit, tag="type", AnsibleRoleUnit="ansible-role"
type automationUnitKind interface {
	isAutomationUnit()
}

// AutomationUnit holds one variant of automationUnitKind. Its JSON and XML
// forms carry the tag "type".
//
//kama:generated kama:enum
type AutomationUnit struct {
	value automationUnitKind
}

// NewAutomationUnit returns a AutomationUnit holding v.
//
//kama:generated kama:enum
func NewAutomationUnit(v automationUnitKind) AutomationUnit {
	return AutomationUnit{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v AutomationUnit) Value() automationUnitKind {
	return v.value
}

// AutomationUnit_Unknown is a AutomationUnit whose tag is missing or names no
// variant. Tag is the tag read, HasTag tells whether it was present, and Json
// is the JSON value read.
//
//kama:generated kama:enum
type AutomationUnit_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// isAutomationUnit makes AutomationUnit_Unknown a automationUnitKind. It does
// nothing.
//
//kama:generated kama:enum
func (AutomationUnit_Unknown) isAutomationUnit() {}

// Validate reports a AutomationUnit holding no variant or a
// AutomationUnit_Unknown, and calls the Validate method of the variant v holds
// where it has one.
//
//kama:generated kama:enum
func (v AutomationUnit) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "AutomationUnit holds no variant")
	case AutomationUnit_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "AutomationUnit holds an unknown variant")
	case AnsibleRoleUnit:
		return x.Validate(stopOnFirstError)
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "type" as its first member. It writes the Json of a AutomationUnit_Unknown as
// it is.
//
//kama:generated kama:enum
func (v AutomationUnit) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case AnsibleRoleUnit:
		return kamaEnumMarshalJson(enc, "type", "ansible-role", x)
	case AutomationUnit_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "AutomationUnit_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "AutomationUnit holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "type" names. A value whose tag
// is missing, is no string or names no variant decodes into
// AutomationUnit_Unknown.
//
//kama:generated kama:enum
func (v *AutomationUnit) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "AutomationUnit", "type")
	if err == nil {
		switch tag {
		case "ansible-role":
			var x AnsibleRoleUnit

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = AutomationUnit{value: x}

			return err
		}

		err = kamaEnumUnknownTag("AutomationUnit", "type", tag, has)
	}

	u := AutomationUnit_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = AutomationUnit{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "type" as
// an attribute.
//
//kama:generated kama:enum
func (v AutomationUnit) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case AnsibleRoleUnit:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "ansible-role"))
	case AutomationUnit_Unknown:
		return validator.New(validator.ErrEncode, "AutomationUnit_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "AutomationUnit holds no variant")
}

// UnmarshalXML decodes the variant the attribute "type" names. An element whose
// tag is missing or names no variant is skipped and decodes into
// AutomationUnit_Unknown.
//
//kama:generated kama:enum
func (v *AutomationUnit) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "type")
	if has {
		switch tag {
		case "ansible-role":
			var x AnsibleRoleUnit

			err := d.DecodeElement(&x, &start)
			*v = AutomationUnit{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("AutomationUnit", "type", tag, has)
	*v = AutomationUnit{value: AutomationUnit_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// AnsibleProfile applies the ansible roles of Units in order.
type AnsibleProfile struct {
	Units []AutomationUse `json:"units,omitzero"`

	Unknown map[string]any `json:",embed"`
}

func (AnsibleProfile) isAutomationProfile() {}

func (p AnsibleProfile) Validate(bool) error {
	warnUnknownVariant("", p.Unknown)
	for i, u := range p.Units {
		warnUnknown(fmt.Sprintf("units[%d]", i), u.Unknown)
	}
	return nil
}

// AutomationUse is one application of an automation unit.
type AutomationUse struct {
	// Unit is the <name>/<variant> ref of an automation unit.
	Unit string `json:"unit"`
	// Vars are the values of the vars the unit declares, by name. A secret var
	// must not be in it.
	Vars map[string]any `json:"vars,omitzero"`

	Unknown map[string]any `json:",embed"`
}

// AnsibleRoleUnit is an ansible role. The root of the unit's tree is the role
// dir.
type AnsibleRoleUnit struct {
	Vars []VarDecl `json:"vars,omitzero"`

	Unknown map[string]any `json:",embed"`
}

func (AnsibleRoleUnit) isAutomationUnit() {}

func (u AnsibleRoleUnit) Validate(bool) error {
	warnUnknownVariant("", u.Unknown)
	var v validation
	var names []string
	for i, d := range u.Vars {
		where := fmt.Sprintf("vars[%d]", i)
		warnUnknown(where, d.Unknown)
		v.required(where+".name", d.Name)
		if d.Name != "" && slices.Contains(names, d.Name) {
			v.add(fmt.Errorf("%s.name %q is declared twice", where, d.Name))
		}
		names = append(names, d.Name)
	}
	return v.err()
}

// VarDecl declares a var that an automation unit takes.
type VarDecl struct {
	Name     string `json:"name"`
	Required bool   `json:"required,omitzero"`
	// Secret says that the var takes its value only at run time. A profile must
	// not set it, since a profile is a plain file that people share and commit.
	Secret bool `json:"secret,omitzero"`

	Unknown map[string]any `json:",embed"`
}

package configjson

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"

	"github.com/ngicks/kama/kamaruntime/validator"
)

// ParseMachine decodes and validates the config.json of a machine. A type
// that names no kind is an error. Unknown members are logged as warnings.
func ParseMachine(body []byte) (Machine, error) {
	var m Machine
	if err := json.Unmarshal(body, &m); err != nil {
		return Machine{}, err
	}
	if err := m.Validate(false); err != nil {
		return Machine{}, err
	}
	return m, nil
}

// ProfileAndUnits returns the members that every kind of machine has.
func (v Machine) ProfileAndUnits() (profile string, units []string) {
	switch m := v.value.(type) {
	case LimaMachine:
		return m.Profile, m.Units
	case BootcMachine:
		return m.Profile, m.Units
	}
	return "", nil
}

// machineKind is the body of a machine's config.json.
//
//kama:enum tagged, name=Machine, tag="type", LimaMachine="lima", BootcMachine="bootc"
type machineKind interface {
	isMachine()
}

// Machine holds one variant of machineKind. Its JSON and XML forms carry the
// tag "type".
//
//kama:generated kama:enum
type Machine struct {
	value machineKind
}

// NewMachine returns a Machine holding v.
//
//kama:generated kama:enum
func NewMachine(v machineKind) Machine {
	return Machine{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v Machine) Value() machineKind {
	return v.value
}

// Machine_Unknown is a Machine whose tag is missing or names no variant. Tag is
// the tag read, HasTag tells whether it was present, and Json is the JSON value
// read.
//
//kama:generated kama:enum
type Machine_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// isMachine makes Machine_Unknown a machineKind. It does nothing.
//
//kama:generated kama:enum
func (Machine_Unknown) isMachine() {}

// Validate reports a Machine holding no variant or a Machine_Unknown, and calls
// the Validate method of the variant v holds where it has one.
//
//kama:generated kama:enum
func (v Machine) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "Machine holds no variant")
	case Machine_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "Machine holds an unknown variant")
	case LimaMachine:
		return x.Validate(stopOnFirstError)
	case BootcMachine:
		return x.Validate(stopOnFirstError)
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "type" as its first member. It writes the Json of a Machine_Unknown as it is.
//
//kama:generated kama:enum
func (v Machine) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case LimaMachine:
		return kamaEnumMarshalJson(enc, "type", "lima", x)
	case BootcMachine:
		return kamaEnumMarshalJson(enc, "type", "bootc", x)
	case Machine_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "Machine_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "Machine holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "type" names. A value whose tag
// is missing, is no string or names no variant decodes into Machine_Unknown.
//
//kama:generated kama:enum
func (v *Machine) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "Machine", "type")
	if err == nil {
		switch tag {
		case "lima":
			var x LimaMachine

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Machine{value: x}

			return err
		case "bootc":
			var x BootcMachine

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Machine{value: x}

			return err
		}

		err = kamaEnumUnknownTag("Machine", "type", tag, has)
	}

	u := Machine_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = Machine{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "type" as
// an attribute.
//
//kama:generated kama:enum
func (v Machine) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case LimaMachine:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "lima"))
	case BootcMachine:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "bootc"))
	case Machine_Unknown:
		return validator.New(validator.ErrEncode, "Machine_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "Machine holds no variant")
}

// UnmarshalXML decodes the variant the attribute "type" names. An element whose
// tag is missing or names no variant is skipped and decodes into
// Machine_Unknown.
//
//kama:generated kama:enum
func (v *Machine) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "type")
	if has {
		switch tag {
		case "lima":
			var x LimaMachine

			err := d.DecodeElement(&x, &start)
			*v = Machine{value: x}

			return err
		case "bootc":
			var x BootcMachine

			err := d.DecodeElement(&x, &start)
			*v = Machine{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("Machine", "type", tag, has)
	*v = Machine{value: Machine_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// LimaMachine is a stock cloud image booted by Lima from the template Profile.
//
// The files of Units, in order, and then the machine's own rootfs dir are
// copied over the guest's root once, right after the instance is created.
type LimaMachine struct {
	// Profile is a path in the machine's resolved tree.
	Profile string `json:"profile,omitzero"`
	// Units are <name>/<variant> refs of machine units.
	Units []string `json:"units,omitzero"`

	Unknown map[string]any `json:",embed"`
}

func (LimaMachine) isMachine() {}

func (m LimaMachine) Validate(bool) error {
	warnUnknownVariant("", m.Unknown)
	var v validation
	v.relative("profile", m.Profile)
	return v.err()
}

// BootcMachine is a bootc image built from Containerfile and booted by Lima
// from the template Profile.
//
// The build context of Containerfile holds the machine's resolved tree and
// Units. Containerfile copies what the image needs. Nothing is copied into the
// booted guest.
type BootcMachine struct {
	// Containerfile is a path in the machine's resolved tree.
	Containerfile string `json:"containerfile,omitzero"`
	// Profile is a path in the machine's resolved tree.
	Profile string `json:"profile,omitzero"`
	// Units are <name>/<variant> refs of machine units.
	Units []string `json:"units,omitzero"`

	Unknown map[string]any `json:",embed"`
}

func (BootcMachine) isMachine() {}

func (m BootcMachine) Validate(bool) error {
	warnUnknownVariant("", m.Unknown)
	var v validation
	v.relative("containerfile", m.Containerfile)
	v.relative("profile", m.Profile)
	return v.err()
}

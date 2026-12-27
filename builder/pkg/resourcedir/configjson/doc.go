// Package configjson models config.json, the file every definition of the
// resource tree except a machine unit carries in its resolved tree. Its
// top-level member "type" selects the kind of the definition, and the other
// members form the body of that kind.
//
// The tagged unions are generated from the //kama:enum directives. Run
// `just generate` at the repository root after changing a directive or a
// variant.
//
// README.md at the repository root documents every config.json member, since
// JSON cannot carry comments.
package configjson

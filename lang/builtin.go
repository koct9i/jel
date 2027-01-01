package lang

import "github.com/koct9i/jel/types"

// Constant is an immutable value in the builtin namespace.
type Constant struct {
	Type  types.Type
	Value Value
}

var byBuiltin = map[string]Constant{
	"true":  {Type: types.BoolType, Value: true},
	"false": {Type: types.BoolType, Value: false},
	"null":  {Type: types.NullType, Value: nil},
	"none":  {Type: types.NoneType, Value: types.NoneValue{}},
}

// Builtin resolves a predefined constant, function or instantiated type value.
// Parameterized descriptors use type syntax; constructors need type arguments.
func Builtin(name string) (Constant, bool) {
	if value, ok := byBuiltin[name]; ok {
		// Literal bindings win over their type names. Explicit type syntax
		// provides the null and none descriptors as expression values.
		return value, true
	}
	if typ, err := (types.Resolver{}).Resolve(name); err == nil {
		return Constant{Type: types.TypeType, Value: typ}, true
	}
	return Constant{}, false
}

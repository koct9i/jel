package lang_test

import (
	"reflect"
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestBuiltinValues(t *testing.T) {
	for _, tc := range []struct {
		name  string
		typ   types.Type
		value any
	}{
		{"map", lang.OpMapEach, lang.OperatorValue{Op: lang.OpMapEach}},
		{"int", types.TypeType, types.IntType},
		{"type", types.TypeType, types.TypeType},
		{"true", types.BoolType, true},
		{"false", types.BoolType, false},
		{"null", types.NullType, nil},
		{"none", types.NoneType, types.NoneValue{}},
	} {
		constant, ok := lang.Builtin(tc.name)
		if !ok || constant.Type != tc.typ || !reflect.DeepEqual(constant.Value, tc.value) {
			t.Fatal(tc.name, constant, ok)
		}
		if err := constant.Type.Validate(constant.Value); err != nil {
			t.Fatal(tc.name, err)
		}
	}
	for _, name := range []string{"nullType", "unitType"} {
		if _, ok := lang.Builtin(name); ok {
			t.Fatal("obsolete singleton type binding", name)
		}
	}
}

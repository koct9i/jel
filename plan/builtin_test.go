package plan_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func TestFirstClassBuiltins(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`map([1,2], func($x:int){$x+1})`, types.List{int64(2), int64(3)}},
		{`$f:=map; $f([1,2], (*)(_,2))`, types.List{int64(2), int64(4)}},
		{`func($f:operator<MapEach>){$f([1,2],(*)(_,2))}(map)`, types.List{int64(2), int64(4)}},
		{`[{age:1}].(map([.age],func($x:int){$x+1}))`, types.List{types.List{int64(2)}}},
		{`$T:=int; $T(3)`, int64(3)},
		{`func($t:type){$t}(int)`, types.IntType},
		{`$T:=list<number>; $T([1,2])`, types.List{int64(1), int64(2)}},
		{`type(3)`, types.IntType},
		{`type<type>(3)`, types.IntType},
		{`type<int>(3)`, int64(3)},
		{`3 ~> type()`, types.IntType},
		{`int ~> type`, types.IntType},
		{`type(int)(3)`, types.IntType},
		{`$reflect:=type; $reflect(3)`, types.IntType},
		{`type({a:int})`, types.RecordOf(map[string]types.Type{"a": types.TypeType})},
		{`type<{a:int}>`, types.RecordOf(map[string]types.Type{"a": types.IntType})},
		{`type((int,str))`, types.TupleOf(types.TypeType, types.TypeType)},
		{`type<(int,str)>`, types.TupleOf(types.IntType, types.StrType)},
		{`(int ~> type)(3)`, int64(3)},
		{`type<null>`, types.NullType},
		{`type<unit>`, types.UnitType},
		{`type`, types.TypeType},
		{`type<null>(null)`, nil},
		{`type<unit>(unit)`, struct{}{}},
		{`type<unit>(())`, struct{}{}},
		{`type(type<null>)`, types.TypeType},
		{`type(type<unit>)`, types.TypeType},
		{`type(null)`, types.NullType},
		{`type(unit)`, types.UnitType},
		{`type(type)`, types.TypeType},
		{`null ~> type<null>`, nil},
		{`unit ~> type<unit>`, struct{}{}},
		{`func($x:null){$x}(null)`, nil},
		{`func($x:unit){$x}(unit)`, struct{}{}},
		{`type<str | null>(null)`, nil},
		{`set<str>`, types.MapOf(types.StrType, types.UnitType)},
		{`map<unit,str>`, types.MapOf(types.UnitType, types.StrType)},
		{`map<str,int>`, types.MapOf(types.StrType, types.IntType)},
		{`func<int,str>`, types.FuncOf(types.IntType, types.StrType)},
		{`type<map<str,int>>`, types.MapOf(types.StrType, types.IntType)},
		{`type(int)`, types.TypeType},
		{`type(map)`, lang.OpMapEach},
		{`[true,false,null,unit]`, types.List{true, false, nil, struct{}{}}},
		{`[null,unit,type<null>,type<unit>]`, types.List{nil, struct{}{}, types.NullType, types.UnitType}},
		{`[int,list<int>,map]`, types.List{types.IntType, types.ListOf(types.IntType), lang.OperatorValue{Op: lang.OpMapEach}}},
		{`$map:=func($x:int){$x+10}; (map([1],func($x:int){$x+1}), $map(1))`, types.Tuple{types.List{int64(2)}, int64(11)}},
		{`$int:=func($x:int){$x+10}; (int(1),$int(1))`, types.Tuple{int64(1), int64(11)}},
		{`$true:=false; (true,$true)`, types.Tuple{true, false}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			c := plan.Compiler{Operations: code.Registry{}}
			source := parse(t, tc.source)
			before := canonical(t, source)
			p := compilePlan(t, c, source, types.NeverType)
			for range 2 {
				if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatal(got, err, tc.want)
				}
				p = reloadProgram(t, c, p, types.NeverType, nil)
			}
			if canonical(t, source) != before {
				t.Fatal("changed source")
			}
		})
	}
}

func TestBuiltinVariableFallbackCompatibility(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`$map([1,2], (*)(_,2))`, types.List{int64(2), int64(4)}},
		{`$reduce([1,2,3], (+))`, int64(6)},
	} {
		p := compilePlan(t, plan.Compiler{Operations: code.Registry{}}, parse(t, tc.source), types.NeverType)
		if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatal(tc.source, got, err)
		}
	}
}

func TestLiteralTypeNamesValidateRuntimeCasts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		typ   types.Type
		value any
	}{
		{"null", types.NullType, nil},
		{"unit", types.UnitType, struct{}{}},
		{"type", types.TypeType, types.IntType},
	} {
		c := plan.Compiler{Operations: code.Registry{}}
		names := map[string]types.Type{"value": types.AnyType}
		source := `$value ~> type<` + tc.name + `>`
		p, err := c.Compile(parse(t, source), types.NeverType, names)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		p = reloadProgram(t, c, p, types.NeverType, names)
		if got, err := p.Eval(nil, types.Record{"value": tc.value}); err != nil || !reflect.DeepEqual(got, tc.value) || p.Type() != tc.typ {
			t.Fatal(tc.name, got, err, p.Type())
		}
		if _, err := p.Eval(nil, types.Record{"value": int64(1)}); err == nil || !strings.Contains(err.Error(), "cast to "+tc.name) {
			t.Fatal(tc.name, err)
		}
	}
}

func TestSingletonDescriptorsRequireTypeSyntax(t *testing.T) {
	c := plan.Compiler{Operations: code.Registry{}}
	for _, source := range []string{
		`nullType`, `unitType`, `type<nullType>`, `type<unitType>`,
		`null(null)`, `unit(unit)`, `type<null>(1)`, `type<unit>(1)`,
	} {
		if _, err := c.Compile(parse(t, source), types.NeverType, nil); err == nil {
			t.Fatal("accepted", source)
		}
	}
}

func TestExplicitContextAndBuiltinNames(t *testing.T) {
	reads := 0
	flag, err := generated.NewScalar(types.BoolType, func(context.Context) (bool, error) {
		reads++
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	input := types.RecordOf(map[string]types.Type{"map": types.IntType, "int": types.StrType, "true": types.BoolType})
	value := types.Record{"map": int64(9), "int": "field", "true": flag}
	c := plan.Compiler{Operations: code.Registry{}}
	p := compilePlan(t, c, parse(t, `(map([1],func($x:int){$x+1}),.map,int(2),.int,true)`), input)
	p = reloadProgram(t, c, p, input, nil)
	want := types.Tuple{types.List{int64(2)}, int64(9), int64(2), "field", true}
	if got, err := p.Eval(value, nil); err != nil || !reflect.DeepEqual(got, want) || reads != 0 {
		t.Fatal(got, err, reads)
	}
	p = compilePlan(t, c, parse(t, `.true`), input)
	if got, err := p.Eval(value, nil); err != nil || got != false || reads != 1 {
		t.Fatal(got, err, reads)
	}

	row := types.RecordOf(map[string]types.Type{"age": types.IntType})
	for _, source := range []string{`age`, `.age[true].(age)`, `[ $ ][age >= 18]`} {
		if _, err := c.Compile(parse(t, source), row, nil); err == nil || !strings.Contains(err.Error(), `unknown builtin "age"`) {
			t.Fatal(source, err)
		}
	}
	p = compilePlan(t, c, parse(t, `[$][.age >= 18].age`), row)
	if got, err := p.Eval(types.Record{"age": int64(20)}, nil); err != nil || !reflect.DeepEqual(got, types.List{int64(20)}) {
		t.Fatal(got, err)
	}
}

func TestDeclaredTypeValuesInBuiltinNamespace(t *testing.T) {
	id := types.Nominal("Hidden", types.IntType)
	resolver, err := types.NewResolver(map[string]types.Type{"lower": id, "app.id": id})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Types: resolver, Operations: code.Registry{}}
	for _, source := range []string{`lower`, `app.id`, `$T:=app.id; $T`, `type(app.id) ~> type`} {
		p := compilePlan(t, c, parse(t, source), types.NeverType)
		p = reloadProgram(t, c, p, types.NeverType, nil)
		want := types.Type(id)
		if strings.HasPrefix(source, "type") {
			want = types.TypeType
		}
		if got, err := p.Eval(nil, nil); err != nil || got != want {
			t.Fatal(source, got, err)
		}
	}
	for _, source := range []string{`lower($value)`, `$T:=app.id; $T($value)`, `$value ~> app.id`} {
		names := map[string]types.Type{"value": types.AnyType}
		p, err := c.Compile(parse(t, source), types.NeverType, names)
		if err != nil {
			t.Fatal(source, err)
		}
		p = reloadProgram(t, c, p, types.NeverType, names)
		if got, err := p.Eval(nil, types.Record{"value": int64(7)}); err != nil || got != int64(7) || p.Type() != id {
			t.Fatal(source, got, err, p.Type())
		}
	}
}

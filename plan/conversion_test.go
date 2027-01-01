package plan_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestConversionConformance(t *testing.T) {
	fn := lang.FuncValue{Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
		Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0].(int64) + 1, nil }}
	partial := lang.PartialValue{Schema: types.PartialOf(lang.OpAdd, types.BlankType, types.IntType),
		Target: lang.OperatorValue{Op: lang.OpAdd}, Captures: []any{int64(1)}}
	mapType := types.MapOf(types.StrType, types.IntType)
	mapping, err := memory.NewMap(mapType, []store.Entry[string, int64]{{Key: "x", Value: 3}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		typ   types.Type
		value any
		bad   any
	}{
		{"any", types.AnyType, int64(3), nil},
		{"none", types.NoneType, types.NoneValue{}, nil},
		{"null", types.NullType, nil, types.NoneValue{}},
		{"bool", types.BoolType, true, int64(1)},
		{"int", types.IntType, int64(3), 3.0},
		{"float", types.FloatType, 3.5, int64(3)},
		{"decimal", types.DecimalType, json.Number("3.5"), "3.5"},
		{"number", types.NumberType, json.Number("3.5"), "3.5"},
		{"str", types.StrType, "text", int64(3)},
		{"timestamp", types.TimestampType, time.Unix(100, 0).UTC(), "today"},
		{"duration", types.DurationType, time.Second, int64(1)},
		{"list", types.ListOf(types.IntType), types.List{int64(3)}, types.List{"bad"}},
		{"tuple", types.TupleOf(types.IntType, types.StrType), types.Tuple{int64(3), "x"}, types.Tuple{int64(3)}},
		{"record", types.RecordOf(map[string]types.Type{"x": types.IntType}), types.Record{"x": int64(3)}, types.Record{"x": "bad"}},
		{"map", mapType, mapping, types.Record{"x": int64(3)}},
		{"opt", types.OptOf(types.IntType), store.Some[any](int64(3)), store.Some[any]("bad")},
		{"func", fn.Signature, fn, "bad"},
		{"operator", lang.OpAdd, lang.OperatorValue{Op: lang.OpAdd}, lang.OperatorValue{Op: lang.OpSub}},
		{"partial", partial.Schema, partial, lang.OperatorValue{Op: lang.OpAdd}},
		{"nominal", types.Nominal("ID", types.IntType), int64(3), "bad"},
		{"union", types.UnionOf(types.IntType, types.StrType), int64(3), false},
		{"intersection", types.IntersectionOf(types.NumberType, types.IntType), int64(3), 3.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver, err := types.NewResolver(map[string]types.Type{"Target": tc.typ})
			if err != nil {
				t.Fatal(err)
			}
			c := plan.Compiler{Types: resolver, Operations: code.Registry{}}
			for _, source := range []string{`Target($value)`, `$value ~> Target`, `$T:=Target; $T($value)`} {
				for _, from := range []types.Type{tc.typ, types.AnyType} {
					names := map[string]types.Type{"value": from}
					p, err := c.Compile(parse(t, source), nil, names)
					if err != nil {
						t.Fatal(source, from, err)
					}
					p = reloadProgram(t, c, p, nil, names)
					if !p.Type().Equal(tc.typ) {
						t.Fatal(source, from, p.Type(), tc.typ)
					}
					got, err := p.Eval(nil, types.Record{"value": tc.value})
					if err != nil {
						t.Fatal(source, from, err)
					}
					if err := tc.typ.Validate(got); err != nil {
						t.Fatal(source, from, err)
					}
					if f, ok := got.(lang.FuncValue); ok {
						if result, err := f.Apply(&lang.Run{Context: t.Context()}, nil, []any{int64(3)}); err != nil || result != int64(4) {
							t.Fatal(result, err)
						}
					} else if !reflect.DeepEqual(got, tc.value) {
						t.Fatal(source, from, got, tc.value)
					}
					if from == types.AnyType && tc.typ != types.AnyType {
						if _, err := p.Eval(nil, types.Record{"value": tc.bad}); err == nil || !strings.Contains(err.Error(), "cast to") {
							t.Fatal("missing runtime validation:", source, tc.bad, err)
						}
					}
				}
			}
		})
	}
}

func TestNestedNarrowingAndRejections(t *testing.T) {
	for _, source := range []string{
		`$xs:list<any> := [1]; list<int>($xs)`,
		`$xs:tuple<any> := (1,); tuple<int>($xs)`,
		`$x:{x:any} := {x:1}; type<{x:int}>($x)`,
		`$x:opt<any> := opt(1); opt<int>($x)`,
	} {
		p := expectedProgram(t, source, plan.Compiler{Operations: code.Registry{}})
		got, err := p.Eval(nil, nil)
		if err != nil || p.Type().Validate(got) != nil {
			t.Fatal(source, got, err)
		}
	}
	for _, source := range []string{
		`int(1.5)`, `float(1)`, `str(1)`, `int("1")`,
		`list<float>([1])`, `list<opt<int>>([1])`,
		`tuple<int>((1,2))`, `type<{x:int}>({y:1})`,
		`$m:=map {"x":1}; map<int,int>($m)`,
	} {
		if _, err := (plan.Compiler{Operations: code.Registry{}}).Plan(parse(t, source), nil, nil); err == nil {
			t.Fatal("accepted unsupported conversion", source)
		}
	}
}

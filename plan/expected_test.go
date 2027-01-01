package plan_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

// Exercise the public phase boundaries: inferred contracts must survive loading
// without relying on source application context or another optimizer pass.
func expectedProgram(t *testing.T, source string, compiler plan.Compiler) *plan.Program {
	t.Helper()
	tree := parse(t, source)
	before := canonical(t, tree)
	p, err := compiler.Plan(tree, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if canonical(t, tree) != before {
		t.Fatal("planning changed source syntax")
	}
	for range 3 {
		wire, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := compiler.Load(decode(t, string(wire)), nil, nil)
		if err != nil {
			t.Fatal("load:", err)
		}
		again, err := json.Marshal(loaded)
		if err != nil || !bytes.Equal(wire, again) || !loaded.Type().Equal(p.Type()) {
			t.Fatalf("loaded plan changed type or JSON: %s -> %s, %v", p.Type(), loaded.Type(), err)
		}
		p = loaded
	}
	program, err := p.Prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	return program
}

func TestRecursiveExpectedTypes(t *testing.T) {
	list := types.ListOf(types.IntType)
	record := types.RecordOf(map[string]types.Type{"x": list})
	for _, tc := range []struct {
		source string
		typ    types.Type
		want   any
	}{
		{`{x: []} : {x:list<int>}`, record, types.Record{"x": types.List{}}},
		{`type<{x:list<int>}>({x: []})`, record, types.Record{"x": types.List{}}},
		{`{x: []} ~> type<{x:list<int>}>`, record, types.Record{"x": types.List{}}},
		{`([],) : tuple<list<int>>`, types.TupleOf(list), types.Tuple{types.List{}}},
		{`list<list<int>>([[]])`, types.ListOf(list), types.List{types.List{}}},
		{`$xs := [[]]; $ys := $xs; $ys : list<list<int>>`, types.ListOf(list), types.List{types.List{}}},
		{`$xs := [1]; $xs : list<number>`, types.ListOf(types.NumberType), types.List{int64(1)}},
		{`func<int,list<int>>(func($x){[]})(3)`, list, types.List{}},
		{`func<int,any>(func($x){$x})(3)`, types.AnyType, int64(3)},
		{`func<int,list<list<int>>>(func($x){[[]]})(3)`, types.ListOf(list), types.List{types.List{}}},
		{`func($x:list<list<int>>){$x}([[]])`, types.ListOf(list), types.List{types.List{}}},
		{`$f := func($x:list<list<int>>){$x}; $g := $f(_); $g([[]])`, types.ListOf(list), types.List{types.List{}}},
		{`map([1,2],func($x){[]}) : list<list<int>>`, types.ListOf(list), types.List{types.List{}, types.List{}}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			p := expectedProgram(t, tc.source, plan.Compiler{Operations: code.Registry{}})
			if !p.Type().Equal(tc.typ) {
				t.Fatal(p.Type(), tc.typ)
			}
			got, err := p.Eval(nil, nil)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, tc.want, err)
			}
			if err := p.Type().Validate(got); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestExpectedTypesInCallbacksAndMaps(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`list<func<int,int>>([func($x){$x}, (+)(_,1)]).($(3))`, types.List{int64(3), int64(4)}},
		{`func<int,func<int,int>>(func($x){func($y){$x+$y}})(2)(3)`, int64(5)},
		{`func<int,func<(int,int),int>>(func($x){(+)})(0)(2,3)`, int64(5)},
		{`($xs := [func($x){$x}]; $xs : list<func<int,int>>).($(3))`, types.List{int64(3)}},
		{`type<{f:func<int,int>}>({f:(+)(_,1)}).f(3)`, int64(4)},
		{`"TupleAt"(func<(int,int),int>,tuple<func<(int,int),int>>(((+),)),0)(2,3)`, int64(5)},
		{`map<str,func<int,int>>(map {"f":func($x){$x+1}})("f")()(3)`, int64(4)},
		{`map<str,func<(int,int),int>>(map {"f":(+)})("f")()(2,3)`, int64(5)},
		{`type([{f: []}] : list<{f:list<int>}>) == list<{f:list<int>}>`, true},
		{`type([map {}] : list<map<str,int>>) == list<map<str,int>>`, true},
		{`type(map {"x": []} : map<str,list<int>>) == map<str,list<int>>`, true},
		{`opt<list<func<int,int>>>()([func($x){$x+1}]).($(3))`, types.List{int64(4)}},
		{`type(opt<list<list<int>>>([[]])()) == list<list<int>>`, true},
		{`type(opt([[]]) : opt<list<list<int>>>) == opt<list<list<int>>>`, true},
		{`$f:=func($x){$xs := [[]]; $xs}; type(func<int,list<list<int>>>($f)(1)) == list<list<int>>`, true},
		{`func<int,list<func<int,int>>>(func($x){[func($y){$x+$y}]})(2).($(3))`, types.List{int64(5)}},
		{`func<int,list<func<int,int>>>(func($x){map([1],func($y){(+)(_, $y)})})(0).($(3))`, types.List{int64(4)}},
		{`$make:=opt; $f := $make(func($x){$x}); ($f : opt<func<int,int>>)()(3)`, int64(3)},
		{`$fs := map([1],func($x){func($y){$x+$y}}); ($fs : list<func<int,int>>).($(3))`, types.List{int64(4)}},
		{`$f:=func($x){[]}; $xs:=$f(1); $xs : list<int>`, types.List{}},
		{`opt([])([1/0])`, types.List{}},
		{`opt<func<int,int>>(func($x){$x})(func($x){$x+1})(3)`, int64(3)},
		{`map([1,2],($f:=func($x){[]};$f)) : list<list<int>>`, types.List{types.List{}, types.List{}}},
		{`map([1,2],($offset:=1;func($x){$x+$offset}))`, types.List{int64(2), int64(3)}},
		{`list<func<int,int>>([1].(func($x){$x+1})).($(3))`, types.List{int64(4)}},
		{`map<str,func<int,int>>(map {"a":1}.(func($x){$x+1}))("a")()(3)`, int64(4)},
	} {
		t.Run(tc.source, func(t *testing.T) {
			p := expectedProgram(t, tc.source, plan.Compiler{Operations: code.Registry{}})
			got, err := p.Eval(nil, nil)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, tc.want, err)
			}
		})
	}
}

func TestExpectedTypesRejectIncompatibleValues(t *testing.T) {
	for _, tc := range []struct{ source, message string }{
		{`{x: []} : {y:list<int>}`, `missing field "y"`},
		{`{x: [], y:1} : {x:list<int>}`, `unexpected field "y"`},
		{`([],) : tuple<list<int>,int>`, "tuple expects 2 items"},
		{`[0] : list<opt<int>>`, "not assignable"},
		{`[null] : list<opt<null>>`, "not assignable"},
		{`func<int,str>(func($x){$x})`, "cannot cast"},
		{`$xs := [[]]; $ints := $xs : list<list<int>>; $xs : list<list<str>>`, "not assignable"},
		{`$fs := [func($x){$x}]; $ints := $fs : list<func<int,int>>; $fs : list<func<str,str>>`, "not assignable"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			_, err := (plan.Compiler{Operations: code.Registry{}}).Plan(parse(t, tc.source), nil, nil)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("got %v, want %q", err, tc.message)
			}
		})
	}
}

func TestIntrinsicSuppliesAggregateContext(t *testing.T) {
	calls := 0
	entry := func(input types.Type) lang.Intrinsic {
		return lang.Intrinsic{Name: "test.context", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{input}, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { calls++; return int64(7), nil },
		}}
	}
	registry, err := (code.Registry{}).WithIntrinsics(entry(types.ListOf(types.ListOf(types.IntType))))
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	for _, source := range []string{`"test.context"([[]])`, `([[]],) ~> "test.context"`, `$xs := [[]]; "test.context"($xs)`} {
		p := expectedProgram(t, source, c)
		if calls != 0 {
			t.Fatal("planning or preparation executed a data kernel")
		}
		if got, err := p.Eval(nil, nil); err != nil || got != int64(7) || calls != 1 {
			t.Fatal(got, err, calls)
		}
		calls = 0
	}
	registry, err = registry.WithIntrinsics(entry(types.ListOf(types.ListOf(types.StrType))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (plan.Compiler{Operations: registry}).Plan(parse(t, `"test.context"([[]])`), nil, nil); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal("expected ambiguous intrinsic:", err)
	}
}

package plan_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func TestOptConstructionAndCalls(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`opt<int>(0)`, store.Some[any](int64(0))},
		{`opt(0)`, store.Some[any](int64(0))},
		{`opt<null>(null)`, store.Some[any](nil)},
		{`opt(null)`, store.Some[any](nil)},
		{`opt<int>()`, types.NoneValue{}},
		{`opt<int>(none)`, types.NoneValue{}},
		{`opt(none)`, types.NoneValue{}},
		{`opt<int>(0)()`, int64(0)},
		{`opt(0)(7)`, int64(0)},
		{`opt<int>()(7)`, int64(7)},
		{`opt(false)(true)`, false},
		{`opt<null>(null)()`, nil},
		{`opt<null>(null)(null)`, nil},
		{`lookup(map {"a":0},"a")()`, int64(0)},
		{`lookup(map {"a":0},"b")(7)`, int64(7)},
		{`opt<int>(opt(3))()`, int64(3)},
		{`opt(opt(3))()()`, int64(3)},
		{`opt(opt<int>()) != none`, true},
		{`opt(opt<int>())() == none`, true},
		{`opt(opt(none)) != none`, true},
		{`opt<opt<none>>(opt(none)) != none`, true},
		{`$f:=opt; $f(3)()`, int64(3)},
		{`$T:=opt<int>; $T()(7)`, int64(7)},
		{`0 ~> opt<int> ~> type()`, types.OptOf(types.IntType)},
		{`(0 ~> opt<int>())()`, int64(0)},
		{`opt<list<int>>([])()`, types.List{}},
		{`opt<func<int,int>>(func($x){$x+1})()(2)`, int64(3)},
		{`opt<func<int,int>>()(func($x){$x+1})(2)`, int64(3)},
		{`opt<func<(int,int),int>>((+))()(2,3)`, int64(5)},
		{`opt(3) : func<(),int> ~> type()`, types.Signature(nil, types.IntType)},
		{`$f:=opt(3) : func<(),int>; $f()`, int64(3)},
		{`$f:=opt<int>() : func<int,int>; $f(7)`, int64(7)},
		{`$f:=opt<int>()(_); $f(7)`, int64(7)},
		{`map([1,2],opt).($())`, types.List{int64(1), int64(2)}},
		{`[1,2].(opt<int>()($+1))`, types.List{int64(2), int64(3)}},
		{`[1,2][opt<bool>()($>1)]`, types.List{int64(2)}},
		{`true and opt<bool>()(true)`, true},
		{`opt<opt<int>>()(opt(4))()`, int64(4)},
		{`$x:any:=3; opt<int>($x)()`, int64(3)},
		{`$x:any:=opt(3); opt<int>($x)()`, int64(3)},
		{`$x:any:=none; opt<int>($x)==none`, true},
	} {
		t.Run(tc.source, func(t *testing.T) {
			compiler := plan.Compiler{Operations: code.Registry{}}
			tree := parse(t, tc.source)
			before := canonical(t, tree)
			p := compilePlan(t, compiler, tree, nil)
			if canonical(t, tree) != before {
				t.Fatal("construction changed the caller's syntax")
			}
			for range 2 {
				p = reloadProgram(t, compiler, p, nil, nil)
				got, err := p.Eval(nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatal(got, tc.want)
				}
				if err := p.Type().Validate(got); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestOptEmptyMapPayload(t *testing.T) {
	compiler := plan.Compiler{Operations: code.Registry{}}
	p := compilePlan(t, compiler, parse(t, `opt<map<str,int>>(map {})()`), nil)
	p = reloadProgram(t, compiler, p, nil, nil)
	got, err := p.Eval(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := types.MapOf(types.StrType, types.IntType).Validate(got); err != nil {
		t.Fatal(err)
	}
}

func TestOptDefaultEvaluation(t *testing.T) {
	for _, source := range []string{`opt(3)(1/0)`, `opt(3)((/)(1,0))`, `opt<number>(3)(1/0)`} {
		if got := evalCall(t, source); got != int64(3) {
			t.Fatal(source, got)
		}
	}
	for _, source := range []string{`opt<int>()()`, `opt<int>()(1/0)`, `$x:any:="bad"; opt<int>($x)()`} {
		compiler := plan.Compiler{Operations: code.Registry{}}
		p := compilePlan(t, compiler, parse(t, source), nil)
		p = reloadProgram(t, compiler, p, nil, nil)
		if _, err := p.Eval(nil, nil); err == nil {
			t.Fatal("missing evaluation error", source)
		}
	}
}

func TestOptCallsReadOnlySelectedValues(t *testing.T) {
	callees, payloads, defaults := 0, 0, 0
	failure := errors.New("stored payload failed")
	payload, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { payloads++; return 3, nil })
	if err != nil {
		t.Fatal(err)
	}
	fallback, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { defaults++; return 7, nil })
	if err != nil {
		t.Fatal(err)
	}
	var value any = store.Some[any](payload)
	registry, err := (code.Registry{}).WithIntrinsics(lang.Intrinsic{Name: "test.optional", Func: lang.FuncValue{
		Signature: types.Signature(nil, types.OptOf(types.IntType)),
		Apply:     func(*lang.Run, any, []any) (any, error) { callees++; return value, nil },
	}})
	if err != nil {
		t.Fatal(err)
	}
	compiler := plan.Compiler{Operations: registry}
	names := map[string]types.Type{"default": types.IntType}
	planned, err := compiler.Plan(parse(t, `"test.optional"()($default)`), nil, names)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(planned)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := compiler.Load(decode(t, string(wire)), nil, names)
	if err != nil {
		t.Fatal(err)
	}
	p, err := loaded.Prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	if callees != 0 || payloads != 0 || defaults != 0 {
		t.Fatal("planning or preparation evaluated data", callees, payloads, defaults)
	}
	vars := types.Record{"default": fallback}
	if got, err := p.Eval(nil, vars); err != nil || got != int64(3) || callees != 1 || payloads != 1 || defaults != 0 {
		t.Fatal(got, err, callees, payloads, defaults)
	}
	value = types.NoneValue{}
	if got, err := p.Eval(nil, vars); err != nil || got != int64(7) || callees != 2 || payloads != 1 || defaults != 1 {
		t.Fatal(got, err, callees, payloads, defaults)
	}
	broken, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { return 0, failure })
	if err != nil {
		t.Fatal(err)
	}
	value = store.Some[any](broken)
	if _, err := p.Eval(nil, vars); !errors.Is(err, failure) || callees != 3 || defaults != 1 {
		t.Fatal(err, callees, defaults)
	}
}

func TestOptCallsRejectInvalidApplications(t *testing.T) {
	for _, source := range []string{
		`opt()`, `opt(1,2)`, `opt<int>(1,2)`, `opt<int>(_)`, `opt<int>("bad")`,
		`opt(3)("bad")`, `opt<int>()(1,2)`, `opt<int>()(3.0)`,
		`0 : opt<int>`, `null : opt<null>`,
	} {
		if _, err := (plan.Compiler{Operations: code.Registry{}}).Compile(parse(t, source), nil, nil); err == nil {
			t.Fatal("accepted", source)
		}
	}
}

func TestOptConstructionEvaluatesOnce(t *testing.T) {
	for _, source := range []string{
		`opt("test.value"())()`, `opt<int>("test.value"())()`,
		`("test.value"() ~> opt<int>)()`, `$T:=opt<int>; $T("test.value"())()`,
	} {
		t.Run(source, func(t *testing.T) {
			calls := 0
			registry, err := (code.Registry{}).WithIntrinsics(lang.Intrinsic{Name: "test.value", Func: lang.FuncValue{
				Signature: types.Signature(nil, types.IntType),
				Apply:     func(*lang.Run, any, []any) (any, error) { calls++; return int64(3), nil },
			}})
			if err != nil {
				t.Fatal(err)
			}
			compiler := plan.Compiler{Operations: registry}
			p := compilePlan(t, compiler, parse(t, source), nil)
			p = reloadProgram(t, compiler, p, nil, nil)
			if calls != 0 {
				t.Fatal("construction evaluated data during compilation", calls)
			}
			for i := 1; i <= 2; i++ {
				if got, err := p.Eval(nil, nil); err != nil || got != int64(3) || calls != i {
					t.Fatal(got, err, calls)
				}
			}
		})
	}
}

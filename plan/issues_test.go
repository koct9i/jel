package plan_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func TestGuardPredicateIsBackendDefined(t *testing.T) {
	reads := 0
	registry, err := (code.Registry{}).WithIntrinsics(lang.Intrinsic{Name: "test.nativeStr", Func: lang.FuncValue{
		Signature: types.Signature([]types.Type{types.StrType}, types.BoolType),
		Apply:     func(_ *lang.Run, _ any, args []any) (any, error) { _, ok := args[0].(string); return ok, nil },
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	p, err := c.Compile(decode(t, `{"guard":{"predicate":"test.nativeStr","checks":[{"$":"value"}],"then":1,"else":2}}`), nil, map[string]types.Type{"value": types.StrType})
	if err != nil {
		t.Fatal(err)
	}
	p = reloadProgram(t, c, p, nil, map[string]types.Type{"value": types.StrType})
	stored, err := generated.NewScalar(types.StrType, func(context.Context) (string, error) { reads++; return "stored", nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value any
		want  int64
	}{{"native", 1}, {stored, 2}} {
		if got, err := p.Eval(nil, types.Record{"value": tc.value}); err != nil || got != tc.want {
			t.Fatal(got, err)
		}
	}
	if reads != 0 {
		t.Fatal("guard read a stored scalar", reads)
	}
}

func TestTypeAndAbsenceEquality(t *testing.T) {
	for _, source := range []string{
		`type(3) == int`, `type(int) == type`, `type(type) == type`,
		`type<{a:int}> == type<{a:int}>`, `int != str`, `none == none`, `none != null`,
		`list<int>==list<int>`, `not (list<int>==list<str>)`,
		`list<list<int>>==list<list<int>>`, `type<list<int>>==list<int>`,
		`map<str,list<int>>==map<str,list<int>>`, `func<int,int>==func<int,int>`,
	} {
		if got := evalCall(t, source); got != true {
			t.Fatal(source, got)
		}
	}
}

func TestMapAndNoneExpressions(t *testing.T) {
	c := plan.Compiler{Operations: code.Registry{}}
	for _, source := range []string{
		`map {"a": 1, "b": 2,}`, `map {int: "integer", str: "text"}`,
		`map {} : map<type,str>`, `map {"absent": none} : map<str,opt<int>>`,
		`map {"step": (+)} : map<str,func<(int,int),int>>`,
	} {
		t.Run(source, func(t *testing.T) {
			p := compilePlan(t, c, parse(t, source), nil)
			for range 2 {
				p = reloadProgram(t, c, p, nil, nil)
				got, err := p.Eval(nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := p.Type().Validate(got); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	for source, want := range map[string]any{
		`require(map {int: "integer"}, int)`:                                     "integer",
		`require(map {"a": 1}, "a")`:                                             int64(1),
		`require(map {"step": (+)} : map<str,func<(int,int),int>>, "step")(2,3)`: int64(5),
		`none : opt<int>`: types.NoneValue{},
	} {
		if got := evalCall(t, source); !reflect.DeepEqual(got, want) {
			t.Fatal(source, got, want)
		}
	}
	p := compilePlan(t, c, parse(t, `map {type<list<int>>: 1, type<list<int>>: 2}`), nil)
	if _, err := p.Eval(nil, nil); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal(err)
	}
}

func TestLocationConstructorAcceptsConstantReference(t *testing.T) {
	if got := evalCall(t, `$origin := "site"; "jel.at.v1"(type<func<(int,int),int>>, $origin, (intr("Add") : func<(int,int),int>))(1,2)`); got != int64(3) {
		t.Fatal(got)
	}
}

func TestPlanningAndPreparationAreSeparate(t *testing.T) {
	constructors, providers := 0, 0
	signature := types.Signature([]types.Type{types.IntType}, types.IntType)
	registry, err := (code.Registry{}).WithIntrinsics(lang.Intrinsic{Name: "test.make.identity", Factory: true,
		Func: lang.FuncValue{Signature: types.Signature(nil, signature), Apply: func(*lang.Run, any, []any) (any, error) {
			constructors++
			return lang.FuncValue{Signature: signature, Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil }}, nil
		}}})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry, Provider: expressionProvider(func(_ lang.Expr, fn lang.FuncValue) (lang.FuncValue, bool, error) {
		providers++
		return fn, false, nil
	})}
	planned, err := c.Plan(parse(t, `"test.make.identity"(type<func<int,int>>)(3)`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(planned)
	if err != nil {
		t.Fatal(err)
	}
	c.Trace = func(plan.Decision) { t.Fatal("loading reran optimization") }
	loaded, err := c.Load(decode(t, string(wire)), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if constructors != 0 || providers != 0 {
		t.Fatal("planning invoked runtime code", constructors, providers)
	}
	p, err := loaded.Prepare(c.Provider)
	if err != nil {
		t.Fatal(err)
	}
	if constructors != 1 || providers != 1 {
		t.Fatal(constructors, providers)
	}
	for range 2 {
		if got, err := p.Eval(nil, nil); err != nil || got != int64(3) {
			t.Fatal(got, err)
		}
	}
	if constructors != 1 {
		t.Fatal("evaluation rebuilt a static kernel")
	}
}

func TestPreparationRejectsMalformedConstructorOutput(t *testing.T) {
	result := types.Signature(nil, types.IntType)
	registry, err := (code.Registry{}).WithIntrinsics(lang.Intrinsic{Name: "test.invalid.function", Factory: true,
		Func: lang.FuncValue{Signature: types.Signature(nil, result), Apply: func(*lang.Run, any, []any) (any, error) {
			return lang.FuncValue{Apply: func(*lang.Run, any, []any) (any, error) { return nil, nil }}, nil
		}}})
	if err != nil {
		t.Fatal(err)
	}
	planned, err := (plan.Compiler{Operations: registry}).Plan(parse(t, `"test.invalid.function"(type<func<(),int>>)()`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planned.Prepare(nil); err == nil || !strings.Contains(err.Error(), "invalid kernel function") {
		t.Fatal(err)
	}
}

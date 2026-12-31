package plan_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

const intAddKey = `{"name":"Add","signature":{"@type":{"->":[{"Tuple":["Int","Int"]},"Int"]}}}`

func intrinsicRootJSON(t *testing.T, p *plan.Program) []byte {
	t.Helper()
	tree, err := expr.NewTree(p.Root())
	if err != nil {
		t.Fatal(err)
	}
	wire, err := expr.EncodeJSON(tree)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func TestIntrinsicCallsAndRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`$intr("Add")(1, 2)`, int64(3)},
		{`$intr("Add")(1, 2.5)`, float64(3.5)},
		{`$intr("Eq")("a", "a")`, true},
		{`Ic("Add", 1, 2)`, int64(3)},
		{`Ic("Add", 1, 2.5)`, float64(3.5)},
		{`Ic("Add", 1, 2) : Number`, int64(3)},
		{`Ic("Add", 1, 2) : Any`, int64(3)},
		{`Ic("Eq", "a", "a")`, true},
		{`Ic("Add", Ic("Mul", 2, 3), 4)`, int64(10)},
		{`$intr := 0; Ic("Add", 1, 2)`, int64(3)},
		{`($intr("Add") : Function<(Int, Int), Int>)(1, 2)`, int64(3)},
		{`$f := $intr("Add"); $f(1, 2)`, int64(3)},
		{`$registry := $intr; $registry("Add")(1, 2)`, int64(3)},
		{`$f := ($intr("Add") : Function<(Int, Int), Int>)(_, 2); $f(5)`, int64(7)},
		{`$map([1, 2], ($intr("Add") : Function<(Int, Int), Int>)(_, 2))`, types.Array{int64(3), int64(4)}},
		{`$map([1, 2], $intr("Add")(_, 2))`, types.Array{int64(3), int64(4)}},
		{`$require := function($a: Any, $b: Any) { 999 }; $intr("Add")(1, 2)`, int64(3)},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tree := parse(t, tc.source)
			original := canonical(t, tree)
			p, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{})
			if err != nil {
				t.Fatal(err)
			}
			if canonical(t, tree) != original {
				t.Fatal("changed source syntax")
			}
			wire := intrinsicRootJSON(t, p)
			if !strings.Contains(string(wire), `"Ic"`) {
				t.Fatal("did not lower intrinsic applications", string(wire))
			}
			reloaded, err := plan.Compile(decode(t, string(wire)), types.NeverType, nil, exec.Registry{})
			if err != nil {
				t.Fatal(string(wire), err)
			}
			for _, program := range []*plan.Program{p, reloaded} {
				got, err := program.Eval(nil, nil)
				if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatal(got, err, tc.want)
				}
			}
		})
	}
}

func TestExplicitIntrinsicLookup(t *testing.T) {
	call := decode(t, `{"()":[{"$require":[{"$":"intr"},`+intAddKey+`]},1,2]}`)
	p, err := plan.Compile(call, types.NeverType, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) {
		t.Fatal(got, err)
	}
	signature := types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)
	for _, wire := range []string{
		`{"$intr":[` + intAddKey + `]}`,
		`{"$lookup":[{"$":"intr"},` + intAddKey + `]}`,
	} {
		p, err := plan.Compile(decode(t, wire), types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if !p.Type().Equal(types.OptionOf(signature)) {
			t.Fatal(p.Type())
		}
		out, err := p.Eval(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		value, present := out.(store.Option[any]).Get()
		if !present || !value.(lang.FunctionValue).Type().Equal(signature) {
			t.Fatal(value, present)
		}
		missing := strings.Replace(wire, "Add", "missing", 1)
		p, err = plan.Compile(decode(t, missing), types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		out, err = p.Eval(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, present := out.(store.Option[any]).Get(); present {
			t.Fatal("missing intrinsic lookup returned a value")
		}
	}
	for _, wire := range []string{
		`{"$require":[{"$":"intr"},` + strings.Replace(intAddKey, "Add", "missing", 1) + `]}`,
		`{"$require":[{"$":"intr"},` + strings.Replace(intAddKey, `},"Int"]`, `},"String"]`, 1) + `]}`,
	} {
		if _, err := plan.Compile(decode(t, wire), types.NeverType, nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), "unknown intrinsic") {
			t.Fatal("accepted a missing signature key", wire, err)
		}
	}
}

func TestIntrinsicResultOverloads(t *testing.T) {
	registry, err := (exec.Registry{}).WithIntrinsics(
		exec.Intrinsic{Name: "test.result.v1", Function: lang.FunctionValue{
			Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
			Apply:     func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil },
		}},
		exec.Intrinsic{Name: "test.result.v1", Function: lang.FunctionValue{
			Signature: types.Signature([]types.Type{types.IntType}, types.StringType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return "selected", nil },
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{`$intr("test.result.v1")(1)`, `$intr("Add")`, `Ic("test.result.v1", 1)`} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, registry); err == nil || !strings.Contains(err.Error(), "ambiguous intrinsic") {
			t.Fatal(source, err)
		}
	}
	for _, source := range []string{
		`($intr("test.result.v1") : Function<Int, String>)(1)`,
		`$f : Function<Int, String> := $intr("test.result.v1"); $f(1)`,
		`$f := $intr("test.result.v1"); ($f : Function<Int, String>)(1)`,
		`Ic("test.result.v1", 1) : String`,
		`$value : String := Ic("test.result.v1", 1); $value`,
		`(function($value: String) { $value })(Ic("test.result.v1", 1) : String)`,
	} {
		p, err := plan.Compile(parse(t, source), types.NeverType, nil, registry)
		if err != nil {
			t.Fatal(source, err)
		}
		for range 2 {
			got, err := p.Eval(nil, nil)
			if err != nil || got != "selected" {
				t.Fatal(got, err)
			}
			p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), types.NeverType, nil, registry)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	p, err := plan.Compile(decode(t, `{"Ic":["test.result.v1",{"@type":"String"},1]}`), types.NeverType, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	p = reloadProgram(t, plan.Compiler{Operations: registry}, p, types.NeverType, nil)
	if got, err := p.Eval(nil, nil); err != nil || got != "selected" {
		t.Fatal(got, err)
	}
	if _, err := plan.Compile(decode(t, `{"Ic":["test.result.v1",{"@type":"Bool"},1]}`), types.NeverType, nil, registry); err == nil {
		t.Fatal("accepted a missing result overload")
	}
}

func TestIntrinsicArgumentsReadOnceInOrder(t *testing.T) {
	var reads []string
	left, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) {
		reads = append(reads, "left")
		return 1, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) {
		reads = append(reads, "right")
		return 2, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(parse(t, `Ic("Add", $left, $right)`), types.NeverType,
		map[string]types.Type{"left": types.IntType, "right": types.IntType}, exec.Registry{})
	if err != nil || len(reads) != 0 {
		t.Fatal(err, reads)
	}
	for range 2 {
		got, err := p.Eval(nil, types.Record{"left": left, "right": right})
		if err != nil || got != int64(3) {
			t.Fatal(got, err)
		}
	}
	if !reflect.DeepEqual(reads, []string{"left", "right", "left", "right"}) {
		t.Fatal(reads)
	}
	failure := errors.New("left failed")
	broken, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { return 0, failure })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Eval(nil, types.Record{"left": broken, "right": right}); !errors.Is(err, failure) || len(reads) != 4 {
		t.Fatal(err, reads)
	}
}

func TestIntrinsicNominalSignatureAndBoundKernel(t *testing.T) {
	id := types.Nominal("Hidden", types.IntType)
	resolver, err := types.NewResolver(map[string]types.Type{"ID": id})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := (exec.Registry{}).WithIntrinsics(exec.Intrinsic{Name: "test.identity.v1", Function: lang.FunctionValue{
		Signature: types.FunctionOf(id, id), Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil },
	}})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]types.Type{"value": id}
	config := plan.Compiler{Types: resolver, Operations: registry}
	p, err := config.Compile(parse(t, `$intr("test.identity.v1")($value)`), types.NeverType, names)
	if err != nil {
		t.Fatal(err)
	}
	wire := intrinsicRootJSON(t, p)
	if !strings.Contains(string(wire), `"ID"`) || strings.Contains(string(wire), `"Hidden"`) {
		t.Fatal("lost the resolver's nominal reference", string(wire))
	}
	p, err = config.Compile(decode(t, string(wire)), types.NeverType, names)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, types.Record{"value": int64(13)}); err != nil || got != int64(13) || !p.Type().Equal(id) {
		t.Fatal(got, err, p.Type())
	}
	code, err := registry.Resolve(exec.OpAdd, types.ArrayOf(types.FloatType), types.FloatType)
	if err != nil {
		t.Fatal(err)
	}
	registry, err = registry.WithIntrinsics(exec.Intrinsic{Name: "test.broadcast.v1", Function: code.View(
		exec.OperatorValue{Op: exec.OpAdd}, types.Signature(code.Args, code.Result))})
	if err != nil {
		t.Fatal(err)
	}
	p, err = plan.Compile(parse(t, `$intr("test.broadcast.v1")([1.5], 2.5)`), types.NeverType, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), types.NeverType, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, types.Array{float64(4)}) {
		t.Fatal(got, err)
	}
}

func TestIntrinsicShadowingAndErrors(t *testing.T) {
	source := `$intr := function($name: String) { function($a: Int, $b: Int) { 77 } }; $intr("Add")(1, 2)`
	p, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(77) {
		t.Fatal(got, err)
	}
	for _, source := range []string{
		`$intr("missing")(1, 2)`, `$intr("Add")(true, false)`,
		`Ic("missing", 1, 2)`, `Ic("Add", true, false)`,
		`Ic("Add", 1)`, `Ic("Add", 1, 2, 3)`,
	} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), "no intrinsic") {
			t.Fatal(source, err)
		}
	}
	if _, err := plan.Compile(parse(t, "$intr"), types.NeverType, nil, noIntrinsicRegistry{}); err == nil || !strings.Contains(err.Error(), "does not expose intrinsics") {
		t.Fatal(err)
	}
	if _, err := plan.Compile(decode(t, `{"@builtin":"missing"}`), types.NeverType, nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), "unknown builtin") {
		t.Fatal(err)
	}
}

func TestIntrinsicFunctionSignatures(t *testing.T) {
	tuple := types.TupleOf(types.IntType, types.IntType)
	callback := types.FunctionOf(types.IntType, types.IntType)
	registry, err := (exec.Registry{}).WithIntrinsics(
		exec.Intrinsic{Name: "test.arity", Function: lang.FunctionValue{
			Signature: types.Signature(nil, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return int64(9), nil },
		}},
		exec.Intrinsic{Name: "test.arity", Function: lang.FunctionValue{
			Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
			Apply:     func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil },
		}},
		exec.Intrinsic{Name: "test.tuple", Function: lang.FunctionValue{
			Signature: types.Signature([]types.Type{tuple}, types.IntType),
			Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
				items := args[0].(types.Tuple)
				return items[0].(int64) + items[1].(int64), nil
			},
		}},
		exec.Intrinsic{Name: "test.operator", Function: lang.FunctionValue{
			Signature: types.Signature([]types.Type{lang.OpAdd}, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return int64(7), nil },
		}},
		exec.Intrinsic{Name: "test.callback", Function: lang.FunctionValue{
			Signature: types.Signature([]types.Type{callback}, types.IntType),
			Apply: func(run *lang.Run, _ any, args []any) (any, error) {
				function := args[0].(lang.FunctionValue)
				return function.Apply(run, function, []any{int64(4)})
			},
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		source string
		want   int64
	}{
		{`$intr("test.arity")()`, 9},
		{`Ic("test.arity")`, 9},
		{`$intr("test.arity")(3)`, 3},
		{`Ic("test.arity", 3)`, 3},
		{`$intr("test.tuple")($tuple)`, 5},
		{`Ic("test.tuple", $tuple)`, 5},
		{`$intr("test.operator")((+))`, 7},
		{`Ic("test.operator", (+))`, 7},
		{`($intr("test.callback") : Function<Function<Int, Int>, Int>)(function($x) { $x + 1 })`, 5},
		{`Ic("test.callback", function($x) { $x + 1 })`, 5},
		{`$f := function($x) { $x + 1 }; Ic("test.callback", $f)`, 5},
	} {
		p, err := plan.Compile(parse(t, tc.source), types.NeverType, map[string]types.Type{"tuple": tuple}, registry)
		if err != nil {
			t.Fatal(tc.source, err)
		}
		p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), types.NeverType, map[string]types.Type{"tuple": tuple}, registry)
		if err != nil {
			t.Fatal(tc.source, err)
		}
		got, err := p.Eval(nil, types.Record{"tuple": types.Tuple{int64(2), int64(3)}})
		if err != nil || got != tc.want {
			t.Fatal(tc.source, got, err)
		}
	}
}

func TestIntrinsicLookupChecksRefinedType(t *testing.T) {
	registry, err := exec.NewRegistry(exec.Builtins(), exec.CallRule{
		Name: "custom.require", Tier: exec.TierExact, Callable: exec.OperatorPattern(lang.OpRequire),
		Args: exec.Args(exec.Exact(lang.IntrinsicMapType), exec.Exact(lang.IntrinsicKeyType)),
		Build: func(exec.Bindings, []*exec.Code) (*exec.Code, error) {
			return &exec.Code{Form: "custom.require", Overload: exec.Overload{Result: types.AnyType},
				Call: func(*exec.Run, any, []any) (any, error) { return int64(1), nil }}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(decode(t, `{"$require":[{"$":"intr"},`+intAddKey+`]}`), types.NeverType, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Eval(nil, nil); err == nil || !strings.Contains(err.Error(), "expected Function") {
		t.Fatal("returned a value outside the refined type", err)
	}
}

// A registry may check source syntax without providing portable kernels.
type noIntrinsicRegistry struct{}

func (noIntrinsicRegistry) NewChecker(resolver types.Resolver) lang.Checker {
	return (exec.Registry{}).NewChecker(resolver)
}

type invalidFactoryRegistry struct{ exec.Registry }
type invalidFactoryChecker struct{ lang.Checker }

func (r invalidFactoryRegistry) NewChecker(resolver types.Resolver) lang.Checker {
	return invalidFactoryChecker{r.Registry.NewChecker(resolver)}
}

func (c invalidFactoryChecker) BindIntrinsic(name string, signature *types.FunctionType) (lang.Intrinsic, bool, error) {
	if name == "test.invalidFactory.v1" {
		return lang.Intrinsic{Name: name, Factory: true, Function: lang.FunctionValue{
			Signature: signature,
			Apply:     func(*lang.Run, any, []any) (any, error) { panic("invalid constructor was invoked") },
		}}, true, nil
	}
	return c.Checker.(lang.IntrinsicResolver).BindIntrinsic(name, signature)
}

func TestIntrinsicResolverValidatesFactory(t *testing.T) {
	tree := decode(t, `{"$require":[{"$":"intr"},{"name":"test.invalidFactory.v1","signature":{"@type":{"->":["Int","Int"]}}}]}`)
	if _, err := plan.Compile(tree, types.NeverType, nil, invalidFactoryRegistry{}); err == nil || !strings.Contains(err.Error(), "must return a Function") {
		t.Fatal("accepted an invalid constructor from a resolver", err)
	}
}

func TestNativeIntrinsicUsesOperatorName(t *testing.T) {
	operator := types.NewOperator(types.OperatorDefinition{Name: "HostAdd", Source: "hostAdd", Arity: 2, Callable: true})
	registry, err := exec.NewRegistry(map[exec.Op]exec.Operation{operator: {Overloads: []exec.Overload{
		exec.Binary(types.IntNative, types.IntNative, types.IntNative, func(a, b int64) int64 { return a + b }),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(parse(t, `$intr("HostAdd")(2,3)`), types.NeverType, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := p.Eval(nil, nil); err != nil || got != int64(5) {
			t.Fatal(got, err)
		}
		p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), types.NeverType, nil, registry)
		if err != nil {
			t.Fatal(err)
		}
	}
}

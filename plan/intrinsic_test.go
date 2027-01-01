package plan_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

const intAddKey = `{"name":{"str":"Add"},"signature":{"type":{"->":[{"tuple":["int","int"]},"int"]}}}`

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
		{`intr("Add")(1, 2)`, int64(3)},
		{`intr("Add")(1, 2.5)`, float64(3.5)},
		{`intr("Eq")("a", "a")`, true},
		{`"Add"(1, 2)`, int64(3)},
		{`"Add"(1, 2.5)`, float64(3.5)},
		{`"Add"(1, 2) : number`, int64(3)},
		{`"Add"(1, 2) : any`, int64(3)},
		{`"Eq"("a", "a")`, true},
		{`"Add"("Mul"(2, 3), 4)`, int64(10)},
		{`$intr := 0; "Add"(1, 2)`, int64(3)},
		{`(intr("Add") : func<(int, int), int>)(1, 2)`, int64(3)},
		{`$f := intr("Add"); $f(1, 2)`, int64(3)},
		{`$registry := intr; $registry("Add")(1, 2)`, int64(3)},
		{`$f := (intr("Add") : func<(int, int), int>)(_, 2); $f(5)`, int64(7)},
		{`map([1, 2], (intr("Add") : func<(int, int), int>)(_, 2))`, types.List{int64(3), int64(4)}},
		{`map([1, 2], intr("Add")(_, 2))`, types.List{int64(3), int64(4)}},
		{`$require := func($a: any, $b: any) { 999 }; intr("Add")(1, 2)`, int64(3)},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tree := parse(t, tc.source)
			original := canonical(t, tree)
			p, err := plan.Compile(tree, nil, nil, code.Registry{})
			if err != nil {
				t.Fatal(err)
			}
			if canonical(t, tree) != original {
				t.Fatal("changed source syntax")
			}
			wire := intrinsicRootJSON(t, p)
			if !hasIntrinsic(p.Root(), "Add") && !hasIntrinsic(p.Root(), "Eq") {
				t.Fatal("did not lower intrinsic applications", string(wire))
			}
			reloaded, err := plan.Compile(decode(t, string(wire)), nil, nil, code.Registry{})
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
	call := decode(t, `{"()":[{"()":["require","intr",`+intAddKey+`]},1,2]}`)
	p, err := plan.Compile(call, nil, nil, code.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) {
		t.Fatal(got, err)
	}
	signature := types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)
	for _, wire := range []string{
		`{"()":["intr",` + intAddKey + `]}`,
		`{"()":["lookup","intr",` + intAddKey + `]}`,
	} {
		p, err := plan.Compile(decode(t, wire), nil, nil, code.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if !p.Type().Equal(types.OptOf(signature)) {
			t.Fatal(p.Type())
		}
		out, err := p.Eval(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		value, present := out.(store.Opt[any]).Get()
		if !present || !value.(lang.FuncValue).Type().Equal(signature) {
			t.Fatal(value, present)
		}
		missing := strings.Replace(wire, "Add", "missing", 1)
		p, err = plan.Compile(decode(t, missing), nil, nil, code.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		out, err = p.Eval(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, present := out.(store.Opt[any]).Get(); present {
			t.Fatal("missing intrinsic lookup returned a value")
		}
	}
	for _, wire := range []string{
		`{"()":["require","intr",` + strings.Replace(intAddKey, "Add", "missing", 1) + `]}`,
		`{"()":["require","intr",` + strings.Replace(intAddKey, `},"int"]`, `},"str"]`, 1) + `]}`,
	} {
		if _, err := plan.Compile(decode(t, wire), nil, nil, code.Registry{}); err == nil || !strings.Contains(err.Error(), "unknown intrinsic") {
			t.Fatal("accepted a missing signature key", wire, err)
		}
	}
}

func TestIntrinsicResultOverloads(t *testing.T) {
	registry, err := (code.Registry{}).WithIntrinsics(
		lang.Intrinsic{Name: "test.result.v1", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
			Apply:     func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil },
		}},
		lang.Intrinsic{Name: "test.result.v1", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{types.IntType}, types.StrType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return "selected", nil },
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{`intr("test.result.v1")(1)`, `intr("Add")`, `"test.result.v1"(1)`} {
		if _, err := plan.Compile(parse(t, source), nil, nil, registry); err == nil || !strings.Contains(err.Error(), "ambiguous intrinsic") {
			t.Fatal(source, err)
		}
	}
	for _, source := range []string{
		`(intr("test.result.v1") : func<int, str>)(1)`,
		`$f : func<int, str> := intr("test.result.v1"); $f(1)`,
		`$f := intr("test.result.v1"); ($f : func<int, str>)(1)`,
		`"test.result.v1"(1) : str`,
		`$value : str := "test.result.v1"(1); $value`,
		`(func($value: str) { $value })("test.result.v1"(1) : str)`,
	} {
		p, err := plan.Compile(parse(t, source), nil, nil, registry)
		if err != nil {
			t.Fatal(source, err)
		}
		for range 2 {
			got, err := p.Eval(nil, nil)
			if err != nil || got != "selected" {
				t.Fatal(got, err)
			}
			p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), nil, nil, registry)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	p, err := plan.Compile(decode(t, `{"()":[{"str":"test.result.v1"},{"type":"str"},1]}`), nil, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	p = reloadProgram(t, plan.Compiler{Operations: registry}, p, nil, nil)
	if got, err := p.Eval(nil, nil); err != nil || got != "selected" {
		t.Fatal(got, err)
	}
	if _, err := plan.Compile(decode(t, `{"()":[{"str":"test.result.v1"},{"type":"bool"},1]}`), nil, nil, registry); err == nil {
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
	p, err := plan.Compile(parse(t, `"Add"($left, $right)`), nil,
		map[string]types.Type{"left": types.IntType, "right": types.IntType}, code.Registry{})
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
	registry, err := (code.Registry{}).WithIntrinsics(lang.Intrinsic{Name: "test.identity.v1", Func: lang.FuncValue{
		Signature: types.FuncOf(id, id), Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil },
	}})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]types.Type{"value": id}
	config := plan.Compiler{Types: resolver, Operations: registry}
	p, err := config.Compile(parse(t, `intr("test.identity.v1")($value)`), nil, names)
	if err != nil {
		t.Fatal(err)
	}
	wire := intrinsicRootJSON(t, p)
	if !strings.Contains(string(wire), `"ID"`) || strings.Contains(string(wire), `"Hidden"`) {
		t.Fatal("lost the resolver's nominal reference", string(wire))
	}
	p, err = config.Compile(decode(t, string(wire)), nil, names)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, types.Record{"value": int64(13)}); err != nil || got != int64(13) || !p.Type().Equal(id) {
		t.Fatal(got, err, p.Type())
	}
	boundCode, err := registry.Resolve(lang.OpAdd, types.ListOf(types.FloatType), types.FloatType)
	if err != nil {
		t.Fatal(err)
	}
	registry, err = registry.WithIntrinsics(lang.Intrinsic{Name: "test.broadcast.v1", Func: boundCode.View(
		lang.OperatorValue{Op: lang.OpAdd}, types.Signature(boundCode.Args, boundCode.Result))})
	if err != nil {
		t.Fatal(err)
	}
	p, err = plan.Compile(parse(t, `intr("test.broadcast.v1")([1.5], 2.5)`), nil, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), nil, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, types.List{float64(4)}) {
		t.Fatal(got, err)
	}
}

func TestIntrinsicShadowingAndErrors(t *testing.T) {
	source := `$intr := func($name: str) { func($a: int, $b: int) { 77 } }; $intr("Add")(1, 2)`
	p, err := plan.Compile(parse(t, source), nil, nil, code.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(77) {
		t.Fatal(got, err)
	}
	for _, source := range []string{
		`intr("missing")(1, 2)`, `intr("Add")(true, false)`,
		`"missing"(1, 2)`, `"Add"(true, false)`,
		`"Add"(1)`, `"Add"(1, 2, 3)`,
	} {
		if _, err := plan.Compile(parse(t, source), nil, nil, code.Registry{}); err == nil || !strings.Contains(err.Error(), "no intrinsic") {
			t.Fatal(source, err)
		}
	}
	if _, err := plan.Compile(parse(t, "intr"), nil, nil, noIntrinsicRegistry{}); err == nil || !strings.Contains(err.Error(), "does not expose intrinsics") {
		t.Fatal(err)
	}
	if _, err := plan.Compile(decode(t, `"missing"`), nil, nil, code.Registry{}); err == nil || !strings.Contains(err.Error(), "unknown builtin") {
		t.Fatal(err)
	}
}

func TestIntrinsicFuncSignatures(t *testing.T) {
	tuple := types.TupleOf(types.IntType, types.IntType)
	callback := types.FuncOf(types.IntType, types.IntType)
	registry, err := (code.Registry{}).WithIntrinsics(
		lang.Intrinsic{Name: "test.arity", Func: lang.FuncValue{
			Signature: types.Signature(nil, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return int64(9), nil },
		}},
		lang.Intrinsic{Name: "test.arity", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
			Apply:     func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil },
		}},
		lang.Intrinsic{Name: "test.tuple", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{tuple}, types.IntType),
			Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
				items := args[0].(types.Tuple)
				return items[0].(int64) + items[1].(int64), nil
			},
		}},
		lang.Intrinsic{Name: "test.operator", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{lang.OpAdd}, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return int64(7), nil },
		}},
		lang.Intrinsic{Name: "test.callback", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{callback}, types.IntType),
			Apply: func(run *lang.Run, _ any, args []any) (any, error) {
				fn := args[0].(lang.FuncValue)
				return fn.Apply(run, fn, []any{int64(4)})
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
		{`intr("test.arity")()`, 9},
		{`"test.arity"()`, 9},
		{`intr("test.arity")(3)`, 3},
		{`"test.arity"(3)`, 3},
		{`intr("test.tuple")($tuple)`, 5},
		{`"test.tuple"($tuple)`, 5},
		{`intr("test.operator")((+))`, 7},
		{`"test.operator"((+))`, 7},
		{`(intr("test.callback") : func<func<int, int>, int>)(func($x) { $x + 1 })`, 5},
		{`"test.callback"(func($x) { $x + 1 })`, 5},
		{`$f := func($x) { $x + 1 }; "test.callback"($f)`, 5},
	} {
		p, err := plan.Compile(parse(t, tc.source), nil, map[string]types.Type{"tuple": tuple}, registry)
		if err != nil {
			t.Fatal(tc.source, err)
		}
		p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), nil, map[string]types.Type{"tuple": tuple}, registry)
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
	registry, err := code.NewRegistry(code.Builtins(), code.CallRule{
		Name: "custom.require", Tier: code.TierExact, Callable: lang.OperatorPattern(lang.OpRequire),
		Args: lang.Args(lang.Exact(lang.IntrinsicMapType), lang.Exact(lang.IntrinsicKeyType)),
		Build: func(lang.Bindings, []*code.Binding) (*code.Binding, error) {
			return &code.Binding{Name: "test.custom.require", Factory: true, Form: "custom.require", Result: types.AnyType,
				Apply: func(*lang.Run, any, []any) (any, error) { return int64(1), nil }}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A named alias keeps the lookup in the runtime refinement path.
	registry, err = registry.WithFamilies(code.Family{Name: "test.custom.require", Bind: func(sig *types.FuncType) (lang.Intrinsic, error) {
		output := sig.Result().(*types.FuncType)
		return lang.Intrinsic{Name: "test.custom.require", Factory: true, Func: lang.FuncValue{Signature: sig, Apply: func(*lang.Run, any, []any) (any, error) {
			return lang.FuncValue{Signature: output, Apply: func(*lang.Run, any, []any) (any, error) { return int64(1), nil }}, nil
		}}}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(decode(t, `{"block":[{":=":["strict","require"]},{"$strict":["intr",`+intAddKey+`]}]}`), nil, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Eval(nil, nil); err == nil || !strings.Contains(err.Error(), "expected func<") {
		t.Fatal("returned a value outside the refined type", err)
	}
}

// A registry may check source syntax without providing portable kernels.
type noIntrinsicRegistry struct{}

func (noIntrinsicRegistry) NewChecker(resolver types.Resolver) lang.Checker {
	return (code.Registry{}).NewChecker(resolver)
}

type invalidFactoryRegistry struct{ code.Registry }
type invalidFactoryChecker struct{ lang.Checker }

func (r invalidFactoryRegistry) NewChecker(resolver types.Resolver) lang.Checker {
	return invalidFactoryChecker{r.Registry.NewChecker(resolver)}
}

func (c invalidFactoryChecker) BindIntrinsic(name string, signature *types.FuncType) (lang.Intrinsic, bool, error) {
	if name == "test.invalidFactory.v1" {
		return lang.Intrinsic{Name: name, Factory: true, Func: lang.FuncValue{
			Signature: signature,
			Apply:     func(*lang.Run, any, []any) (any, error) { panic("invalid constructor was invoked") },
		}}, true, nil
	}
	return c.Checker.(lang.IntrinsicResolver).BindIntrinsic(name, signature)
}

func TestIntrinsicResolverValidatesFactory(t *testing.T) {
	tree := decode(t, `{"()":["require","intr",{"name":{"str":"test.invalidFactory.v1"},"signature":{"type":{"->":["int","int"]}}}]}`)
	if _, err := plan.Compile(tree, nil, nil, invalidFactoryRegistry{}); err == nil || !strings.Contains(err.Error(), "must return a function") {
		t.Fatal("accepted an invalid constructor from a resolver", err)
	}
}

func TestNativeIntrinsicUsesOperatorName(t *testing.T) {
	operator := types.NewOperator(types.OperatorDefinition{Name: "HostAdd", Source: "hostAdd", Arity: 2, Callable: true})
	registry, err := code.NewRegistry(map[lang.Op]code.Operation{operator: {Overloads: []code.Overload{
		code.Binary(types.IntNative, types.IntNative, types.IntNative, func(a, b int64) int64 { return a + b }),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(parse(t, `intr("HostAdd")(2,3)`), nil, nil, registry)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := p.Eval(nil, nil); err != nil || got != int64(5) {
			t.Fatal(got, err)
		}
		p, err = plan.Compile(decode(t, string(intrinsicRootJSON(t, p))), nil, nil, registry)
		if err != nil {
			t.Fatal(err)
		}
	}
}

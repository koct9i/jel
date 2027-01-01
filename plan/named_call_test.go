package plan_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

func TestCallCalleeValues(t *testing.T) {
	c := plan.Compiler{Operations: code.Registry{}}
	for _, source := range []string{
		`"Add"(1, 2)`,
		`$name := "Add"; $name(1, 2)`,
		`$name := "Add"; $name(type<int>, 1, 2)`,
		`(+)(1, 2)`,
		`func($x: int) { $x + 1 }(2)`,
		`$T := type<int>; $T(3)`,
		`int(3)`,
		`1 ~> "Add"(2)`,
		`1 ~> "Add"(type<int>, 2)`,
		`$name := "Add"; 1 ~> $name(type<int>, 2)`,
	} {
		t.Run(source, func(t *testing.T) {
			tree := parse(t, source)
			before := canonical(t, tree)
			p := compilePlan(t, c, tree, types.NeverType)
			for range 2 {
				if got, err := p.Eval(nil, nil); err != nil || got != int64(3) {
					t.Fatal(got, err)
				}
				p = reloadProgram(t, c, p, types.NeverType, nil)
			}
			if canonical(t, tree) != before {
				t.Fatal("changed source call operands")
			}
		})
	}
}

func TestCallRequiresKnownIntrinsicName(t *testing.T) {
	c := plan.Compiler{Operations: code.Registry{}}
	for _, source := range []string{
		`$name(1, 2)`,
		`func($name: str) { $name(1, 2) }("Add")`,
	} {
		_, err := c.Compile(parse(t, source), types.NeverType, map[string]types.Type{"name": types.StrType})
		if err == nil || !strings.Contains(err.Error(), "compile-time str") {
			t.Fatal(source, err)
		}
	}
	for _, source := range []string{`1(2)`, `$name := ""; $name()`, `$name := "Add"; $name(_, 2)`} {
		if _, err := c.Compile(parse(t, source), types.NeverType, nil); err == nil {
			t.Fatal("accepted invalid callee or intrinsic arguments", source)
		}
	}
	// Runtime-produced names must not execute kernels during compilation.
	calls := 0
	registry, err := (code.Registry{}).WithIntrinsics(code.Intrinsic{Name: "test.name", Func: lang.FuncValue{
		Signature: types.Signature(nil, types.StrType),
		Apply: func(*lang.Run, any, []any) (any, error) {
			calls++
			return "Add", nil
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c.Operations = registry
	_, err = c.Compile(parse(t, `"test.name"()(1, 2)`), types.NeverType, nil)
	if err == nil || !strings.Contains(err.Error(), "compile-time str") || calls != 0 {
		t.Fatal(err, calls)
	}
}

func TestCallTypeArgumentsRemainValues(t *testing.T) {
	c := plan.Compiler{Operations: code.Registry{}}
	for _, tc := range []struct {
		source string
		want   types.Type
	}{
		{`func($t: type) { $t }(type<int>)`, types.IntType},
		{`$f := func($t: type) { $t }; $f(type<int>)`, types.IntType},
		{`"TypeOf"(type<type>, type<int>)`, types.TypeType},
	} {
		p := compilePlan(t, c, parse(t, tc.source), types.NeverType)
		p = reloadProgram(t, c, p, types.NeverType, nil)
		if got, err := p.Eval(nil, nil); err != nil || got != tc.want {
			t.Fatal(tc.source, got, err)
		}
	}
}

func TestNamedCallExecutesOnlyAtRuntime(t *testing.T) {
	calls := int64(0)
	registry, err := (code.Registry{}).WithIntrinsics(code.Intrinsic{Name: "test.next", Func: lang.FuncValue{
		Signature: types.Signature(nil, types.IntType),
		Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
			if len(args) != 0 {
				return nil, errors.New("result selector was passed to the kernel")
			}
			calls++
			return calls, nil
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	p := compilePlan(t, c, decode(t, `{"()":[{"str":"test.next"},{"type":"int"}]}`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if calls != 0 {
		t.Fatal("compilation executed the kernel", calls)
	}
	for want := int64(1); want <= 2; want++ {
		if got, err := p.Eval(nil, nil); err != nil || got != want || calls != want {
			t.Fatal(got, calls, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.EvalContext(ctx, nil, nil); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Fatal(err, calls)
	}
}

func TestNamedCallMatchesStaticTypes(t *testing.T) {
	left, right := types.Nominal("ID", types.IntType), types.Nominal("ID", types.IntType)
	first, second := types.OperatorOf("same"), types.OperatorOf("same")
	var entries []code.Intrinsic
	for i, typ := range []types.Type{left, right, first, second, types.TypeType, types.AnyType} {
		entries = append(entries, code.Intrinsic{Name: "test.type", Func: lang.FuncValue{
			Signature: types.Signature([]types.Type{typ}, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return int64(i), nil },
		}})
	}
	registry, err := (code.Registry{}).WithIntrinsics(entries...)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]types.Type{"left": left, "right": right, "first": first, "second": second}
	vars := types.Record{"left": int64(1), "right": int64(1), "first": lang.OperatorValue{Op: first}, "second": lang.OperatorValue{Op: second}}
	c := plan.Compiler{Operations: registry}
	for i, wire := range []string{
		`{"()":[{"str":"test.type"},{"$":"left"}]}`,
		`{"()":[{"str":"test.type"},{"$":"right"}]}`,
		`{"()":[{"str":"test.type"},{"$":"first"}]}`,
		`{"()":[{"str":"test.type"},{"$":"second"}]}`,
		`{"()":[{"str":"test.type"},{"type":"int"},{"type":"int"}]}`,
		`{"()":[{"str":"test.type"},{":":[1,"any"]}]}`,
	} {
		p, err := c.Compile(decode(t, wire), types.NeverType, names)
		if err != nil {
			t.Fatal(err)
		}
		p = reloadProgram(t, c, p, types.NeverType, names)
		if got, err := p.Eval(nil, vars); err != nil || got != int64(i) {
			t.Fatal(wire, got, err)
		}
	}
	if _, err := c.Compile(parse(t, `"test.type"(1)`), types.NeverType, nil); err == nil || !strings.Contains(err.Error(), "no intrinsic") {
		t.Fatal("matched an assignable type instead of an exact key", err)
	}
}

func TestNamedCallPreparesTheSelectedKernel(t *testing.T) {
	provider := codeObserver{offered: make(map[string]int), called: make(map[string]int)}
	c := plan.Compiler{Operations: code.Registry{}, Provider: provider}
	p := compilePlan(t, c, parse(t, `"Add"(1, 2)`), types.NeverType)
	if provider.offered["native"] != 1 || len(provider.offered) != 1 || len(provider.called) != 0 {
		t.Fatal(provider)
	}
	for range 2 {
		if got, err := p.Eval(nil, nil); err != nil || got != int64(3) {
			t.Fatal(got, err)
		}
	}
	if provider.offered["native"] != 1 || provider.called["native"] != 2 {
		t.Fatal(provider)
	}
}

func TestNamedCallResultUsesOrdinaryCallableViews(t *testing.T) {
	calls := 0
	registry, err := (code.Registry{}).WithIntrinsics(code.Intrinsic{Name: "test.make.add", Func: lang.FuncValue{
		Signature: types.Signature(nil, lang.OpAdd),
		Apply: func(*lang.Run, any, []any) (any, error) {
			calls++
			return lang.OperatorValue{Op: lang.OpAdd}, nil
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	p := compilePlan(t, c, parse(t, `("test.make.add"() : func<(int, int), int>)(1, 2)`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if calls != 0 {
		t.Fatal("compilation executed the kernel", calls)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) || calls != 1 {
		t.Fatal(got, err, calls)
	}
}

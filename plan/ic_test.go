package plan_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

func TestIcExecutesOnlyAtRuntime(t *testing.T) {
	calls := int64(0)
	registry, err := (exec.Registry{}).WithIntrinsics(exec.Intrinsic{Name: "test.next", Function: lang.FunctionValue{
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
	p := compilePlan(t, c, decode(t, `{"Ic":["test.next",{"@type":"Int"}]}`), types.NeverType)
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

func TestIcMatchesStaticTypes(t *testing.T) {
	left, right := types.Nominal("ID", types.IntType), types.Nominal("ID", types.IntType)
	first, second := types.OperatorOf("same"), types.OperatorOf("same")
	var entries []exec.Intrinsic
	for i, typ := range []types.Type{left, right, first, second, types.TypeType, types.AnyType} {
		entries = append(entries, exec.Intrinsic{Name: "test.type", Function: lang.FunctionValue{
			Signature: types.Signature([]types.Type{typ}, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return int64(i), nil },
		}})
	}
	registry, err := (exec.Registry{}).WithIntrinsics(entries...)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]types.Type{"left": left, "right": right, "first": first, "second": second}
	vars := types.Record{"left": int64(1), "right": int64(1), "first": lang.OperatorValue{Op: first}, "second": lang.OperatorValue{Op: second}}
	c := plan.Compiler{Operations: registry}
	for i, wire := range []string{
		`{"Ic":["test.type",{"$":"left"}]}`,
		`{"Ic":["test.type",{"$":"right"}]}`,
		`{"Ic":["test.type",{"$":"first"}]}`,
		`{"Ic":["test.type",{"$":"second"}]}`,
		`{"Ic":["test.type",{"@type":"Int"},{"@type":"Int"}]}`,
		`{"Ic":["test.type",{":":[1,"Any"]}]}`,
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
	if _, err := c.Compile(parse(t, `Ic("test.type", 1)`), types.NeverType, nil); err == nil || !strings.Contains(err.Error(), "no intrinsic") {
		t.Fatal("matched an assignable type instead of an exact key", err)
	}
}

func TestIcPreparesTheSelectedKernel(t *testing.T) {
	provider := codeObserver{offered: make(map[string]int), called: make(map[string]int)}
	c := plan.Compiler{Operations: exec.Registry{}, Provider: provider}
	p := compilePlan(t, c, parse(t, `Ic("Add", 1, 2)`), types.NeverType)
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

func TestIcResultUsesOrdinaryCallableViews(t *testing.T) {
	calls := 0
	registry, err := (exec.Registry{}).WithIntrinsics(exec.Intrinsic{Name: "test.make.add", Function: lang.FunctionValue{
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
	p := compilePlan(t, c, parse(t, `(Ic("test.make.add") : Function<(Int, Int), Int>)(1, 2)`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if calls != 0 {
		t.Fatal("compilation executed the kernel", calls)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) || calls != 1 {
		t.Fatal(got, err, calls)
	}
}

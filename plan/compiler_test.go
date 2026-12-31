package plan_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

type codeObserver struct {
	offered map[string]int
	called  map[string]int
}

func (p codeObserver) PlanCall(k *lang.Code) (lang.CallFunc, bool) {
	p.offered[k.Form]++
	return func(run *lang.Run, callee any, args []any) (any, error) {
		if err := k.Callable.Validate(callee); err != nil {
			return nil, err
		}
		p.called[k.Form]++
		return k.Invoke(run, callee, args...)
	}, true
}

func TestProviderPreparesEveryOperationShape(t *testing.T) {
	for _, tc := range []struct {
		source, form string
		schema       types.Type
		input, want  any
	}{
		{"-(1)", "-", types.NeverType, nil, int64(-1)},
		{"$.x", "field", types.RecordOf(map[string]types.Type{"x": types.IntType}), types.Record{"x": int64(2)}, int64(2)},
		{"$[true]", "[]", types.ArrayOf(types.IntType), types.Array{int64(1), int64(2)}, types.Array{int64(1), int64(2)}},
		{"$.($ + 1)", ".()", types.ArrayOf(types.IntType), types.Array{int64(1), int64(2)}, types.Array{int64(2), int64(3)}},
		{"$ and true", "and", types.BoolType, true, true},
	} {
		t.Run(tc.form, func(t *testing.T) {
			provider := codeObserver{offered: make(map[string]int), called: make(map[string]int)}
			p, err := (plan.Compiler{Operations: exec.Registry{}, CallProvider: provider}).Compile(parse(t, tc.source), tc.schema, nil)
			if err != nil {
				t.Fatal(err)
			}
			if provider.offered[tc.form] != 1 {
				t.Fatalf("provider offers = %v", provider.offered)
			}
			got, err := p.Eval(tc.input, nil)
			if err != nil || !reflect.DeepEqual(got, tc.want) || provider.called[tc.form] != 1 {
				t.Fatal(got, err, provider.called)
			}
		})
	}
}

type contractRegistry struct{ exec.Registry }

func (contractRegistry) NewChecker() lang.Checker { return contractChecker{} }

// Embedding the interface makes unused services explicit in this test.
// Resolving and evaluating this program needs only the methods below.
type contractChecker struct{ lang.Checker }

func (contractChecker) Resolve(target types.Type, args ...types.Type) (*lang.Code, error) {
	if target != lang.OpAdd || len(args) != 2 {
		return nil, fmt.Errorf("unsupported test signature %s %v", target, args)
	}
	op := lang.OpAdd
	left, right := args[0], args[1]
	return &lang.Code{Op: op, Callable: op, Args: []types.Type{left, right}, Form: "contract.add",
		Kernel:   lang.Kernel{Name: "Add"},
		Overload: lang.Overload{Left: left, Right: right, Result: types.IntType, Eval: func(_ *lang.Run, x, y any) (any, error) { return x.(int64) + y.(int64), nil }},
		Metrics:  lang.Metrics{Work: 1},
	}, nil
}
func (contractChecker) Candidates(k *lang.Code) []*lang.Code      { return []*lang.Code{k} }
func (contractChecker) Fusion(string, ...*lang.Code) *lang.Fusion { return nil }

func TestCompilerWithIndependentBackend(t *testing.T) {
	tree, err := expr.Parse("1+2")
	if err != nil {
		t.Fatal(err)
	}
	program, err := plan.Compile(tree, types.NeverType, nil, contractRegistry{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := program.Eval(nil, nil)
	if err != nil || got != int64(3) || program.Root().Code().Form != "contract.add" {
		t.Fatal(got, err)
	}
}

func TestCompilerRequiresOperationRegistry(t *testing.T) {
	tree, err := expr.Parse("1+2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (plan.Compiler{}).Compile(tree, types.NeverType, nil); err == nil || !strings.Contains(err.Error(), "operation registry is required") {
		t.Fatal(err)
	}
}

func TestCompilerAcceptsStructurallyEmittedCall(t *testing.T) {
	rule := plan.Rule[expr.Expr]{Name: "custom.add", Pattern: plan.Pattern{Op: lang.OpAdd},
		Kernel: func(m plan.Match[expr.Expr]) (lang.Kernel, error) {
			return m.Covered[0].Code().Kernel, nil
		},
		Emit: func(m plan.Match[expr.Expr], code *lang.Code, children []expr.Expr) expr.Expr {
			callee := &expr.OperatorRef{Op: code.Op}
			callee.SetType(code.Callable)
			out := &expr.Call{Callee: callee, Args: children}
			out.SetType(m.Covered[0].Type())
			out.SetOrigin(m.Covered[0].Origin())
			out.SetOriginal(m.Covered[0].Original())
			out.SetCode(code)
			return out
		},
	}
	p, err := (plan.Compiler{Operations: exec.Registry{}, Rewrites: []plan.Rule[expr.Expr]{rule}}).Compile(parse(t, "1 + 2"), types.NeverType, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Eval(nil, nil)
	if err != nil || got != int64(3) || p.Root().Code().Form != rule.Name {
		t.Fatal(got, err)
	}
}

package plan_test

import (
	"errors"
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

func (p codeObserver) Prepare(e lang.Expr, local lang.FunctionValue) (lang.FunctionValue, bool, error) {
	form := selectedForm(e.(expr.Expr))
	p.offered[form]++
	fn := local
	fn.Apply = func(run *lang.Run, _ any, args []any) (any, error) {
		p.called[form]++
		return local.Apply(run, local, args)
	}
	return fn, true, nil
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
			p, err := (plan.Compiler{Operations: exec.Registry{}, Provider: provider}).Compile(parse(t, tc.source), tc.schema, nil)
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

func (contractRegistry) NewChecker(resolver types.Resolver) lang.Checker {
	return contractChecker{Checker: exec.Registry{}.NewChecker(resolver), resolver: resolver}
}

type contractChecker struct {
	lang.Checker
	resolver types.Resolver
}

func (c contractChecker) Resolve(target types.Type, args ...types.Type) (*lang.Implementation, error) {
	if target != lang.OpAdd || len(args) != 2 {
		return c.Checker.Resolve(target, args...)
	}
	sig := types.Signature(append([]types.Type{target}, args...), types.IntType)
	typ := func(t types.Type) expr.TypeExpr {
		v, err := expr.DescribeType(t, c.resolver, "")
		if err != nil {
			panic(err)
		}
		return v
	}
	body := &expr.IntrinsicCall{Name: "Add", Result: typ(types.IntType), Args: []expr.Expr{&expr.Ref{Name: "left"}, &expr.Ref{Name: "right"}}}
	fn := &expr.Function{Params: []expr.Parameter{{Name: "op", Type: typ(target)}, {Name: "left", Type: typ(args[0])}, {Name: "right", Type: typ(args[1])}}, Body: body}
	fn.SetType(sig)
	return &lang.Implementation{Expr: fn, Form: "contract.add", Metrics: lang.Metrics{Work: 1}}, nil
}
func (contractChecker) Candidates(i *lang.Implementation) ([]*lang.Implementation, error) {
	return []*lang.Implementation{i}, nil
}
func (contractChecker) Fusion(string, string, ...*lang.Implementation) *lang.Implementation {
	return nil
}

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
	if err != nil || got != int64(3) || !hasIntrinsic(program.Root(), "Add") {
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
		Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
			return namedImplementation("Add", m)
		},
		Emit: func(m plan.Match[expr.Expr], code *lang.Implementation, children []expr.Expr) expr.Expr {
			callee := &expr.OperatorRef{Op: code.Callable().(*types.OperatorType)}
			callee.SetType(code.Callable())
			out := &expr.Call{Callee: callee, Args: children}
			out.SetType(m.Covered[0].Type())
			out.SetOrigin(m.Covered[0].Origin())
			out.SetOriginal(m.Covered[0].Original())
			return out
		},
	}
	p, err := (plan.Compiler{Operations: exec.Registry{}, Rewrites: []plan.Rule[expr.Expr]{rule}}).Compile(parse(t, "1 + 2"), types.NeverType, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Eval(nil, nil)
	if err != nil || got != int64(3) || !hasIntrinsic(p.Root(), "Add") {
		t.Fatal(got, err)
	}
}

type expressionProvider func(lang.Expr, lang.FunctionValue) (lang.FunctionValue, bool, error)

func (p expressionProvider) Prepare(e lang.Expr, local lang.FunctionValue) (lang.FunctionValue, bool, error) {
	return p(e, local)
}

func TestExpressionProviderPreservesSignature(t *testing.T) {
	failure := errors.New("provider failed during preparation")
	for _, tc := range []struct {
		name     string
		provider expressionProvider
		want     error
	}{
		{"missing implementation", func(_ lang.Expr, local lang.FunctionValue) (lang.FunctionValue, bool, error) {
			local.Apply = nil
			return local, true, nil
		}, nil},
		{"changed signature", func(_ lang.Expr, local lang.FunctionValue) (lang.FunctionValue, bool, error) {
			local.Signature = types.Signature(nil, types.StringType)
			return local, true, nil
		}, nil},
		{"provider error", func(lang.Expr, lang.FunctionValue) (lang.FunctionValue, bool, error) {
			return lang.FunctionValue{}, false, failure
		}, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := (plan.Compiler{Operations: exec.Registry{}, Provider: tc.provider}).Compile(parse(t, `Ic("Add",1,2)`), types.NeverType, nil)
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}

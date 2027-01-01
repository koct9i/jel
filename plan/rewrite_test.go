package plan_test

import (
	"context"
	"errors"
	"math"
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

func compilePlan(t *testing.T, c plan.Compiler, tree *expr.Tree, input types.Type) *plan.Program {
	t.Helper()
	p, err := c.Compile(tree, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRewriteFusion(t *testing.T) {
	tree := parse(t, "($ * 2) > 3")
	source := tree.Root().(*expr.Binary)
	input := source.Left.(*expr.Binary).Left
	wire := canonical(t, tree)
	p := compilePlan(t, plan.Compiler{Operations: code.Registry{}}, tree, types.ListOf(types.IntType))
	plan, ok := p.Root().(*expr.Call)
	if !ok {
		t.Fatalf("expected fused call, got %T", p.Root())
	}
	if selectedForm(plan) != "list.compare" || !hasIntrinsic(plan, "Gt") || !hasIntrinsic(plan, "Mul") || len(plan.Args) != 4 {
		t.Fatal("missing fused expression")
	}
	if !plan.Type().Equal(types.ListOf(types.BoolType)) || plan.Origin() != source.Origin() ||
		plan.Original() != source || plan.Args[1].Original() != input || plan.Args[3].Original() != source.Right {
		t.Fatal("lost source or result type")
	}
	if p.Metrics() != plan.Metrics() || p.Metrics().Traversals != 1 || p.Metrics().Allocations != 1 {
		t.Fatal(p.Metrics())
	}
	if source.Type() != types.UnresolvedType || source.Original() != nil || canonical(t, tree) != wire {
		t.Fatal("changed syntax")
	}
	// Editing either the inspection tree or the source cannot modify a program.
	plan.Args[0] = &expr.Null{}
	source.Right.(*expr.Int).N = 99
	got, err := p.Eval(types.List{int64(1), int64(2)}, nil)
	if err != nil || !reflect.DeepEqual(got, types.List{false, true}) {
		t.Fatal(got, err)
	}
	if data := p.SourceJSON(); canonical(t, decode(t, string(data))) != wire {
		t.Fatal(string(data))
	}
}

func preferUnfused(c plan.Candidate[expr.Expr]) plan.Cost {
	if c.Form == "list.compare" {
		c.Local.Traversals = 3
	}
	return c.Local
}

func TestRewriteStoredList(t *testing.T) {
	schema := types.ListOf(types.IntType)
	for _, source := range []string{"($ * 2) > 3", "(>)((*)($,2),3)"} {
		tree := parse(t, source)
		fused := compilePlan(t, plan.Compiler{Operations: code.Registry{}}, tree, schema)
		regular := compilePlan(t, plan.Compiler{Estimate: preferUnfused, Operations: code.Registry{}}, tree, schema)
		if fused.Metrics().Traversals != 1 || regular.Metrics().Traversals != 2 {
			t.Fatal(fused.Metrics(), regular.Metrics())
		}
		for _, values := range [][]int64{nil, {1, 3}, {1, math.MaxInt64, 2}} {
			var previous string
			for _, p := range []*plan.Program{regular, fused} {
				reads := 0
				src, err := generated.NewList(schema, len(values), func(_ context.Context, i int) (int64, error) { reads++; return values[i], nil })
				if err != nil {
					t.Fatal(err)
				}
				got, err := p.Eval(src, nil)
				if len(values) == 3 {
					if err == nil || !strings.Contains(err.Error(), "list index 1") || reads != 2 {
						t.Fatal(got, err, reads)
					}
					if previous != "" && err.Error() != previous {
						t.Fatal(previous, err)
					}
					previous = err.Error()
					continue
				}
				if err != nil || reads != len(values) {
					t.Fatal(got, err, reads)
				}
				out := got.(store.List[any])
				if !out.Type().Equal(fused.Type()) {
					t.Fatal(out.Type())
				}
				for i, v := range values {
					if x, err := out.At(t.Context(), i); err != nil || x != (v*2 > 3) {
						t.Fatal(x, err)
					}
				}
			}
		}
	}
}

func TestRewriteSafety(t *testing.T) {
	schema := types.ListOf(types.IntType)
	// The outer division can fail before an earlier pass would reach its error.
	p := compilePlan(t, plan.Compiler{Operations: code.Registry{}}, parse(t, "($ * 2) / 0"), schema)
	if p.Metrics().Traversals != 2 {
		t.Fatal(p.Metrics())
	}
	if _, err := p.Eval(types.List{int64(1), int64(math.MaxInt64)}, nil); err == nil || !strings.Contains(err.Error(), "overflows") {
		t.Fatal(err)
	}
	tree := parse(t, "($ * 2) > $threshold")
	p, err := plan.Compile(tree, schema, map[string]types.Type{"threshold": types.IntType}, code.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	read := false
	threshold, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { read = true; return 0, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Eval(types.List{int64(math.MaxInt64)}, types.Record{"threshold": threshold}); err == nil || read {
		t.Fatal(read, err)
	}
	p = compilePlan(t, plan.Compiler{Operations: code.Registry{}}, parse(t, "($ + 0) > 9007199254740992.0"), schema)
	if v, err := p.Eval(types.List{int64(9007199254740993)}, nil); err != nil || !reflect.DeepEqual(v, types.List{true}) {
		t.Fatal(v, err)
	}
}

func TestRewriteLocalChoice(t *testing.T) {
	tree := parse(t, `[reduce([1,2],(+)), reduce([1,2,3],(+)), map([1.5],(*)(_,2))]`)
	c := plan.Compiler{Estimate: func(candidate plan.Candidate[expr.Expr]) plan.Cost {
		n, ok := candidate.Expr.(*expr.Call)
		if ok {
			switch candidate.Form {
			case "ScaleList":
				candidate.Local.Traversals = 2
			case "SumInt":
				if len(n.Args[0].(*expr.ListExpr).Items) == 2 {
					candidate.Local.Traversals = 2
				}
			}
		}
		return candidate.Local
	}, Operations: code.Registry{}}
	p := compilePlan(t, c, tree, nil)
	for i, n := range p.Root().(*expr.ListExpr).Items {
		if got := selectedForm(n); got != []string{"Reduce", "SumInt", "MapEach"}[i] {
			t.Fatal(i, got)
		}
	}
	if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, types.List{int64(3), int64(6), types.List{3.0}}) {
		t.Fatal(got, err)
	}
}

func TestRewriteTreeCover(t *testing.T) {
	// The inner multiplication has a cheap implementation of its own. A
	// larger cover still matches the checked tree and pays only for leaves.
	x := lang.Var("X")
	leaf := plan.Pattern{Type: x}
	mul := plan.Pattern{Op: lang.OpMul, Form: "native", Type: x, Args: []plan.Pattern{leaf, leaf}}
	fused := plan.Pattern{Op: lang.OpAdd, Type: x, Args: []plan.Pattern{mul, leaf}}
	calls := 0
	checker := (code.Registry{}).Checker()
	add, err := checker.Resolve(lang.OpAdd, types.IntType, types.IntType)
	if err != nil {
		t.Fatal(err)
	}
	multiply, err := checker.Resolve(lang.OpMul, types.IntType, types.IntType)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := (code.Registry{}).WithIntrinsics(
		lang.Intrinsic{Name: "test.A.v1", Func: lang.FuncValue{Signature: types.Signature([]types.Type{types.IntType, types.IntType, types.IntType}, types.IntType), Apply: func(run *lang.Run, _ any, args []any) (any, error) {
			calls++
			v, err := multiply.Invoke(run, lang.OperatorValue{Op: lang.OpMul}, args[0], args[1])
			if err != nil {
				return nil, err
			}
			return add.Invoke(run, lang.OperatorValue{Op: lang.OpAdd}, v, args[2])
		}}},
		lang.Intrinsic{Name: "test.B.v1", Func: lang.FuncValue{Signature: types.Signature([]types.Type{types.IntType, types.IntType, types.IntType}, types.IntType), Apply: func(run *lang.Run, _ any, args []any) (any, error) {
			calls++
			v, err := multiply.Invoke(run, lang.OperatorValue{Op: lang.OpMul}, args[0], args[1])
			if err != nil {
				return nil, err
			}
			return add.Invoke(run, lang.OperatorValue{Op: lang.OpAdd}, v, args[2])
		}}},
		lang.Intrinsic{Name: "test.times.v1", Func: multiply.View(lang.OperatorValue{Op: lang.OpMul}, types.Signature(multiply.Args, multiply.Result))},
	)
	if err != nil {
		t.Fatal(err)
	}
	selectKernel := func(name string) func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
		return func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
			if m.Bindings["X"] != types.IntType || len(m.Inputs) != 3 {
				t.Fatal(m)
			}
			return namedImplementation(name, m)
		}
	}
	cheap := plan.Rule[expr.Expr]{Name: "times", Pattern: mul, Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
		return namedImplementation("test.times.v1", m)
	}}
	a := plan.Rule[expr.Expr]{Name: "A", Pattern: fused, Select: selectKernel("test.A.v1")}
	b := plan.Rule[expr.Expr]{Name: "B", Pattern: fused, Select: selectKernel("test.B.v1")}
	for index, rules := range [][]plan.Rule[expr.Expr]{{a, b, cheap}, {cheap, b, a}} {
		seen := []string{}
		c := plan.Compiler{Rewrites: rules, Provider: callPlanner(func(e expr.Expr, local lang.FuncValue) (lang.CallFunc, bool) {
			form := selectedForm(e)
			seen = append(seen, form)
			return nil, false
		}), Operations: registry}
		p := compilePlan(t, c, parse(t, "[($ * 2) + 3, $ * 2, ($ * 2) + 3.5]"), types.IntType)
		if !reflect.DeepEqual(seen, []string{[]string{"test.A.v1", "test.B.v1"}[index], "test.times.v1", "native", "test.times.v1"}) {
			t.Fatal(seen)
		}
		items := p.Root().(*expr.ListExpr).Items
		if items[0].Metrics().Work != 3 || selectedForm(items[2]) != "native" {
			t.Fatal(items[0].Metrics())
		}
		if got, err := p.Eval(int64(4), nil); err != nil || !reflect.DeepEqual(got, types.List{int64(11), int64(8), 11.5}) {
			t.Fatal(got, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestRewriteErrorsAndBoundaries(t *testing.T) {
	fail := errors.New("build failed")
	rule := plan.Rule[expr.Expr]{Name: "custom", Pattern: plan.Pattern{Op: lang.OpAdd}, Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) { return nil, fail }}
	for _, rules := range [][]plan.Rule[expr.Expr]{{rule, rule}, {{Name: "invalid", Select: rule.Select, Pattern: plan.Pattern{Type: lang.Var("")}}}} {
		if _, err := (plan.Compiler{Rewrites: rules, Operations: code.Registry{}}).Compile(parse(t, "1"), nil, nil); err == nil {
			t.Fatal(rules)
		}
	}
	c := plan.Compiler{Rewrites: []plan.Rule[expr.Expr]{rule}, Operations: code.Registry{}}
	if _, err := c.Compile(parse(t, "1 + 2"), nil, nil); !errors.Is(err, fail) || !strings.Contains(err.Error(), "1:3") {
		t.Fatal(err)
	}
	rule.Pattern = plan.Pattern{Args: []plan.Pattern{{Args: []plan.Pattern{{}, {}}}, {}}}
	c.Rewrites = []plan.Rule[expr.Expr]{rule}
	// A rule cannot absorb a logical expression or a dynamic callee.
	for _, source := range []string{`$flag:=false; ($flag and (0==1/0)) == false`, `$f:=func($a,$b){$a+$b}; $f(1,2)+3`} {
		p := compilePlan(t, c, parse(t, source), nil)
		if _, err := p.Eval(nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRewritePartialIdentity(t *testing.T) {
	x := lang.Var("X")
	matched := 0
	boundCode, err := (code.Registry{}).Checker().Resolve(types.PartialOf(lang.OpAdd, types.BlankType, types.IntType), types.IntType)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := (code.Registry{}).WithIntrinsics(lang.Intrinsic{Name: "test.partial.v1", Func: boundCode.Func()})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Rewrites: []plan.Rule[expr.Expr]{
		{Name: "add", Pattern: plan.Pattern{Op: lang.OpAdd}, Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
			t.Fatal("a partial is a distinct callable")
			return nil, nil
		}},
		{Name: "addPartial", Pattern: plan.Pattern{
			Callable: lang.Partial(lang.OperatorPattern(lang.OpAdd), lang.Blank(), x),
			Type:     x, Args: []plan.Pattern{{Type: x}},
		}, Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
			matched++
			if m.Bindings["X"] != types.IntType {
				t.Fatal(m.Bindings)
			}
			return namedImplementation("test.partial.v1", m)
		}},
	}, Operations: registry}
	p := compilePlan(t, c, parse(t, "[(+)(_,2)(4), (+)(_,2)(4.5)]"), nil)
	if v, err := p.Eval(nil, nil); err != nil || matched != 1 || !reflect.DeepEqual(v, types.List{int64(6), 6.5}) {
		t.Fatal(v, matched, err)
	}
}

func TestRewriteInsideScopes(t *testing.T) {
	tree := parse(t, `$f := func($a: list<int>){($a * 2) > 3}; [[1, 2], [3]].($f($))`)
	p := compilePlan(t, plan.Compiler{Operations: code.Registry{}}, tree, nil)
	source := tree.Root().(*expr.Block).Bindings[0].Value.(*expr.Func)
	fn := p.Root().(*expr.Block).Bindings[0].Value.(*expr.Func)
	if fn.Original() != source || fn.Body.Original() != source.Body || fn.Params[0].Type.Original() != source.Params[0].Type ||
		selectedForm(fn.Body) != "list.compare" {
		t.Fatal("missing rewrite or original in function")
	}
	fn.Params[0].Type.(*expr.TypeApply).Args[0] = nil
	if p.Root().(*expr.Block).Bindings[0].Value.(*expr.Func).Params[0].Type.(*expr.TypeApply).Args[0] == nil {
		t.Fatal("inspection tree shares mutable type syntax")
	}
	if v, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(v, types.List{types.List{false, true}, types.List{true}}) {
		t.Fatal(v, err)
	}
}

package plan_test

import (
	"context"
	"fmt"
	"math"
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

const nestedMaps = "$map($map($x, (*)(_, $a)), (+)(_, $b))"

func planMaps(t testing.TB, compiler plan.Compiler) *plan.Program {
	if compiler.Operations == nil {
		compiler.Operations = exec.Registry{}
	}
	t.Helper()
	tree, err := expr.Parse(nestedMaps)
	if err != nil {
		t.Fatal(err)
	}
	p, err := compiler.Compile(tree, types.NeverType, map[string]expr.Type{
		"x": types.ArrayOf(types.FloatType), "a": types.IntType, "b": types.IntType,
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func separateMaps(c plan.Candidate[expr.Expr]) plan.Cost {
	if c.Form == "ScaleShift" {
		c.Local.Traversals = 3
	}
	return c.Local
}

func TestScaleShift(t *testing.T) {
	fused := planMaps(t, plan.Compiler{Operations: exec.Registry{}})
	plain := planMaps(t, plan.Compiler{Estimate: separateMaps, Operations: exec.Registry{}})
	root := fused.Root().(*expr.Guard).Then.(*expr.Call)
	if selectedForm(root) != "ScaleShift" || len(root.Args) != 4 || root.Args[2].Original() != root.Original().(*expr.Call).Args[0].(*expr.Call).Args[1] {
		t.Fatal(root)
	}
	if selectedForm(plain.Root()) != "ShiftArray" || selectedForm(plain.Root().(*expr.Call).Args[1]) != "ScaleArray" {
		t.Fatal(plain.Root())
	}
	for _, pair := range [][2]int64{{2, 1}, {-4, 7}, {3, -1}} {
		args := expr.Record{"x": expr.Array{1.5, 3.5, 1.0 / 3}, "a": pair[0], "b": pair[1]}
		want, err := plain.Eval(nil, args)
		got, err2 := fused.Eval(nil, args)
		if err != nil || err2 != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, want, err, err2)
		}
		if pair[0] == 3 && got.(expr.Array)[2] != 0.0 {
			t.Fatal("lost the multiplication rounding point")
		}
	}
	// A generated offset cannot move ahead of a failing source traversal.
	var previous string
	for _, p := range []*plan.Program{plain, fused} {
		var reads []string
		src, err := generated.NewArray(types.ArrayOf(types.FloatType), 3, func(_ context.Context, i int) (float64, error) {
			reads = append(reads, fmt.Sprint(i))
			return []float64{1, math.MaxFloat64, 2}[i], nil
		})
		if err != nil {
			t.Fatal(err)
		}
		b, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) {
			reads = append(reads, "offset")
			return 1, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		args := expr.Record{"x": src, "a": int64(2), "b": b}
		for _, offset := range []any{b, int64(1)} {
			reads = nil
			args["b"] = offset
			_, err = p.Eval(nil, args)
			if err == nil || !strings.Contains(err.Error(), "array index 1") || previous != "" && err.Error() != previous || !reflect.DeepEqual(reads, []string{"0", "1"}) {
				t.Fatal(err, previous, reads)
			}
			previous = err.Error()
		}
		reads = nil
		args["a"], args["b"] = int64(1), b
		v, err := p.Eval(nil, args)
		if err != nil || !reflect.DeepEqual(reads, []string{"0", "1", "2", "offset"}) || !v.(store.Array[any]).Type().Equal(fused.Type()) {
			t.Fatal(v, err, reads)
		}
	}
}

func TestScaleShiftBoundaries(t *testing.T) {
	for _, source := range []string{
		"$map($map([1.5], (*)(2,_)), (+)(_,1))",
		"$map($map([1.5], (*)(_,2)), (+)(1,_))",
		"$map($map([1.5], (*)(_,2)), (+)(_,1+1))",
		"$map:=function($xs:array<float>,$op:any){$xs}; $map($map([1.5],(*)(_,2)),(+)(_,1))",
	} {
		p := compilePlan(t, plan.Compiler{Operations: exec.Registry{}}, parse(t, source), types.NeverType)
		if err := expr.Walk(p.Root(), func(e expr.Expr) error {
			if _, ok := e.(*expr.Call); ok && selectedForm(e) == "ScaleShift" {
				t.Fatal(source)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	p := compilePlan(t, plan.Compiler{Operations: exec.Registry{}}, parse(t, "$map($map([1,9223372036854775807], (*)(_,2)), (+)(_,9223372036854775807))"), types.NeverType)
	if _, err := p.Eval(nil, nil); err == nil || !strings.Contains(err.Error(), "array index 1") || p.Metrics().Traversals != 2 {
		t.Fatal(err)
	}
	p = compilePlan(t, plan.Compiler{Operations: exec.Registry{}}, parse(t, "$mul:=(*)(_,2); $add:=(+)(_,1); $map($map([1.5],$mul),$add)"), types.NeverType)
	if v, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(v, expr.Array{4.0}) || selectedForm(p.Root().(*expr.Block).Result) != "ScaleShift" {
		t.Fatal(v, err)
	}
}

func TestPlanningTimeAndTrace(t *testing.T) {
	// Illustrative coefficients from section 6 are confined to this test.
	curve := func(c plan.Candidate[expr.Expr]) plan.Cost {
		cost := c.Local
		n := c.Stats.Items.Value
		switch c.Form {
		case "MapEach":
			cost.RunNS = plan.Estimate{Value: 100 + 4*n, Source: plan.Heuristic}
		case "ScaleArray", "ShiftArray":
			cost.RunNS = plan.Estimate{Value: 50 + 2*n, Source: plan.Heuristic}
		case "ScaleShift":
			cost.SetupNS = plan.Estimate{Value: 600, Source: plan.Heuristic}
			cost.RunNS = plan.Estimate{Value: 100 + 2*n, Source: plan.Heuristic}
		}
		return cost
	}
	for _, tc := range []struct {
		n    float64
		runs uint64
		fuse bool
	}{
		{128, 1, false}, {300, 1, false}, {301, 1, true}, {1024, 1, true}, {128, 10, true},
	} {
		var trace plan.Decision
		c := plan.Compiler{Planning: plan.Snapshot{ExpectedRuns: tc.runs, Inputs: map[string]plan.Stats{
			"x": {Items: plan.Estimate{Value: tc.n, Source: plan.Provider}},
		}}, Estimate: curve, Trace: func(d plan.Decision) {
			if d.Form == "ScaleShift" {
				trace = d
			}
		}, Operations: exec.Registry{}}
		p := planMaps(t, c)
		if trace.Selected != tc.fuse || (selectedForm(p.Root()) == "ScaleShift") != tc.fuse || trace.Stats.Items.Source != plan.Provider ||
			trace.Total.Calls.Value != 1 || trace.Previous.Calls.Value != 2 || trace.Total.ElementOps.Value != 2*tc.n || trace.Previous.ElementOps.Value != 2*tc.n ||
			trace.Total.AllocBytes.Value != 8*tc.n || trace.Previous.AllocBytes.Value != 16*tc.n ||
			trace.Previous.TimePerRun(tc.runs).Value != 100+4*tc.n || trace.Total.TimePerRun(tc.runs).Value != 100+2*tc.n+600/float64(tc.runs) {
			t.Fatal(tc, trace)
		}
	}
}

func TestPlanningUnknownAndEmpty(t *testing.T) {
	var counts []plan.Estimate
	c := plan.Compiler{Trace: func(d plan.Decision) {
		if d.Form == "ScaleArray" {
			counts = append(counts, d.Stats.Items)
		}
	}, Operations: exec.Registry{}}
	compilePlan(t, c, parse(t, "[$map([] : array<float>, (*)(_,2)), $map($, (*)(_,2))]"), types.ArrayOf(types.FloatType))
	if len(counts) != 2 || !counts[0].Known() || counts[0].Value != 0 || counts[1].Known() {
		t.Fatal(counts)
	}
}

func TestSimplifyAndEmit(t *testing.T) {
	rule := plan.Rule[expr.Expr]{Name: "expensive", Pattern: plan.Pattern{Op: lang.OpDiv}, Metrics: exec.Metrics{Work: 100}, Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
		t.Fatal("prepared a losing candidate")
		return nil, nil
	}}
	tree := parse(t, "[false and (1/0=0), true or (1/0=0), 4/2]")
	p := compilePlan(t, plan.Compiler{Rewrites: []plan.Rule[expr.Expr]{rule}, Operations: exec.Registry{}}, tree, types.NeverType)
	nodes := p.Root().(*expr.ArrayExpr).Items
	for i := 0; i < 2; i++ {
		if b, ok := nodes[i].(*expr.Boolean); !ok || b.Original() != tree.Root().(*expr.ArrayExpr).Items[i] {
			t.Fatal(nodes[i])
		}
	}
	if v, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(v, expr.Array{false, true, int64(2)}) {
		t.Fatal(v, err)
	}
}

func BenchmarkScaleShift(b *testing.B) {
	for _, n := range []int{0, 128, 1024, 16384} {
		x := make(expr.Array, n)
		for i := range x {
			x[i] = float64(i)
		}
		args := expr.Record{"x": x, "a": int64(2), "b": int64(1)}
		for _, c := range []plan.Compiler{{}, {Estimate: separateMaps}} {
			p := planMaps(b, c)
			b.Run(fmt.Sprintf("%s/%d", selectedForm(p.Root()), n), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := p.Eval(nil, args); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestPlanningInvocationCounts(t *testing.T) {
	var counts []plan.Estimate
	c := plan.Compiler{
		Planning: plan.Snapshot{Inputs: map[string]plan.Stats{
			"":       {Items: plan.Estimate{Value: 100000, Source: plan.Observed}},
			"active": {TrueRatio: plan.Estimate{Value: 0.2, Source: plan.Heuristic}},
		}},
		Estimate: func(candidate plan.Candidate[expr.Expr]) plan.Cost {
			if candidate.Form == "native" {
				counts = append(counts, candidate.Invocations)
			}
			return candidate.Local
		}, Operations: exec.Registry{},
	}
	tree := parse(t, "[$[$active].($+1), $[false].($+1), $[true].($+1)]")
	_, err := c.Compile(tree, types.ArrayOf(types.IntType), map[string]expr.Type{"active": types.BoolType})
	want := []plan.Estimate{{Value: 20000, Source: plan.Heuristic}, {Source: plan.Exact}, {Value: 100000, Source: plan.Observed}}
	if err != nil || !reflect.DeepEqual(counts, want) {
		t.Fatal(counts, err)
	}
}

func TestPlanningIncompleteTiming(t *testing.T) {
	c := plan.Compiler{Estimate: func(candidate plan.Candidate[expr.Expr]) plan.Cost {
		cost := candidate.Local
		if candidate.Form == "MapEach" {
			cost.RunNS = plan.Estimate{Value: 1, Source: plan.Observed}
		}
		return cost
	}, Operations: exec.Registry{}}
	p := planMaps(t, c)
	if selectedForm(p.Root()) != "MapEach" || p.Cost().RunNS.Value != 2 || p.Cost().Metrics != p.Metrics() {
		t.Fatal(p.Cost())
	}
}

func TestGuardPreservesPlannedInputs(t *testing.T) {
	executions := 0
	c := plan.Compiler{Provider: callPlanner(func(e expr.Expr, local lang.FunctionValue) (exec.CallFunc, bool) {
		form := selectedForm(e)
		if form != "array.left" {
			return nil, false
		}
		return func(run *exec.Run, callee any, args []any) (any, error) {
			executions++
			return local.Apply(run, local, args)
		}, true
	}), Operations: exec.Registry{}}
	tree := parse(t, "$map($map($ + 1, (*)(_,2)), (+)(_, $b))")
	p, err := c.Compile(tree, types.ArrayOf(types.FloatType), map[string]expr.Type{"b": types.IntType})
	if err != nil {
		t.Fatal(err)
	}
	offset, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { return 1, nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []any{int64(1), offset} {
		v, err := p.Eval(expr.Array{1.5}, expr.Record{"b": b})
		if err != nil || !reflect.DeepEqual(v, expr.Array{6.0}) {
			t.Fatal(v, err)
		}
	}
	if executions != 2 {
		t.Fatal(executions)
	}
}

func TestScaleShiftRequiresStandardArithmetic(t *testing.T) {
	ops := exec.Builtins()
	add := ops[exec.OpAdd]
	for i, o := range add.Overloads {
		if o.Left == types.FloatType && o.Right == types.IntType {
			add.Overloads[i] = exec.Binary(types.FloatNative, types.IntNative, types.FloatNative, func(float64, int64) float64 { return 42 })
		}
	}
	reg, err := exec.NewRegistry(ops)
	if err != nil {
		t.Fatal(err)
	}
	p := planMaps(t, plan.Compiler{Operations: reg})
	if selectedForm(p.Root()) != "ShiftArray" {
		t.Fatal(selectedForm(p.Root()))
	}
	v, err := p.Eval(nil, expr.Record{"x": expr.Array{1.5}, "a": int64(2), "b": int64(1)})
	if err != nil || !reflect.DeepEqual(v, expr.Array{42.0}) {
		t.Fatal(v, err)
	}
}

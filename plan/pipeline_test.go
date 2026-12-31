package plan_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func TestPipelineExecutionAndReload(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`(1,2) ~> "Add"`, int64(3)},
		{`$name := "Add"; (1,2) ~> $name ~> Int`, int64(3)},
		{`(1,2) ~> "Add" ~> Int`, int64(3)},
		{`(1,2) ~> "Add" ~> Number`, int64(3)},
		{`$args := (1,2); $args ~> "Add" ~> Number`, int64(3)},
		{`$args := (1,2); $args ~> "Add" ~> Int`, int64(3)},
		{`$__jel_pipe_0 := 4; $args := (1,2); ($args ~> "Add") + $__jel_pipe_0`, int64(7)},
		{`$args := function(){(1,2)}; $args() ~> "Add"`, int64(3)},
		{`((1,2) ~> "Add",4) ~> "Mul" ~> Int`, int64(12)},
		{`[1,2,3] ~> $reduce((+))`, int64(6)},
		{`[1,2,3] ~> $map((* )(_,2)) ~> $reduce((+))`, int64(12)},
		{`(function($x){$x} ~> Function<Int,Int>)(4)`, int64(4)},
		{`$identity := function($x){$x}; ($identity ~> Function<Int,Int>)(4)`, int64(4)},
		{`((+) ~> Function<(Int,Int),Int>)(1,2)`, int64(3)},
		{`1 ~> Number`, int64(1)},
		{`$value: Any := 4; $value ~> Int`, int64(4)},
		{`[1,2] ~> Array<Number>`, types.Array{int64(1), int64(2)}},
		{`$value: {a:Int,b:Any} := {a:1,b:2}; $value ~> {a:Number,b:Int}`, types.Record{"a": int64(1), "b": int64(2)}},
		{`(1,"s")`, types.Tuple{int64(1), "s"}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			c := plan.Compiler{Operations: exec.Registry{}}
			source := parse(t, tc.source)
			before := canonical(t, source)
			p := compilePlan(t, c, source, types.NeverType)
			if canonical(t, source) != before {
				t.Fatal("changed source")
			}
			for range 2 {
				if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatal(got, err)
				}
				p = reloadProgram(t, c, p, types.NeverType, nil)
			}
		})
	}
}

func TestPipelineResultTypeGuidesIntrinsicMatch(t *testing.T) {
	registry, err := (exec.Registry{}).WithIntrinsics(
		exec.Intrinsic{Name: "test.result", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{types.IntType}, types.IntType), Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil }}},
		exec.Intrinsic{Name: "test.result", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{types.IntType}, types.StringType), Apply: func(*lang.Run, any, []any) (any, error) { return "selected", nil }}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	if _, err := c.Compile(parse(t, `(1,) ~> "test.result"`), types.NeverType, nil); err == nil || !strings.Contains(err.Error(), "ambiguous intrinsic") {
		t.Fatal(err)
	}
	for _, source := range []string{`(1,) ~> "test.result" ~> String`, `$value: String := (1,) ~> "test.result"; $value`, `((1,) ~> "test.result") : String`} {
		p := compilePlan(t, c, parse(t, source), types.NeverType)
		p = reloadProgram(t, c, p, types.NeverType, nil)
		if got, err := p.Eval(nil, nil); err != nil || got != "selected" {
			t.Fatal(got, err)
		}
	}
	if _, err := c.Compile(parse(t, `(1,) ~> "test.result" ~> Bool`), types.NeverType, nil); err == nil {
		t.Fatal("accepted missing result signature")
	}
}

func TestPipelineTupleReadsOnceInOrder(t *testing.T) {
	var reads []string
	left, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { reads = append(reads, "left"); return 1, nil })
	if err != nil {
		t.Fatal(err)
	}
	right, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { reads = append(reads, "right"); return 2, nil })
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]types.Type{"left": types.IntType, "right": types.IntType, "pair": types.TupleOf(types.IntType, types.IntType)}
	for _, source := range []string{`($left,$right) ~> "Add" ~> Int`, `$pair ~> "Add" ~> Int`} {
		reads = nil
		c := plan.Compiler{Operations: exec.Registry{}}
		p, err := c.Compile(parse(t, source), types.NeverType, names)
		if err != nil {
			t.Fatal(err)
		}
		p = reloadProgram(t, c, p, types.NeverType, names)
		if len(reads) != 0 {
			t.Fatal("compile read an input", reads)
		}
		vars := types.Record{"left": left, "right": right, "pair": types.Tuple{left, right}}
		if got, err := p.Eval(nil, vars); err != nil || got != int64(3) || !reflect.DeepEqual(reads, []string{"left", "right"}) {
			t.Fatal(got, err, reads)
		}
		failure := errors.New("left failed")
		broken, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { return 0, failure })
		if err != nil {
			t.Fatal(err)
		}
		vars["left"], vars["pair"] = broken, types.Tuple{broken, right}
		reads = nil
		if _, err := p.Eval(nil, vars); !errors.Is(err, failure) || len(reads) != 0 {
			t.Fatal(err, reads)
		}
	}
}

func TestPipelineCastRejectsImpossibleTypes(t *testing.T) {
	for _, source := range []string{`1 ~> String`, `"1" ~> Int`, `1 ~> Float`, `[1,2] ~> "Add"`, `1 ~> "Add"`} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{}); err == nil {
			t.Fatal("accepted", source)
		}
	}
	p := compilePlan(t, plan.Compiler{Operations: exec.Registry{}}, parse(t, `$value: Any := "wrong"; $value ~> Int`), types.NeverType)
	if _, err := p.Eval(nil, nil); err == nil || !strings.Contains(err.Error(), "cast to Int") {
		t.Fatal(err)
	}
}

func TestPipelineTupleArityAndInference(t *testing.T) {
	callback := types.FunctionOf(types.IntType, types.IntType)
	registry, err := (exec.Registry{}).WithIntrinsics(
		exec.Intrinsic{Name: "test.arity", Function: lang.FunctionValue{Signature: types.Signature(nil, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { return int64(9), nil }}},
		exec.Intrinsic{Name: "test.arity", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{types.UnitType}, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { return int64(8), nil }}},
		exec.Intrinsic{Name: "test.tuple", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{types.TupleOf(types.IntType, types.IntType)}, types.IntType), Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
			pair := args[0].(types.Tuple)
			return pair[0].(int64) + pair[1].(int64), nil
		}}},
		exec.Intrinsic{Name: "test.callback", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{callback}, types.IntType), Apply: func(run *lang.Run, _ any, args []any) (any, error) {
			fn := args[0].(lang.FunctionValue)
			return fn.Apply(run, fn, []any{int64(4)})
		}}},
		exec.Intrinsic{Name: "test.type", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{types.TypeType}, types.IntType), Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
			if !args[0].(types.Type).Equal(types.IntType) {
				t.Fatal(args)
			}
			return int64(7), nil
		}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	for _, tc := range []struct {
		source string
		want   int64
	}{
		{`() ~> "test.arity"`, 9},
		{`(unit,) ~> "test.arity"`, 8},
		{`((1,2),) ~> "test.tuple"`, 3},
		{`(function($x){$x+1},) ~> "test.callback" ~> Int`, 5},
	} {
		p := compilePlan(t, c, parse(t, tc.source), types.NeverType)
		p = reloadProgram(t, c, p, types.NeverType, nil)
		if got, err := p.Eval(nil, nil); err != nil || got != tc.want {
			t.Fatal(tc.source, got, err)
		}
	}
	p := compilePlan(t, c, decode(t, `{"~>":[{"@tuple":[{"@type":"Int"}]},"test.type"]}`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if got, err := p.Eval(nil, nil); err != nil || got != int64(7) {
		t.Fatal(got, err)
	}
}

func TestPipelineEvaluatesInputBeforeCalleeAndArguments(t *testing.T) {
	var events []string
	fnType := types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)
	registry, err := (exec.Registry{}).WithIntrinsics(
		exec.Intrinsic{Name: "test.input", Function: lang.FunctionValue{Signature: types.Signature(nil, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { events = append(events, "input"); return int64(1), nil }}},
		exec.Intrinsic{Name: "test.callee", Function: lang.FunctionValue{Signature: types.Signature(nil, fnType), Apply: func(*lang.Run, any, []any) (any, error) {
			events = append(events, "callee")
			return lang.FunctionValue{Signature: fnType, Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0].(int64) + args[1].(int64), nil }}, nil
		}}},
		exec.Intrinsic{Name: "test.argument", Function: lang.FunctionValue{Signature: types.Signature(nil, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { events = append(events, "argument"); return int64(2), nil }}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	p := compilePlan(t, c, parse(t, `Ic("test.input") ~> Ic("test.callee")(Ic("test.argument"))`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if len(events) != 0 {
		t.Fatal("compilation invoked a kernel", events)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) || !reflect.DeepEqual(events, []string{"input", "callee", "argument"}) {
		t.Fatal(got, err, events)
	}
}

func TestPipelineTypeTargetChecksOrInfersInput(t *testing.T) {
	c := plan.Compiler{Operations: exec.Registry{}}
	known := compilePlan(t, c, parse(t, `(1,2) ~> "Add" ~> Number`), types.NeverType)
	if !known.Type().Equal(types.NumberType) {
		t.Fatal(known.Type())
	}
	inferred := compilePlan(t, c, parse(t, `function($x){$x} ~> Function<Int,Int>`), types.NeverType)
	inferred = reloadProgram(t, c, inferred, types.NeverType, nil)
	if !inferred.Type().Equal(types.FunctionOf(types.IntType, types.IntType)) {
		t.Fatal(inferred.Type())
	}
	value, err := inferred.Eval(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	fn := value.(lang.FunctionValue)
	if got, err := fn.Apply(&lang.Run{Context: t.Context()}, fn, []any{int64(4)}); err != nil || got != int64(4) {
		t.Fatal(got, err)
	}
}

func TestPipelineTargetsUseCompileTimeValues(t *testing.T) {
	c := plan.Compiler{Operations: exec.Registry{}}
	p := compilePlan(t, c, decode(t, `{"@block":[{":=":["target",{"@type":"Int"}]},{":=":["name","Add"]},{"~>":[{"@tuple":[1,2]},{"$":"name"},{"$":"target"}]}]}`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		source string
		names  map[string]types.Type
	}{
		{`(1,2) ~> $name`, map[string]types.Type{"name": types.StringType}},
		{`1 ~> $target`, map[string]types.Type{"target": types.TypeType}},
	} {
		if _, err := c.Compile(parse(t, tc.source), types.NeverType, tc.names); err == nil || !strings.Contains(err.Error(), "compile-time") {
			t.Fatal(tc.source, err)
		}
	}
}

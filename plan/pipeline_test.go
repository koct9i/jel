package plan_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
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
		{`$name := "Add"; (1,2) ~> $name ~> int`, int64(3)},
		{`(1,2) ~> "Add" ~> int`, int64(3)},
		{`(1,2) ~> "Add" ~> number`, int64(3)},
		{`$args := (1,2); $args ~> "Add" ~> number`, int64(3)},
		{`$args := (1,2); $args ~> "Add" ~> int`, int64(3)},
		{`$__jel_pipe_0 := 4; $args := (1,2); ($args ~> "Add") + $__jel_pipe_0`, int64(7)},
		{`$args := func(){(1,2)}; $args() ~> "Add"`, int64(3)},
		{`((1,2) ~> "Add",4) ~> "Mul" ~> int`, int64(12)},
		{`[1,2,3] ~> reduce((+))`, int64(6)},
		{`[1,2,3] ~> map((* )(_,2)) ~> reduce((+))`, int64(12)},
		{`(func($x){$x} ~> func<int,int>)(4)`, int64(4)},
		{`$identity := func($x){$x}; ($identity ~> func<int,int>)(4)`, int64(4)},
		{`((+) ~> func<(int,int),int>)(1,2)`, int64(3)},
		{`1 ~> number`, int64(1)},
		{`$value: any := 4; $value ~> int`, int64(4)},
		{`[1,2] ~> list<number>`, types.List{int64(1), int64(2)}},
		{`$value: {a:int,b:any} := {a:1,b:2}; $value ~> {a:number,b:int}`, types.Record{"a": int64(1), "b": int64(2)}},
		{`(1,"s")`, types.Tuple{int64(1), "s"}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			c := plan.Compiler{Operations: code.Registry{}}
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
	registry, err := (code.Registry{}).WithIntrinsics(
		code.Intrinsic{Name: "test.result", Func: lang.FuncValue{Signature: types.Signature([]types.Type{types.IntType}, types.IntType), Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil }}},
		code.Intrinsic{Name: "test.result", Func: lang.FuncValue{Signature: types.Signature([]types.Type{types.IntType}, types.StrType), Apply: func(*lang.Run, any, []any) (any, error) { return "selected", nil }}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	if _, err := c.Compile(parse(t, `(1,) ~> "test.result"`), types.NeverType, nil); err == nil || !strings.Contains(err.Error(), "ambiguous intrinsic") {
		t.Fatal(err)
	}
	for _, source := range []string{`(1,) ~> "test.result" ~> str`, `$value: str := (1,) ~> "test.result"; $value`, `((1,) ~> "test.result") : str`} {
		p := compilePlan(t, c, parse(t, source), types.NeverType)
		p = reloadProgram(t, c, p, types.NeverType, nil)
		if got, err := p.Eval(nil, nil); err != nil || got != "selected" {
			t.Fatal(got, err)
		}
	}
	if _, err := c.Compile(parse(t, `(1,) ~> "test.result" ~> bool`), types.NeverType, nil); err == nil {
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
	for _, source := range []string{`($left,$right) ~> "Add" ~> int`, `$pair ~> "Add" ~> int`} {
		reads = nil
		c := plan.Compiler{Operations: code.Registry{}}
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
	for _, source := range []string{`1 ~> str`, `"1" ~> int`, `1 ~> float`, `[1,2] ~> "Add"`, `1 ~> "Add"`} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, code.Registry{}); err == nil {
			t.Fatal("accepted", source)
		}
	}
	p := compilePlan(t, plan.Compiler{Operations: code.Registry{}}, parse(t, `$value: any := "wrong"; $value ~> int`), types.NeverType)
	if _, err := p.Eval(nil, nil); err == nil || !strings.Contains(err.Error(), "cast to int") {
		t.Fatal(err)
	}
}

func TestPipelineTupleArityAndInference(t *testing.T) {
	callback := types.FuncOf(types.IntType, types.IntType)
	registry, err := (code.Registry{}).WithIntrinsics(
		code.Intrinsic{Name: "test.arity", Func: lang.FuncValue{Signature: types.Signature(nil, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { return int64(9), nil }}},
		code.Intrinsic{Name: "test.arity", Func: lang.FuncValue{Signature: types.Signature([]types.Type{types.UnitType}, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { return int64(8), nil }}},
		code.Intrinsic{Name: "test.tuple", Func: lang.FuncValue{Signature: types.Signature([]types.Type{types.TupleOf(types.IntType, types.IntType)}, types.IntType), Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
			pair := args[0].(types.Tuple)
			return pair[0].(int64) + pair[1].(int64), nil
		}}},
		code.Intrinsic{Name: "test.callback", Func: lang.FuncValue{Signature: types.Signature([]types.Type{callback}, types.IntType), Apply: func(run *lang.Run, _ any, args []any) (any, error) {
			fn := args[0].(lang.FuncValue)
			return fn.Apply(run, fn, []any{int64(4)})
		}}},
		code.Intrinsic{Name: "test.type", Func: lang.FuncValue{Signature: types.Signature([]types.Type{types.TypeType}, types.IntType), Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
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
		{`(func($x){$x+1},) ~> "test.callback" ~> int`, 5},
	} {
		p := compilePlan(t, c, parse(t, tc.source), types.NeverType)
		p = reloadProgram(t, c, p, types.NeverType, nil)
		if got, err := p.Eval(nil, nil); err != nil || got != tc.want {
			t.Fatal(tc.source, got, err)
		}
	}
	p := compilePlan(t, c, decode(t, `{"~>":[{"tuple":[{"type":"int"}]},{"str":"test.type"}]}`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if got, err := p.Eval(nil, nil); err != nil || got != int64(7) {
		t.Fatal(got, err)
	}
}

func TestPipelineEvaluatesInputBeforeCalleeAndArguments(t *testing.T) {
	var events []string
	fnType := types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)
	registry, err := (code.Registry{}).WithIntrinsics(
		code.Intrinsic{Name: "test.input", Func: lang.FuncValue{Signature: types.Signature(nil, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { events = append(events, "input"); return int64(1), nil }}},
		code.Intrinsic{Name: "test.callee", Func: lang.FuncValue{Signature: types.Signature(nil, fnType), Apply: func(*lang.Run, any, []any) (any, error) {
			events = append(events, "callee")
			return lang.FuncValue{Signature: fnType, Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0].(int64) + args[1].(int64), nil }}, nil
		}}},
		code.Intrinsic{Name: "test.argument", Func: lang.FuncValue{Signature: types.Signature(nil, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) { events = append(events, "argument"); return int64(2), nil }}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	p := compilePlan(t, c, parse(t, `"test.input"() ~> "test.callee"()("test.argument"())`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if len(events) != 0 {
		t.Fatal("compilation invoked a kernel", events)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) || !reflect.DeepEqual(events, []string{"input", "callee", "argument"}) {
		t.Fatal(got, err, events)
	}
}

func TestPipelineTypeTargetChecksOrInfersInput(t *testing.T) {
	c := plan.Compiler{Operations: code.Registry{}}
	known := compilePlan(t, c, parse(t, `(1,2) ~> "Add" ~> number`), types.NeverType)
	if !known.Type().Equal(types.NumberType) {
		t.Fatal(known.Type())
	}
	inferred := compilePlan(t, c, parse(t, `func($x){$x} ~> func<int,int>`), types.NeverType)
	inferred = reloadProgram(t, c, inferred, types.NeverType, nil)
	if !inferred.Type().Equal(types.FuncOf(types.IntType, types.IntType)) {
		t.Fatal(inferred.Type())
	}
	value, err := inferred.Eval(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	fn := value.(lang.FuncValue)
	if got, err := fn.Apply(&lang.Run{Context: t.Context()}, fn, []any{int64(4)}); err != nil || got != int64(4) {
		t.Fatal(got, err)
	}
}

func TestPipelineTargetsUseCompileTimeValues(t *testing.T) {
	c := plan.Compiler{Operations: code.Registry{}}
	p := compilePlan(t, c, decode(t, `{"block":[{":=":["target",{"type":"int"}]},{":=":["name",{"str":"Add"}]},{"~>":[{"tuple":[1,2]},{"$":"name"},{"$":"target"}]}]}`), types.NeverType)
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if got, err := p.Eval(nil, nil); err != nil || got != int64(3) {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		source string
		names  map[string]types.Type
	}{
		{`(1,2) ~> $name`, map[string]types.Type{"name": types.StrType}},
		{`1 ~> $target`, map[string]types.Type{"target": types.TypeType}},
	} {
		if _, err := c.Compile(parse(t, tc.source), types.NeverType, tc.names); err == nil || !strings.Contains(err.Error(), "compile-time") {
			t.Fatal(tc.source, err)
		}
	}
}

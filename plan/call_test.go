package plan_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/plan"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestOperatorSyntax(t *testing.T) {
	for source, wire := range map[string]string{
		"(+)":                     `{"@operator":"+"}`,
		"1 + 2":                   `{"+":[1,2]}`,
		"(+)(1, 2)":               `{"()":[{"@operator":"+"},1,2]}`,
		"(*)(_, 2)":               `{"()":[{"@operator":"*"},{"@blank":null},2]}`,
		"$reduce([1, 2, 3], (+))": `{"$reduce":[[1,2,3],{"@operator":"+"}]}`,
		"$f(_, 7, _)":             `{"$f":[{"@blank":null},7,{"@blank":null}]}`,
		"$f($._)":                 `{"$f":[{".":"_"}]}`,
		"(+) : Operator<Add>":     `{":":[{"@operator":"+"},{"Operator":"Add"}]}`,
	} {
		tree := parse(t, source)
		if got := canonical(t, tree); got != wire {
			t.Fatalf("%s: %s", source, got)
		}
		s, err := expr.Format(decode(t, wire))
		if err != nil || !expr.Equal(tree, parse(t, s)) {
			t.Fatal(s, err)
		}
	}
	for _, source := range []string{"(and)", "(or)", "(* 2)", "_", "$f(_ + 1)", "$f([_])", "$f((_))"} {
		if _, err := expr.Parse(source); err == nil {
			t.Fatal(source)
		}
	}
	for _, wire := range []string{`{"@blank":null}`, `{"@operator":1}`, `{"@operator":"and"}`, `{"()":[{"@blank":null}]}`, `{"$f":[{"@blank":0}]}`, `{"$f":[[{"@blank":null}]]}`} {
		if _, err := expr.DecodeJSON([]byte(wire)); err == nil {
			t.Fatal(wire)
		}
	}
	if _, ok := decode(t, `{"@literal":{"@blank":null}}`).Root().(*expr.RecordExpr); !ok {
		t.Fatal("interpreted data as blank")
	}
}

func evalCall(t *testing.T, source string) any {
	t.Helper()
	tree := parse(t, source)
	p, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{})
	if err != nil {
		t.Fatalf("%s: %v", source, err)
	}
	wire, err := json.Marshal(p)
	if err != nil || !expr.Equal(tree, decode(t, string(wire))) {
		t.Fatalf("%s: %s %v", source, wire, err)
	}
	v, err := p.Eval(nil, nil)
	if err != nil {
		t.Fatalf("%s: %v", source, err)
	}
	if err := p.Type().Validate(v); err != nil {
		t.Fatalf("%s: %v", source, err)
	}
	return v
}

func TestCalls(t *testing.T) {
	for source, want := range map[string]any{
		"$f:=function($a,$b,$c){100*$a+10*$b+$c};$g:=$f(_,7,_);$h:=$g(_,5);$h(3)":                                int64(375),
		"$add := (+); [$add(2,3),$add(2,3.5)]":                                                                   expr.Array{int64(5), 5.5},
		"$ops := {combine:(+), test:(>)}; $choose := function() {$ops.combine}; [$choose()(2,5),$ops.test(7,5)]": expr.Array{int64(7), true},
		"$gt := (>) : Function<(Int, Float), Bool>; $gt(9007199254740993,9007199254740992.0)":                    true,
		"$op: Operator<Add> := (+); $op(1,2)":                                                                    int64(3),
		"$add: Function<(Int,Int),Int> := (+); $add(1,2)":                                                        int64(3),
		"$apply := function($f:Function<(Int, Int), Int>){$f(2,3)}; $apply((*))":                                 int64(6),
		"$f:=function($a:Int,$b:Int,$c:Int){100*$a+10*$b+$c};$g:=$f(_,7,_);$g(3,5)":                              int64(375),
		"$f:=(-)(_,_);$g:=$f(7,_);$g(5)":                                                                         int64(2),
		"$divide := (/)(_,2); $recip:=(/)(2,_); [$divide(8),$recip(8)]":                                          expr.Array{int64(4), int64(0)},
		"$positive:=(>)(_,0); [-1,0,1,2][$positive($)]":                                                          expr.Array{int64(1), int64(2)},
		"$reduce([2,3,4],(+))":                                          int64(9),
		"$reduce([2,3,4],(*))":                                          int64(24),
		"$reduce([2,3,4],function($a,$b){$a+$b})":                       int64(9),
		"$reduce([8,3,2],(-))":                                          int64(3),
		"$reduce([1e20,-1e20,1.0],(+))":                                 1.0,
		"$double:=(*)(_,2);[$map([1.5,3.5],$double),$double(2)]":        expr.Array{expr.Array{3.0, 7.0}, int64(4)},
		"$a:=2; $scale:=function($x){$a*$x}; $a:=4; $map([2,3],$scale)": expr.Array{int64(4), int64(6)},
		"$reduce:=function($a,$b){$a-$b};$reduce(10,2)":                 int64(8),
		"$map([2,4], (function($n:Int){function($x:Int){$n*$x}})(3))":   expr.Array{int64(6), int64(12)},
		"$typeOf((+))": lang.OperatorType("+"),
		"$describe((+) : Function<(Int, Int), Int>).commutative": true,
		"$describe((+) : Function<(Int, Int), Int>).associative": nil,
	} {
		if got := evalCall(t, source); !reflect.DeepEqual(got, want) {
			t.Errorf("%s got %v want %v", source, got, want)
		}
	}
}

func TestCallDiagnostics(t *testing.T) {
	for _, source := range []string{
		"(+)(1)", "(*)(_,true)", "$map(_, 42)", "$map(_, (+))", "$reduce(_, (*)(_, 3))", "(+) : Function<(Int,Int), Float>", "(+) : Operator<Mul>", "(+) : Operator<Unknown>",
		"$add := (+) : Function<(Int,Int),Int>; $add(1,2.5)",
		"$reduce([1,2,3],(>))", "$map([] : Array<String>,(*)(_,2))", "$signature((+))",
		"$f:=function($a:Int,$b:Int,$c:Int){$a};$f(_,7,_)(3)",
		"$f:=function($a:Int,$b:Int,$c:Int){$a};$f(_,7,_)(3,5,8)",
		"$f:=function($a:Int,$b:Int,$c:Int){$a};$f(_,true,_)",
	} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), "1:") {
			t.Fatal(source, err)
		}
	}
	for _, source := range []string{"$reduce([] : Array<Int>, (+))", "$reduce([] : Array<Int>, function($x,$y){$x+$y})", "$reduce([9223372036854775807,1,-1],(+))"} {
		p, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Eval(nil, nil); err == nil {
			t.Fatal(source)
		}
	}
}

type callPlanner func(*exec.Code) (exec.CallFunc, bool)

func (p callPlanner) PlanCall(k *exec.Code) (exec.CallFunc, bool) { return p(k) }

func TestCallbackPlans(t *testing.T) {
	var forms []string
	c := plan.Compiler{CallProvider: callPlanner(func(k *exec.Code) (exec.CallFunc, bool) {
		forms = append(forms, k.Form)
		if k.Form == "ScaleArray" {
			callback := k.Children[0]
			if callback.Child.Op != "*" || callback.Child.Left != types.FloatType || !callback.Route[1].Captured {
				t.Fatal(callback)
			}
		}
		return nil, false
	}), Operations: exec.Registry{}}
	p, err := c.Compile(parse(t, `[$reduce([2,3,4],(+)), $reduce([2,3,4],(*)), $reduce([2,3,4],function($x,$y){$x+$y}), $map([] : Array<Float>, (*)(_,2))]`), types.NeverType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(forms, []string{"SumInt", "ProductInt", "Reduce", "native", "ScaleArray"}) {
		t.Fatal(forms)
	}
	if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, expr.Array{int64(9), int64(24), int64(9), expr.Array{}}) {
		t.Fatal(got, err)
	}
}

func TestReusablePartialPlan(t *testing.T) {
	plans := 0
	c := plan.Compiler{CallProvider: callPlanner(func(k *exec.Code) (exec.CallFunc, bool) {
		plans++
		if k.Form != "partial" || k.Child.Op != "*" {
			t.Fatal(k.Form)
		}
		return func(r *exec.Run, v any, a []any) (any, error) { return k.Invoke(r, v, a...) }, true
	}), Operations: exec.Registry{}}
	p, err := c.Compile(parse(t, `$double:=(*)(_, $factor);$hundred:=(*)(_,100);[$double(3.5),$hundred(3.5),$double(3.5)]`), types.NeverType, map[string]expr.Type{"factor": types.IntType})
	if err != nil || plans != 1 {
		t.Fatal(plans, err)
	}
	for _, factor := range []int64{2, 4} {
		reads := 0
		src, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { reads++; return factor, nil })
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Eval(nil, expr.Record{"factor": src})
		want := float64(factor) * 3.5
		if err != nil || reads != 1 || !reflect.DeepEqual(got, expr.Array{want, 350.0, want}) {
			t.Fatal(got, reads, err)
		}
	}
}

func TestCallMaps(t *testing.T) {
	schema := types.MapOf(types.StringType, types.IntType)
	m, err := memory.NewMap(schema, []store.Entry[string, int64]{{Key: "x", Value: math.MaxInt64}})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := memory.NewMap[string, int64](schema, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{`$("x")`, `$(_)("x")`, `$lookup($,_)("x")`} {
		p, err := plan.Compile(parse(t, src), schema, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Eval(m, nil)
		if err != nil || got != store.Some[any](int64(math.MaxInt64)) {
			t.Fatal(got, err)
		}
	}
	for _, src := range []string{`(+ )($,$other)`, `$zipWith($,$other,"exact",(+))`, `$lookup((+)($,$other),"x")`} {
		p, err := plan.Compile(parse(t, src), schema, map[string]expr.Type{"other": schema}, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Eval(m, expr.Record{"other": empty}); !errors.Is(err, memory.ErrSupportMismatch) {
			t.Fatal(err)
		}
	}
}

func TestDescribeOperator(t *testing.T) {
	family := evalCall(t, "$describe((+))").(expr.Record)
	if family["operator"] != "Add" || family["signature"] != nil || len(family["overloads"].(expr.Array)) < 4 || len(family["rules"].(expr.Array)) == 0 {
		t.Fatal(family)
	}
	desc := evalCall(t, "$describe((* )(_,2))").(expr.Record)
	other := evalCall(t, "$describe((* )(_,100))").(expr.Record)
	if !reflect.DeepEqual(desc, other) || desc["target"] != lang.OperatorType("*") || !reflect.DeepEqual(desc["slots"], expr.Array{"_", types.IntType}) {
		t.Fatal(desc)
	}
}

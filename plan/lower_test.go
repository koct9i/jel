package plan_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func executableJSON(t *testing.T, p *plan.Program) []byte {
	t.Helper()
	if err := expr.Walk(p.Root(), func(e expr.Expr) error {
		switch e.(type) {
		case *expr.Binary, *expr.Unary, *expr.Logical, *expr.Field, *expr.Filter, *expr.Projection, *expr.Pipeline:
			t.Fatalf("source operation remains executable: %T", e)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func reloadProgram(t *testing.T, c plan.Compiler, p *plan.Program, input types.Type, names map[string]types.Type) *plan.Program {
	t.Helper()
	wire := executableJSON(t, p)
	loaded, err := c.Compile(decode(t, string(wire)), input, names)
	if err != nil {
		t.Fatalf("reload: %v\n%s", err, wire)
	}
	if again := executableJSON(t, loaded); !bytes.Equal(wire, again) {
		t.Fatalf("executable JSON changed on reload:\n%s\n%s", wire, again)
	}
	return loaded
}

func TestExecutableRoundTrip(t *testing.T) {
	for _, source := range []string{
		`1 + 2 * 3`,
		`[-2, -2.5, not (3 > 2) or true]`,
		`[1,2,3][$ >= 2].($ + 3)`,
		`[[1,2],[3]].($[$>1].($*2))`,
		`$__jel_context_0 := 7; [[1,2]].($[$>1].($+$__jel_context_0))`,
		`$f:=function($a,$b){$a+$b};$f(1,2)`,
		`$f:=(+) : function<(int,int),int>; $f(1,2)`,
		`$f:=(*)(_,2); $f(3)`,
		`$f:=function($x:function<int,int>){$x(3)};$f((* )(_,2))`,
		`$f:=function($x,$y){$x+$y};$g:=$f(_,2);$g(4)`,
		`$map([1,2], function($x){$x + 1})`,
		`$reduce([1,2,3],(+))`,
		`$reduce([2,3,4],(*))`,
		`([1,2] * 2) > 3`,
		`$map($map([1.5,2.5],(*)(_,2)),(+)(_,3))`,
		`$intr := function($x:int){$x+1}; $require:=function($x:int){$x+2}; $intr(1)+$require(2)`,
		`$intr("Add")(1,2)`,
		`$describe((+) : function<(int,int),int>).commutative`,
	} {
		t.Run(source, func(t *testing.T) {
			c := plan.Compiler{Operations: exec.Registry{}}
			p := compilePlan(t, c, parse(t, source), types.NeverType)
			if !expr.Equal(parse(t, source), decode(t, string(p.SourceJSON()))) {
				t.Fatal("source JSON changed")
			}
			want, err := p.Eval(nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			for range 3 {
				p = reloadProgram(t, c, p, types.NeverType, nil)
				got, err := p.Eval(nil, nil)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatal(got, want, err)
				}
			}
		})
	}
}

func TestExecutableStoredMapAndNominalKeys(t *testing.T) {
	host := types.Nominal("Host", types.StringType)
	schema := types.MapOf(host, types.IntType)
	input, err := memory.NewMap(schema, []store.Entry[string, int64]{{Key: "a", Value: 2}, {Key: "b", Value: 3}})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{`$ * 2`, `$ + $`, `$lookup($, $key)`, `$[$ > 2].($ * 3)`} {
		t.Run(source, func(t *testing.T) {
			names := map[string]types.Type{"key": host}
			c := plan.Compiler{Operations: exec.Registry{}}
			p, err := c.Compile(parse(t, source), schema, names)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				p = reloadProgram(t, c, p, schema, names)
				got, err := p.Eval(input, types.Record{"key": "a"})
				if err != nil {
					t.Fatal(err)
				}
				switch source {
				case `$lookup($, $key)`:
					if got != store.Some[any](int64(2)) {
						t.Fatal(got)
					}
				default:
					result := got.(store.Map[any, any])
					key, want := "a", int64(4)
					if source == `$[$ > 2].($ * 3)` {
						key, want = "b", 9
					}
					value, err := result.Lookup(t.Context(), key)
					if err != nil || value != store.Some[any](want) {
						t.Fatal(value, err)
					}
				}
			}
		})
	}
}

func TestExecutableGuardAndReadOrder(t *testing.T) {
	c := plan.Compiler{Operations: exec.Registry{}}
	names := map[string]types.Type{"x": types.ArrayOf(types.FloatType), "a": types.IntType, "b": types.IntType}
	p := planMaps(t, c)
	if _, ok := p.Root().(*expr.Guard); !ok {
		t.Fatalf("missing explicit guard: %T", p.Root())
	}
	p = reloadProgram(t, c, p, types.NeverType, names)
	var prepared []string
	c.Provider = callPlanner(func(e expr.Expr, local lang.FunctionValue) (exec.CallFunc, bool) {
		form := selectedForm(e)
		prepared = append(prepared, form)
		return nil, false
	})
	p = reloadProgram(t, c, p, types.NeverType, names)
	if !reflect.DeepEqual(prepared, []string{"ScaleShift", "MapEach", "MapEach"}) {
		t.Fatal("guard branches were not both prepared", prepared)
	}
	for _, stored := range []bool{false, true} {
		for _, overflow := range []bool{false, true} {
			var reads []string
			x, err := generated.NewArray(names["x"], 2, func(_ context.Context, i int) (float64, error) {
				reads = append(reads, []string{"x0", "x1"}[i])
				if overflow && i == 1 {
					return math.MaxFloat64, nil
				}
				return float64(i + 1), nil
			})
			if err != nil {
				t.Fatal(err)
			}
			var offset any = int64(3)
			if stored {
				offset, err = generated.NewScalar(types.IntType, func(context.Context) (int64, error) { reads = append(reads, "b"); return 3, nil })
				if err != nil {
					t.Fatal(err)
				}
			}
			result, err := p.Eval(nil, types.Record{"x": x, "a": int64(2), "b": offset})
			wantReads := []string{"x0", "x1"}
			if stored && !overflow {
				wantReads = append(wantReads, "b")
			}
			if !reflect.DeepEqual(reads, wantReads) {
				t.Fatal(stored, overflow, reads)
			}
			if overflow {
				if err == nil || !strings.Contains(err.Error(), "array index 1") {
					t.Fatal(result, err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				value, err := result.(store.Array[any]).At(t.Context(), 1)
				if err != nil || value != 7.0 {
					t.Fatal(value, err)
				}
			}
		}
	}
}

func TestExecutableChoiceSurvivesReload(t *testing.T) {
	c := plan.Compiler{Operations: exec.Registry{}}
	p := compilePlan(t, c, parse(t, `([1,2]*2)>3`), types.NeverType)
	c.Estimate = preferUnfused
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if selectedForm(p.Root()) != "array.compare" {
		t.Fatal("lost selected expression")
	}
}

func TestExecutableNamedRewrite(t *testing.T) {
	registry, err := (exec.Registry{}).WithIntrinsics(exec.Intrinsic{Name: "test.add.v1", Function: lang.FunctionValue{
		Signature: types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType),
		Apply:     func(_ *lang.Run, _ any, args []any) (any, error) { return args[0].(int64) + args[1].(int64), nil },
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry, Rewrites: []plan.Rule[expr.Expr]{{Name: "custom", Pattern: plan.Pattern{Op: lang.OpAdd}, Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
		return namedImplementation("test.add.v1", m)
	}}}}
	p := compilePlan(t, c, parse(t, `1+2`), types.NeverType)
	c.Rewrites = nil
	p = reloadProgram(t, c, p, types.NeverType, nil)
	if value, err := p.Eval(nil, nil); err != nil || value != int64(3) {
		t.Fatal(value, err)
	}
	if _, err := plan.Compile(decode(t, string(executableJSON(t, p))), types.NeverType, nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), "unknown intrinsic") {
		t.Fatal(err)
	}
	c.Rewrites = []plan.Rule[expr.Expr]{{Name: "missing", Pattern: plan.Pattern{Op: lang.OpAdd}, Select: func(m plan.Match[expr.Expr]) (*lang.Implementation, error) {
		return namedImplementation("test.missing", m)
	}}}
	if _, err := c.Compile(parse(t, `1+2`), types.NeverType, nil); err == nil || !strings.Contains(err.Error(), "unknown intrinsic") {
		t.Fatal(err)
	}
}

func TestExecutableFailureRetainsOrigin(t *testing.T) {
	p := compilePlan(t, plan.Compiler{Operations: exec.Registry{}}, parse(t, `([1,9223372036854775807]*2)>3`), types.NeverType)
	_, want := p.Eval(nil, nil)
	if want == nil {
		t.Fatal("missing arithmetic failure")
	}
	p = reloadProgram(t, plan.Compiler{Operations: exec.Registry{}}, p, types.NeverType, nil)
	_, err := p.Eval(nil, nil)
	if err == nil || err.Error() != want.Error() {
		t.Fatal(err, want)
	}
	failure := errors.New("input failed")
	input, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { return 0, failure })
	if err != nil {
		t.Fatal(err)
	}
	p = compilePlan(t, plan.Compiler{Operations: exec.Registry{}}, parse(t, `$+1`), types.IntType)
	p = reloadProgram(t, plan.Compiler{Operations: exec.Registry{}}, p, types.IntType, nil)
	if _, err := p.Eval(input, nil); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestExecutableConstructorsUseSuppliedChildren(t *testing.T) {
	registry, err := (exec.Registry{}).WithIntrinsics(exec.Intrinsic{Name: "test.offset.v1", Function: lang.FunctionValue{
		Signature: types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType),
		Apply:     func(_ *lang.Run, _ any, args []any) (any, error) { return args[0].(int64) + args[1].(int64) + 10, nil },
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`[1,2]+3`, types.Array{int64(14), int64(15)}},
		{`$f:=(+)(_,3);$f(1)`, int64(14)},
		{`$map([1,2],(+)(_,3))`, types.Array{int64(14), int64(15)}},
		{`$reduce([1,2,3],(+))`, int64(26)},
		{`([1,2]+3)>10`, types.Array{true, true}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			c := plan.Compiler{Operations: registry}
			p := compilePlan(t, c, parse(t, tc.source), types.NeverType)
			wire := bytes.ReplaceAll(executableJSON(t, p), []byte(`"name":"Add"`), []byte(`"name":"test.offset.v1"`))
			p, err := c.Compile(decode(t, string(wire)), types.NeverType, nil)
			if err != nil {
				t.Fatal(err)
			}
			p = reloadProgram(t, c, p, types.NeverType, nil)
			if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, err, tc.want)
			}
		})
	}
}

func TestExecutableCustomOperatorIdentity(t *testing.T) {
	// A host declaration can share a display name with a language operator.
	declared := types.OperatorOf("Add")
	alias := declared
	registry, err := exec.NewRegistry(map[exec.Op]exec.Operation{declared: {
		Overloads: []exec.Overload{exec.Binary(types.IntNative, types.IntNative, types.IntNative, func(a, b int64) int64 { return a + b })}, Lift: exec.LiftExact,
	}})
	if err != nil {
		t.Fatal(err)
	}
	compiler := plan.Compiler{Operations: registry}
	names := map[string]types.Type{"op": alias}
	program, err := compiler.Compile(parse(t, `$op([1,2],3)`), types.NeverType, names)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if program.Root().(*expr.Call).Args[0].Type() != declared {
			t.Fatal("selected code lost its declared operator pointer")
		}
		got, err := program.Eval(nil, types.Record{"op": lang.OperatorValue{Op: alias}})
		if err != nil || !reflect.DeepEqual(got, types.Array{int64(4), int64(5)}) {
			t.Fatal(got, err)
		}
		program = reloadProgram(t, compiler, program, types.NeverType, names)
	}
}

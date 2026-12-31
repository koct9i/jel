package plan_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

type planner func(*exec.Code) (exec.BinaryFunc, bool)

func (p planner) Plan(k *exec.Code) (exec.BinaryFunc, bool) { return p(k) }

func TestMixedCodeExpressions(t *testing.T) {
	for source, want := range map[string]any{
		"3 - 0.5":                               2.5,
		"0.5 - 3":                               -2.5,
		"-2 > -2.5":                             true,
		"-2.5 > -2":                             false,
		"9007199254740993 > 9007199254740992.0": true,
		"9007199254740993 - 9007199254740992.0": 0.0,
	} {
		p, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.Eval(nil, nil); err != nil || got != want {
			t.Errorf("%s got %v, %v, want %v", source, got, err, want)
		}
	}
}

func TestCodePlanningAndFreshValues(t *testing.T) {
	host := types.Nominal("Host", types.StringType)
	latency := types.MapOf(host, types.DurationType)
	tree := parse(t, "$latency * 3")
	plans := 0
	compiler := plan.Compiler{Provider: planner(func(k *exec.Code) (exec.BinaryFunc, bool) {
		plans++
		if k.Op != lang.OpMul || k.Form != "map.left" || k.Child.Result != types.DurationType || !k.Result.Equal(latency) {
			t.Fatal(k)
		}
		// A provider inspecting a code object cannot mutate the local plan.
		k.Child.Overload.Eval = nil
		return nil, false
	}), Operations: exec.Registry{}}
	p, err := compiler.Compile(tree, types.NeverType, map[string]expr.Type{"latency": latency})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Type().Equal(latency) {
		t.Fatal(p.Type())
	}
	for _, value := range []time.Duration{time.Second, 2 * time.Second} {
		src, err := memory.NewMap(latency, []store.Entry[string, time.Duration]{{Key: "a", Value: value}})
		if err != nil {
			t.Fatal(err)
		}
		result, err := p.Eval(nil, expr.Record{"latency": src})
		if err != nil {
			t.Fatal(err)
		}
		got, err := result.(store.Map[any, any]).Lookup(t.Context(), "a")
		v, ok := got.Get()
		if err != nil || !ok || v != 3*value {
			t.Fatal(v, ok, err)
		}
	}
	if plans != 1 {
		t.Fatalf("planned %d times", plans)
	}
	wire := p.SourceJSON()
	if !expr.Equal(tree, decode(t, string(wire))) {
		t.Fatal(string(wire), err)
	}
}

func TestCodeProvider(t *testing.T) {
	failure := errors.New("provider failed")
	ctx := t.Context()
	calls := 0
	compiler := plan.Compiler{Provider: planner(func(k *exec.Code) (exec.BinaryFunc, bool) {
		if k.Op != lang.OpGt {
			return nil, false
		}
		return func(run *exec.Run, x, y any) (any, error) {
			calls++
			if run.Context != ctx {
				t.Fatal("lost context")
			}
			if calls > 1 {
				return nil, failure
			}
			return k.Eval(run, x, y)
		}, true
	}), Operations: exec.Registry{}}
	p, err := compiler.Compile(parse(t, "$ > 9007199254740992.0"), types.IntType, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		v, err := p.EvalContext(ctx, int64(9007199254740993), nil)
		if i == 0 && (v != true || err != nil) {
			t.Fatal(v, err)
		}
		if i == 1 && (v != nil || !errors.Is(err, failure)) {
			t.Fatal("retried failed provider", v, err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestCompilerOperationRegistry(t *testing.T) {
	id := types.IntNative.Nominal("ID")
	reg, err := exec.NewRegistry(map[exec.Op]exec.Operation{lang.OpAdd: {Overloads: []exec.Overload{
		exec.Binary(id, types.IntNative, id, func(x, y int64) int64 { return x + y }),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	tree := parse(t, "$ + 2")
	p, err := (plan.Compiler{Operations: reg}).Compile(tree, id.Type(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := p.Eval(int64(1), nil); err != nil || v != int64(3) || p.Type() != id.Type() {
		t.Fatal(v, err)
	}
	if _, err := plan.Compile(tree, id.Type(), nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), "1:3: unsupported ID + Int") {
		t.Fatal(err)
	}
}

func TestEvaluationOwnsRun(t *testing.T) {
	var runs []*exec.Run
	c := plan.Compiler{Provider: planner(func(k *exec.Code) (exec.BinaryFunc, bool) {
		return func(run *exec.Run, x, y any) (any, error) {
			runs = append(runs, run)
			return k.Eval(run, x, y)
		}, true
	}), Operations: exec.Registry{}}
	p, err := c.Compile(parse(t, "(1 + 2) * 3"), types.NeverType, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if v, err := p.Eval(nil, nil); err != nil || v != int64(9) {
			t.Fatal(v, err)
		}
	}
	if len(runs) != 4 || runs[0] != runs[1] || runs[2] != runs[3] || runs[0] == runs[2] {
		t.Fatal("expected one fresh Run per program evaluation")
	}
}

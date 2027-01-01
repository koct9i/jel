package plan_test

import (
	"context"
	"errors"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func TestReflectionPreservesArgumentEvaluation(t *testing.T) {
	calls := 0
	failure := errors.New("argument failed")
	registry, err := (exec.Registry{}).WithIntrinsics(
		exec.Intrinsic{Name: "test.read", Func: lang.FuncValue{
			Signature: types.Signature(nil, types.IntType),
			Apply: func(*lang.Run, any, []any) (any, error) {
				calls++
				return int64(3), nil
			},
		}},
		exec.Intrinsic{Name: "test.fail", Func: lang.FuncValue{
			Signature: types.Signature(nil, types.IntType),
			Apply:     func(*lang.Run, any, []any) (any, error) { return nil, failure },
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	for _, source := range []string{`type("test.read"())`, `$reflect:=type; $reflect(int("test.read"()))`} {
		before := calls
		p := compilePlan(t, c, parse(t, source), types.NeverType)
		if !hasIntrinsic(p.Root(), "TypeOf") {
			t.Fatal("reflection lost its executable intrinsic")
		}
		p = reloadProgram(t, c, p, types.NeverType, nil)
		if calls != before {
			t.Fatal("compilation evaluated the argument")
		}
		for range 2 {
			if got, err := p.Eval(nil, nil); err != nil || got != types.IntType {
				t.Fatal(source, got, err)
			}
		}
		if calls != before+2 {
			t.Fatal("argument was not evaluated exactly once", calls-before)
		}
	}
	p := compilePlan(t, c, parse(t, `type("test.fail"())`), types.NeverType)
	if _, err := p.Eval(nil, nil); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestReflectionReadsStoredScalarAtEvaluation(t *testing.T) {
	reads := 0
	value, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) {
		reads++
		return 3, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: exec.Registry{}}
	names := map[string]types.Type{"value": types.IntType}
	p, err := c.Compile(parse(t, `type($value)`), types.NeverType, names)
	if err != nil {
		t.Fatal(err)
	}
	p = reloadProgram(t, c, p, types.NeverType, names)
	if reads != 0 {
		t.Fatal("compilation read the stored scalar")
	}
	if got, err := p.Eval(nil, types.Record{"value": value}); err != nil || got != types.IntType || reads != 1 {
		t.Fatal(got, err, reads)
	}
}

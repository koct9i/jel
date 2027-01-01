package plan_test

import (
	"context"
	"errors"
	"testing"

	"github.com/koct9i/jel/plan"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestScalarExpressions(t *testing.T) {
	ctx := t.Context()
	calls := 0
	age, err := generated.NewScalar(types.IntType, func(got context.Context) (int64, error) {
		if got != ctx {
			t.Fatal("lost evaluation context")
		}
		calls++
		return 19, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	minimum, err := memory.NewScalar(types.IntType, int64(18))
	if err != nil {
		t.Fatal(err)
	}
	row := types.RecordOf(map[string]types.Type{"age": types.IntType})
	for _, tc := range []struct {
		source string
		schema types.Type
		input  any
	}{
		{"$ >= $minimum", types.IntType, age},
		{"$.age >= $minimum", row, expr.Record{"age": age}},
		{"$ >= $minimum", types.IntType, store.WrapScalar(age)},
	} {
		p, err := plan.Compile(parse(t, tc.source), tc.schema, map[string]expr.Type{"minimum": types.IntType}, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		before := calls
		got, err := p.EvalContext(ctx, tc.input, expr.Record{"minimum": minimum})
		if err != nil || got != true || calls != before+1 {
			t.Fatal(got, err, calls)
		}
	}
}

func TestScalarShortCircuit(t *testing.T) {
	failure := errors.New("read failed")
	calls := 0
	flag, err := generated.NewScalar(types.BoolType, func(context.Context) (bool, error) {
		calls++
		return false, failure
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(parse(t, "$ and $flag"), types.BoolType, map[string]expr.Type{"flag": types.BoolType}, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	vars := expr.Record{"flag": flag}
	if got, err := p.Eval(false, vars); err != nil || got != false || calls != 0 {
		t.Fatal(got, err, calls)
	}
	if _, err := p.Eval(true, vars); !errors.Is(err, failure) || calls != 1 {
		t.Fatal(err, calls)
	}
}

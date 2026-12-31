package exec_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func lookup(t *testing.T, op exec.Op, args ...types.Type) *exec.Executor {
	t.Helper()
	e, err := exec.Lookup(op, args...)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLookup(t *testing.T) {
	i, b, s := types.IntType, types.BoolType, types.StringType
	a := types.ArrayOf(i)
	v := types.Array{int64(2), int64(5)}
	for _, tc := range []struct {
		op     exec.Op
		args   []types.Type
		result types.Type
		input  []any
		want   any
	}{
		{lang.OpSub, []types.Type{i}, i, []any{int64(3)}, int64(-3)},
		{lang.OpSub, []types.Type{i, i}, i, []any{int64(3), int64(2)}, int64(1)},
		{lang.OpLt, []types.Type{s, s}, b, []any{"a", "b"}, true},
		{lang.OpNot, []types.Type{b}, b, []any{true}, false},
		{lang.OpEq, []types.Type{types.NullType, types.NullType}, b, []any{nil, nil}, true},
		{lang.OpSub, []types.Type{a}, a, []any{v}, types.Array{int64(-2), int64(-5)}},
		{lang.OpSub, []types.Type{a, i}, a, []any{v, int64(1)}, types.Array{int64(1), int64(4)}},
		{lang.OpSub, []types.Type{i, a}, a, []any{int64(1), v}, types.Array{int64(-1), int64(-4)}},
		{lang.OpEq, []types.Type{a, a}, types.ArrayOf(b), []any{v, v}, types.Array{true, true}},
		{lang.OpAdd, []types.Type{types.ArrayOf(types.NeverType), i}, a, []any{types.Array{}, int64(1)}, types.Array{}},
	} {
		e := lookup(t, tc.op, tc.args...)
		if !e.Type().Equal(tc.result) {
			t.Errorf("%s %v got %s, want %s", tc.op, tc.args, e.Type(), tc.result)
		}
		got, err := e.Eval(t.Context(), tc.input...)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %v got %v, %v, want %v", tc.op, tc.input, got, err, tc.want)
		}
	}
}

func TestLookupRejectsUnsupportedSignatures(t *testing.T) {
	i := types.IntType
	id := types.Nominal("ID", i)
	for _, tc := range []struct {
		op   exec.Op
		args []types.Type
	}{
		{lang.OpAdd, nil}, {lang.OpAdd, []types.Type{i}}, {lang.OpAdd, []types.Type{i, i, i}},
		{types.OperatorOf("?"), []types.Type{i, i}}, {types.OperatorOf("?"), []types.Type{i}},
		{lang.OpAdd, []types.Type{i, types.StringType}}, {lang.OpAdd, []types.Type{id, id}},
		{lang.OpSub, []types.Type{types.UnresolvedType}}, {lang.OpAnd, []types.Type{i, i}},
		{lang.OpMul, []types.Type{types.ArrayOf(types.ArrayOf(i)), i}},
		{lang.OpFilter, []types.Type{types.ArrayOf(i), i}},
	} {
		if got, err := exec.Lookup(tc.op, tc.args...); err == nil || got != nil {
			t.Errorf("accepted %s %v", tc.op, tc.args)
		}
	}
}

func TestExecutorReuse(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e := lookup(t, lang.OpDiv, types.IntType, types.IntType)
	if _, err := e.Eval(ctx, int64(6), int64(2)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, args := range [][]any{{int64(1)}, {int64(1), int64(0)}, {int64(1), "2"}} {
		if v, err := e.Eval(t.Context(), args...); err == nil || v != nil {
			t.Fatal(args, v, err)
		}
	}
	if v, err := e.Eval(t.Context(), int64(6), int64(2)); err != nil || v != int64(3) {
		t.Fatal(v, err)
	}
}

func TestLogicalOperands(t *testing.T) {
	calls := 0
	failure := errors.New("right operand failed")
	right := func() (any, error) {
		calls++
		return nil, failure
	}
	s, err := generated.NewScalar(types.BoolType, func(context.Context) (bool, error) {
		calls++
		return false, failure
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []exec.Op{lang.OpAnd, lang.OpOr} {
		e := lookup(t, op, types.BoolType, types.BoolType)
		stop := op == lang.OpOr
		for _, operand := range []any{right, s} {
			calls = 0
			if v, err := e.Eval(t.Context(), stop, operand); err != nil || v != stop || calls != 0 {
				t.Fatal(op, v, err, calls)
			}
			if v, err := e.Eval(t.Context(), !stop, operand); !errors.Is(err, failure) || v != nil || calls != 1 {
				t.Fatal(op, v, err, calls)
			}
		}
	}
}

func TestNavigation(t *testing.T) {
	ctx := t.Context()
	row := types.RecordOf(map[string]types.Type{"age": types.IntType})
	field, err := exec.LookupField(types.ArrayOf(row), "age")
	if err != nil {
		t.Fatal(err)
	}
	ages, err := field.Eval(ctx, types.Array{types.Record{"age": int64(18)}, types.Record{"age": int64(15)}})
	if err != nil {
		t.Fatal(err)
	}
	filter := lookup(t, lang.OpFilter, field.Type(), types.BoolType)
	adults, err := filter.Eval(ctx, ages, func(v any) (any, error) { return v.(int64) >= 18, nil })
	if err != nil {
		t.Fatal(err)
	}
	project := lookup(t, lang.OpProject, filter.Type(), types.StringType)
	got, err := project.Eval(ctx, adults, func(any) (any, error) { return "adult", nil })
	if err != nil || !project.Type().Equal(types.ArrayOf(types.StringType)) || !reflect.DeepEqual(got, types.Array{"adult"}) {
		t.Fatal(got, err, project.Type())
	}
}

func TestUnsupportedBuiltinDeclaration(t *testing.T) {
	for _, args := range [][]types.Type{nil, {types.IntType}} {
		operator := types.NewOperator(types.OperatorDefinition{Name: "Custom", Source: "custom", Arity: len(args), Callable: true, Builtin: true})
		if _, err := (exec.Registry{}).Checker().Resolve(operator, args...); err == nil {
			t.Fatal("builtin metadata supplied an implementation for an undeclared builtin")
		}
	}
}

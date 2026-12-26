package exec_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func lookup(t *testing.T, op string, args ...types.Type) *exec.Executor {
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
		op     string
		args   []types.Type
		result types.Type
		input  []any
		want   any
	}{
		{"-", []types.Type{i}, i, []any{int64(3)}, int64(-3)},
		{"-", []types.Type{i, i}, i, []any{int64(3), int64(2)}, int64(1)},
		{"<", []types.Type{s, s}, b, []any{"a", "b"}, true},
		{"@not", []types.Type{b}, b, []any{true}, false},
		{"=", []types.Type{types.NullType, types.NullType}, b, []any{nil, nil}, true},
		{"-", []types.Type{a}, a, []any{v}, types.Array{int64(-2), int64(-5)}},
		{"-", []types.Type{a, i}, a, []any{v, int64(1)}, types.Array{int64(1), int64(4)}},
		{"-", []types.Type{i, a}, a, []any{int64(1), v}, types.Array{int64(-1), int64(-4)}},
		{"=", []types.Type{a, a}, types.ArrayOf(b), []any{v, v}, types.Array{true, true}},
		{"+", []types.Type{types.ArrayOf(types.NeverType), i}, a, []any{types.Array{}, int64(1)}, types.Array{}},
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
		op   string
		args []types.Type
	}{
		{"+", nil}, {"+", []types.Type{i}}, {"+", []types.Type{i, i, i}},
		{"?", []types.Type{i, i}}, {"?", []types.Type{i}},
		{"+", []types.Type{i, types.StringType}}, {"+", []types.Type{id, id}},
		{"-", []types.Type{types.UnresolvedType}}, {"@and", []types.Type{i, i}},
		{"*", []types.Type{types.ArrayOf(types.ArrayOf(i)), i}},
		{"[]", []types.Type{types.ArrayOf(i), i}},
	} {
		if got, err := exec.Lookup(tc.op, tc.args...); err == nil || got != nil {
			t.Errorf("accepted %s %v", tc.op, tc.args)
		}
	}
}

func TestExecutorReuse(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e := lookup(t, "/", types.IntType, types.IntType)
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
	for _, op := range []string{"@and", "@or"} {
		e := lookup(t, op, types.BoolType, types.BoolType)
		stop := op == "@or"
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
	filter := lookup(t, "[]", field.Type(), types.BoolType)
	adults, err := filter.Eval(ctx, ages, func(v any) (any, error) { return v.(int64) >= 18, nil })
	if err != nil {
		t.Fatal(err)
	}
	project := lookup(t, ".()", filter.Type(), types.StringType)
	got, err := project.Eval(ctx, adults, func(any) (any, error) { return "adult", nil })
	if err != nil || !project.Type().Equal(types.ArrayOf(types.StringType)) || !reflect.DeepEqual(got, types.Array{"adult"}) {
		t.Fatal(got, err, project.Type())
	}
}

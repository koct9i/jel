package exec_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func lookup(t *testing.T, op lang.Op, args ...types.Type) *exec.Executor {
	t.Helper()
	e, err := exec.LookupWith(code.Registry{}, op, args...)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLookup(t *testing.T) {
	i, b, s := types.IntType, types.BoolType, types.StrType
	a := types.ListOf(i)
	v := types.List{int64(2), int64(5)}
	for _, tc := range []struct {
		op     lang.Op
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
		{lang.OpSub, []types.Type{a}, a, []any{v}, types.List{int64(-2), int64(-5)}},
		{lang.OpSub, []types.Type{a, i}, a, []any{v, int64(1)}, types.List{int64(1), int64(4)}},
		{lang.OpSub, []types.Type{i, a}, a, []any{int64(1), v}, types.List{int64(-1), int64(-4)}},
		{lang.OpEq, []types.Type{a, a}, types.ListOf(b), []any{v, v}, types.List{true, true}},
		{lang.OpAdd, []types.Type{types.ListOf(types.IntType), i}, a, []any{types.List{}, int64(1)}, types.List{}},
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
		op   lang.Op
		args []types.Type
	}{
		{lang.OpAdd, nil}, {lang.OpAdd, []types.Type{i}}, {lang.OpAdd, []types.Type{i, i, i}},
		{types.OperatorOf("?"), []types.Type{i, i}}, {types.OperatorOf("?"), []types.Type{i}},
		{lang.OpAdd, []types.Type{i, types.StrType}}, {lang.OpAdd, []types.Type{id, id}},
		{lang.OpSub, []types.Type{types.UnresolvedType}}, {lang.OpAnd, []types.Type{i, i}},
		{lang.OpMul, []types.Type{types.ListOf(types.ListOf(i)), i}},
		{lang.OpFilter, []types.Type{types.ListOf(i), i}},
	} {
		if got, err := exec.LookupWith(code.Registry{}, tc.op, tc.args...); err == nil || got != nil {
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

func TestFuncExecutor(t *testing.T) {
	type contextKey struct{}
	calls := 0
	var observedRun *lang.Run
	signature := types.Signature([]types.Type{types.IntType}, types.IntType)
	fn := lang.FuncValue{Signature: signature, Apply: func(run *lang.Run, callee any, args []any) (any, error) {
		calls++
		observedRun = run
		if !callee.(lang.FuncValue).Signature.Equal(signature) {
			t.Fatal("lost the callable signature")
		}
		return args[0].(int64) + run.Context.Value(contextKey{}).(int64), nil
	}}
	e, err := exec.New(fn)
	if err != nil || e == nil {
		t.Fatal(e, err)
	}
	if !e.Type().Equal(types.IntType) {
		t.Fatal("unexpected function metadata", e.Type())
	}
	for _, offset := range []int64{2, 5} {
		ctx := context.WithValue(t.Context(), contextKey{}, offset)
		got, err := e.Eval(ctx, int64(3))
		if err != nil || got != int64(3)+offset {
			t.Fatal(got, err)
		}
	}
	run := &lang.Run{Context: context.WithValue(t.Context(), contextKey{}, int64(7))}
	if got, err := e.EvalRun(run, int64(3)); err != nil || got != int64(10) || observedRun != run {
		t.Fatal(got, err, observedRun)
	}
	if _, err := e.Eval(run.Context); err == nil {
		t.Fatal("accepted a missing operand")
	}
	ctx, cancel := context.WithCancel(run.Context)
	cancel()
	if _, err := e.Eval(ctx, int64(3)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatal("invoked the function with invalid arguments or a canceled context", calls)
	}
}

func TestNewRejectsUnpreparedFuncs(t *testing.T) {
	fn := lang.FuncValue{Signature: types.Signature(nil, types.IntType), Apply: func(*lang.Run, any, []any) (any, error) {
		t.Fatal("executed a function during validation")
		return nil, nil
	}}
	for _, invalid := range []lang.FuncValue{
		{}, {Signature: fn.Signature}, {Apply: fn.Apply},
		{Signature: new(types.FuncType), Apply: fn.Apply},
	} {
		if e, err := exec.New(invalid); err == nil || e != nil {
			t.Fatal("accepted an unprepared function", e, err)
		}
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
	for _, op := range []lang.Op{lang.OpAnd, lang.OpOr} {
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
	fn, err := code.LookupField(types.ListOf(row), "age")
	if err != nil {
		t.Fatal(err)
	}
	field, err := exec.New(fn)
	if err != nil {
		t.Fatal(err)
	}
	ages, err := field.Eval(ctx, types.List{types.Record{"age": int64(18)}, types.Record{"age": int64(15)}})
	if err != nil {
		t.Fatal(err)
	}
	filter := lookup(t, lang.OpFilter, field.Type(), types.BoolType)
	adults, err := filter.Eval(ctx, ages, func(v any) (any, error) { return v.(int64) >= 18, nil })
	if err != nil {
		t.Fatal(err)
	}
	project := lookup(t, lang.OpProject, filter.Type(), types.StrType)
	got, err := project.Eval(ctx, adults, func(any) (any, error) { return "adult", nil })
	if err != nil || !project.Type().Equal(types.ListOf(types.StrType)) || !reflect.DeepEqual(got, types.List{"adult"}) {
		t.Fatal(got, err, project.Type())
	}
}

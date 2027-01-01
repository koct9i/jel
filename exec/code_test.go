package exec_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestDuplicateSignatures(t *testing.T) {
	i, f := types.IntNative, types.FloatNative
	a := exec.Binary(i, f, f, func(x int64, y float64) float64 { return float64(x) + y })
	b := exec.Binary(i, f, i, func(int64, float64) int64 { return 0 })
	for _, pair := range [][]exec.Overload{{a, b}, {a, a}} {
		if _, err := exec.NewRegistry(map[exec.Op]exec.Operation{lang.OpAdd: {Overloads: pair}}); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatal(err)
		}
	}
	a.Left = types.ArrayOf(types.IntType)
	b.Left = types.ArrayOf(types.IntType)
	if _, err := exec.NewRegistry(map[exec.Op]exec.Operation{lang.OpAdd: {Overloads: []exec.Overload{a, b}}}); err == nil {
		t.Fatal("accepted structurally identical input types")
	}
}

func TestNativeAndRegistrySnapshot(t *testing.T) {
	id := types.IntNative.Nominal("ID")
	offset := exec.Binary(id, types.IntNative, id, func(x, y int64) int64 { return x + y })
	ops := exec.Builtins()
	add := ops[lang.OpAdd]
	add.Overloads = append(add.Overloads, offset)
	add.Rules = []exec.Rule{func(*exec.Checker, exec.Op, types.Type, types.Type) (*exec.Code, error) {
		return nil, errors.New("rule reached")
	}}
	ops[lang.OpAdd] = add
	reg := must(exec.NewRegistry(ops))
	add.Overloads[len(add.Overloads)-1].Eval = nil
	add.Rules[0] = nil
	delete(ops, lang.OpAdd)
	k := must(reg.Resolve(lang.OpAdd, id.Type(), types.IntType))
	if k.Form != "native" || k.Result != id.Type() || must(k.Eval(&exec.Run{Context: t.Context()}, int64(2), int64(3))) != int64(5) {
		t.Fatal(k)
	}
	if _, err := reg.Resolve(lang.OpAdd, types.Nominal("ID", types.IntType), types.IntType); err == nil || !strings.Contains(err.Error(), "rule reached") {
		t.Fatal(err)
	}
	if _, err := exec.Lookup(lang.OpAdd, id.Type(), types.IntType); err == nil {
		t.Fatal("host overload leaked to built-ins")
	}
}

// A host can represent fixed matrix shapes using existing tuple descriptors.
func matrix(rows, cols int) types.Type {
	repeat := func(n int, t types.Type) types.Type {
		args := make([]types.Type, n)
		for i := range args {
			args[i] = t
		}
		return types.TupleOf(args...)
	}
	return repeat(rows, repeat(cols, types.FloatType))
}

func matrixRule(_ *exec.Checker, op exec.Op, a, b types.Type) (*exec.Code, error) {
	if a.Kind() != types.KindTuple || b.Kind() != types.KindTuple {
		return nil, nil
	}
	inner, rows := len(a.Args()[0].Args()), len(b.Args())
	if inner != rows {
		return nil, fmt.Errorf("inner dimensions %d and %d", inner, rows)
	}
	out := matrix(len(a.Args()), len(b.Args()[0].Args()))
	return &exec.Code{Op: op, Form: "matrix.mul", Overload: exec.Overload{
		Left: a, Right: b, Result: out, Eval: func(*exec.Run, any, any) (any, error) { panic("empty map read a value") },
	}}, nil
}

func TestRuleResolution(t *testing.T) {
	registry := func(rules ...exec.Rule) exec.Registry {
		return must(exec.NewRegistry(map[exec.Op]exec.Operation{lang.OpMul: {Rules: rules, Lift: exec.LiftExact}}))
	}
	reg := registry(matrixRule)
	a, b, bad := matrix(3, 4), matrix(4, 5), matrix(6, 5)
	host := types.Nominal("Host", types.StringType)
	m := types.MapOf(host, a)
	for _, left := range []types.Type{a, m} {
		if _, err := reg.Resolve(lang.OpMul, left, bad); err == nil || !strings.Contains(err.Error(), "inner dimensions 4 and 6") {
			t.Fatal(err)
		}
	}
	if _, err := registry(matrixRule, matrixRule).Resolve(lang.OpMul, a, b); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
	e := must(reg.Lookup(lang.OpMul, m, b))
	k := e.Code()
	if k.Form != "map.left" || k.Child.Form != "matrix.mul" || !k.Result.Equal(types.MapOf(host, matrix(3, 5))) {
		t.Fatal(k)
	}
	empty := must(memory.NewMap[string, types.Tuple](m, nil))
	row := types.Tuple{0.0, 0.0, 0.0, 0.0, 0.0}
	result := must(e.Eval(t.Context(), empty, types.Tuple{row, row, row, row})).(store.SizedMap[any, any])
	if must(result.Len(t.Context())) != 0 || !result.Type().Equal(k.Result) {
		t.Fatal(result.Type())
	}
}

func TestMapScale(t *testing.T) {
	ctx := t.Context()
	host := types.Nominal("Host", types.StringType)
	m := types.MapOf(host, types.DurationType)
	for _, entries := range [][]store.Entry[string, time.Duration]{nil, {{Key: "a", Value: 2 * time.Second}}} {
		src := must(memory.NewMap(m, entries))
		for _, reverse := range []bool{true, false} {
			calls := 0
			count := must(generated.NewScalar(types.IntType, func(context.Context) (int64, error) { calls++; return 3, nil }))
			var x, y store.Value = src, count
			form := "map.left"
			if reverse {
				x, y = y, x
				form = "map.right"
			}
			e := lookup(t, lang.OpMul, x.Type(), y.Type())
			k := e.Code()
			if k.Op != lang.OpMul || k.Form != form || k.Child.Form != "native" || !k.Result.Equal(m) || k.Result.Key() != host {
				t.Fatal(k)
			}
			out := must(e.Eval(ctx, x, y)).(store.SizedMap[any, any])
			if !out.Type().Equal(m) || must(out.Len(ctx)) != len(entries) || calls != 1 {
				t.Fatal(out.Type(), calls)
			}
			if len(entries) > 0 {
				v, ok := must(out.Lookup(ctx, "a")).Get()
				if !ok || v != 6*time.Second {
					t.Fatal(v, ok)
				}
			}
		}
	}
	if _, err := exec.Lookup(lang.OpDiv, types.IntType, types.DurationType); err == nil {
		t.Fatal("accepted reverse division")
	}
	e := lookup(t, lang.OpDiv, types.DurationType, types.IntType)
	if got := must(e.Eval(ctx, 5*time.Second, int64(2))); got != 2500*time.Millisecond {
		t.Fatal(got)
	}
	if _, err := lookup(t, lang.OpMul, types.DurationType, types.IntType).Eval(ctx, time.Duration(math.MaxInt64), int64(2)); err == nil {
		t.Fatal("duration overflow")
	}
}

func TestExactSupport(t *testing.T) {
	ctx := t.Context()
	host := types.Nominal("Host", types.StringType)
	left := types.MapOf(host, types.IntType)
	right := types.MapOf(host, types.FloatType)
	e := lookup(t, lang.OpSub, left, right)
	if k := e.Code(); k.Form != "map.zipExact" || k.Child.Left != types.IntType || k.Child.Right != types.FloatType || !e.Type().Equal(right) {
		t.Fatal(k)
	}
	calls := 0
	a := must(generated.NewMap(left, []string{"x", "y"}, func(context.Context, string) (int64, error) { calls++; return 3, nil }))
	for _, tc := range []struct {
		keys  []string
		match bool
	}{
		{[]string{"x"}, false},
		{[]string{"x", "z"}, false},
		{[]string{"x", "y", "z"}, false},
		{[]string{"x", "y"}, true},
		{[]string{"y", "x"}, true},
	} {
		calls = 0
		b := must(generated.NewMap(right, tc.keys, func(_ context.Context, key string) (float64, error) {
			calls++
			if key == "x" {
				return .5, nil
			}
			return 1.5, nil
		}))
		v, err := e.Eval(ctx, a, b)
		if !tc.match {
			if !errors.Is(err, memory.ErrSupportMismatch) || v != nil || calls != 0 {
				t.Fatal(tc.keys, v, err, calls)
			}
			continue
		}
		if err != nil || calls != 4 {
			t.Fatal(err, calls)
		}
		out := v.(store.Map[any, any])
		for key, want := range map[string]float64{"x": 2.5, "y": 1.5} {
			got, ok := must(out.Lookup(ctx, key)).Get()
			if !ok || got != want {
				t.Fatal(key, got, ok)
			}
		}
	}
	other := types.MapOf(types.Nominal("Host", types.StringType), types.FloatType)
	if _, err := exec.Lookup(lang.OpAdd, left, other); err == nil {
		t.Fatal("aligned distinct nominal domains")
	}
	foreign := must(memory.NewMap[string, float64](other, nil))
	if _, err := lookup(t, lang.OpAdd, right, types.IntType).Eval(ctx, foreign, int64(1)); err == nil {
		t.Fatal("relabeled keys from a different nominal domain")
	}
	if _, err := exec.Lookup(lang.OpAdd, types.MapOf(host, left), types.IntType); err == nil {
		t.Fatal("lifted two map layers")
	}
}

func TestExactCompositeKeysAndTraversalOnly(t *testing.T) {
	key := types.RecordOf(map[string]types.Type{"t": types.TimestampType})
	schema := types.MapOf(key, types.IntType)
	now := time.Now()
	a := must(memory.NewMap(schema, []store.Entry[types.Record, int64]{{Key: types.Record{"t": now}, Value: 4}}))
	b := must(memory.NewMap(schema, []store.Entry[map[string]any, int64]{{Key: map[string]any{"t": now.UTC()}, Value: 7}}))
	stream := struct {
		store.Collection[map[string]any, int64]
	}{b}
	for _, right := range []any{b, store.Wrap(stream)} {
		e := lookup(t, lang.OpAdd, schema, schema)
		got := must(e.Eval(t.Context(), a, right)).(store.Map[any, any])
		v, ok := must(got.Lookup(t.Context(), types.Record{"t": now})).Get()
		if !ok || v != int64(11) {
			t.Fatal(v, ok)
		}
	}
}

func TestMixedMapCodes(t *testing.T) {
	ctx := t.Context()
	m := types.MapOf(types.StringType, types.IntType)
	input := must(memory.NewMap(m, []store.Entry[string, int64]{
		{Key: "big", Value: 9007199254740993}, {Key: "small", Value: 3},
	}))
	gt := lookup(t, exec.OpGt, m, types.FloatType)
	if !gt.Type().Equal(types.MapOf(types.StringType, types.BoolType)) {
		t.Fatal(gt.Type())
	}
	result := must(gt.Eval(ctx, input, 9007199254740992.0)).(store.Map[any, any])
	if v, ok := must(result.Lookup(ctx, "big")).Get(); !ok || v != true {
		t.Fatal(v, ok)
	}
	sub := lookup(t, exec.OpSub, types.FloatType, m)
	result = must(sub.Eval(ctx, 0.5, input)).(store.Map[any, any])
	if v, ok := must(result.Lookup(ctx, "small")).Get(); !ok || v != -2.5 {
		t.Fatal(v, ok)
	}
	result = must(sub.Eval(ctx, 9007199254740992.0, input)).(store.Map[any, any])
	if v, ok := must(result.Lookup(ctx, "big")).Get(); !ok || v != 0.0 {
		t.Fatal(v, ok)
	}
}

func TestLiftPolicyAndRulePrecedence(t *testing.T) {
	i := types.IntNative
	m := types.MapOf(types.StringType, i.Type())
	op := exec.Operation{Overloads: []exec.Overload{exec.Binary(i, i, i, func(a, b int64) int64 { return a + b })}}
	reg := must(exec.NewRegistry(map[exec.Op]exec.Operation{lang.OpAdd: op}))
	if _, err := reg.Resolve(lang.OpAdd, m, i.Type()); err == nil {
		t.Fatal("lifted without permission")
	}
	op.Lift = exec.LiftExact
	op.Rules = []exec.Rule{func(_ *exec.Checker, op exec.Op, a, b types.Type) (*exec.Code, error) {
		if !a.Equal(m) {
			return nil, nil
		}
		return &exec.Code{Op: op, Form: "custom", Overload: exec.Overload{
			Left: a, Right: b, Result: i.Type(), Eval: func(*exec.Run, any, any) (any, error) { return int64(12), nil },
		}}, nil
	}}
	reg = must(exec.NewRegistry(map[exec.Op]exec.Operation{lang.OpAdd: op}))
	k := must(reg.Resolve(lang.OpAdd, m, i.Type()))
	if k.Form != "custom" || k.Child != nil || k.Result != i.Type() {
		t.Fatal(k)
	}
}

func TestFusionUsesPrivateEngineFacts(t *testing.T) {
	c := exec.Registry{}.Checker()
	inner := must(c.Resolve(lang.OpMul, types.ArrayOf(types.IntType), types.IntType))
	outer := must(c.Resolve(lang.OpGt, inner.Result, types.IntType))
	if c.Fusion("array.compare", outer, inner) == nil {
		t.Fatal("lost the generated traversal facts")
	}
	other := exec.Registry{}.Checker()
	if other.Fusion("array.compare", outer, inner) != nil || c.Fusion("array.compare", outer.Clone(), inner.Clone()) != nil {
		t.Fatal("accepted code without facts in this engine session")
	}
}

func TestOperatorPointerDispatch(t *testing.T) {
	declared := types.OperatorOf("DeclaredOffset")
	alias := declared
	overload := exec.Binary(types.IntNative, types.IntNative, types.IntNative, func(a, b int64) int64 { return a + b })
	reg := must(exec.NewRegistry(map[exec.Op]exec.Operation{declared: {Overloads: []exec.Overload{overload}, Lift: exec.LiftExact}}))
	checker := reg.Checker()
	code := must(checker.Resolve(alias, types.IntType, types.IntType))
	if code.Op != declared || code.Callable != declared || code != must(checker.Resolve(declared, types.IntType, types.IntType)) {
		t.Fatal("aliases did not reuse the registered pointer", code)
	}
	if got := must(code.Invoke(&exec.Run{Context: t.Context()}, exec.OperatorValue{Op: alias}, int64(2), int64(3))); got != int64(5) {
		t.Fatal(got)
	}
	lifted := must(checker.Resolve(alias, types.ArrayOf(types.IntType), types.IntType))
	if lifted.Op != declared || lifted.Child.Op != declared {
		t.Fatal("lifted operation lost the declared pointer")
	}
	p := must(checker.Partial(alias, types.BlankType, types.IntType))
	partial := must(checker.Resolve(p, types.IntType))
	if partial.Op != declared || partial.Child.Op != declared {
		t.Fatal("partial operation lost the declared pointer")
	}
	e := must(reg.Lookup(alias, types.IntType, types.IntType))
	if got := must(e.Eval(t.Context(), int64(3), int64(4))); got != int64(7) {
		t.Fatal(got)
	}

	other := types.OperatorOf(declared.Name())
	if _, err := checker.Resolve(other, types.IntType, types.IntType); err == nil {
		t.Fatal("same name resolved to another declaration")
	}
	if _, err := exec.NewRegistry(map[exec.Op]exec.Operation{declared: {Overloads: []exec.Overload{overload}}, other: {Overloads: []exec.Overload{overload}}}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal("accepted ambiguous intrinsic names", err)
	}
	if _, err := exec.NewRegistry(map[exec.Op]exec.Operation{nil: {}}); err == nil {
		t.Fatal("accepted a nil operator")
	}
}

package plan_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/koct9i/jel/plan"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func TestOperators(t *testing.T) {
	for _, tc := range []struct{ source, typ, want string }{
		{`1 + 2 * 3 - 4`, "Int", "3"},
		{`-7 / 3`, "Int", "-2"},
		{`7 / 2.0`, "Float", "3.5"},
		{`7.0 / 2`, "Float", "3.5"},
		{`-5.5 % 2`, "Float", "-1.5"},
		{`1e2 - 2 * 0.5`, "Float", "99"},
		{`-(1.25) : Float`, "Float", "-1.25"},
		{`-0`, "Float", "-0"},
		{`2.5 > 2 and 2 < 2.5 and 1.0 = 1`, "Bool", "true"},
		{`[1,2,3] * 0.5`, "Array<Float>", "[0.5,1,1.5]"},
		{`2 - [1.25, 2.75]`, "Array<Float>", "[0.75,-0.75]"},
		{`[1,2] + [0.5,1.5]`, "Array<Float>", "[1.5,3.5]"},
		{`[1.0,2.5] = [1,2]`, "Array<Bool>", "[true,false]"},
		{`[1,2,3][$ > 1.5].($ / 2.0)`, "Array<Float>", "[1,1.5]"},
		{`-[1.0,2.25]`, "Array<Float>", "[-1,-2.25]"},
		{`-7 % 3`, "Int", "-1"},
		{`-9223372036854775808 % -1`, "Int", "0"},
		{`-9223372036854775808 * 1`, "Int", "-9223372036854775808"},
		{`2 <= 2 and 3 > 2 and 1 != 2`, "Bool", "true"},
		{`"a" < "b" and "c" = "c"`, "Bool", "true"},
		{`false != true and null = null`, "Bool", "true"},
		{`true or 1 / 0 > 0`, "Bool", "true"},
		{`[1,2,3,4][$ % 2 = 0].($ * $)`, "Array<Int>", "[4,16]"},
		{`10 - [1,2,3] * [3,4,5]`, "Array<Int>", "[7,2,-5]"},
		{`[9,6] / [3,2]`, "Array<Int>", "[3,3]"},
		{`[1,2,3] + 2`, "Array<Int>", "[3,4,5]"},
		{`-([1,2] - 2)`, "Array<Int>", "[1,0]"},
		{`["abc","xyz"] >= "b"`, "Array<Bool>", "[false,true]"},
		{`not ([1,2] < 2)`, "Array<Bool>", "[false,true]"},
		{`[true,false] = false`, "Array<Bool>", "[false,true]"},
		{`[null] != null`, "Array<Bool>", "[false]"},
		{`[] + 1`, "Array<Int>", "[]"},
		{`([] : Array<Int>) >= []`, "Array<Bool>", "[]"},
		{`[[1,2],[3]].($ * 2)`, "Array<Array<Int>>", "[[2,4],[6]]"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tree := parse(t, tc.source)
			for _, input := range []*expr.Tree{tree, decode(t, canonical(t, tree))} {
				p, err := plan.Compile(input, types.NeverType, nil, exec.Registry{})
				if err != nil {
					t.Fatal(err)
				}
				if p.Type().String() != tc.typ {
					t.Fatalf("got %s, want %s", p.Type(), tc.typ)
				}
				v, err := p.Eval(nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				if got, err := json.Marshal(v); err != nil || string(got) != tc.want {
					t.Fatalf("got %s, %v, want %s", got, err, tc.want)
				}
			}
		})
	}
}

func TestOperatorErrors(t *testing.T) {
	for _, source := range []string{`1 = "1"`, `"a" + "b"`, `true < false`, `[1,"2"] * 3`, `[[1]] + 2`, `[1,2][[true,false]]`} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{}); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
	for _, tc := range []struct{ source, want string }{
		{"9223372036854775807 + 1", "overflows Int"},
		{"-9223372036854775808 + -1", "overflows Int"},
		{"-9223372036854775808 - 1", "overflows Int"},
		{"9223372036854775807 - -1", "overflows Int"},
		{"-9223372036854775808 * -1", "overflows Int"},
		{"-1 * -9223372036854775808", "overflows Int"},
		{"3037000500 * 3037000500", "overflows Int"},
		{"-9223372036854775808 / -1", "overflows Int"},
		{"1 / 0", "division by zero"},
		{"1 / -0.0", "division by zero"},
		{"1.5 % 0", "remainder by zero"},
		{"1e308 * 2", "non-finite Float result"},
		{"1 % 0", "remainder by zero"},
		{"[1,2] + [1]", "array lengths differ"},
		{"[1] - [2,3]", "array lengths differ"},
		{"1 / [1,0,2]", "Array index 1"},
	} {
		p, err := plan.Compile(parse(t, tc.source), types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.Eval(nil, nil); got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s returned %v, %v, want %q", tc.source, got, err, tc.want)
		}
	}
}

func TestStoredArrayOperators(t *testing.T) {
	ctx := t.Context()
	schema := types.ArrayOf(types.IntType)
	calls := 0
	a, err := generated.NewArray(schema, 3, func(got context.Context, i int) (int64, error) {
		if got != ctx {
			t.Fatal("lost context")
		}
		calls++
		return int64(i + 1), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		source string
		reads  int
	}{
		{"$ * 2", 3}, {"$ + $", 6}, {"[3,6,9] - $", 3}, {"$ - [-1,-2,-3]", 3},
	} {
		calls = 0
		p, err := plan.Compile(parse(t, tc.source), schema, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.EvalContext(ctx, a, nil)
		if err != nil {
			t.Fatal(err)
		}
		if calls != tc.reads {
			t.Fatalf("%s made %d reads, want %d", tc.source, calls, tc.reads)
		}
		arr := out.(store.Array[any])
		if !arr.Type().Equal(schema) {
			t.Fatal(arr.Type())
		}
		for i, want := range []int64{2, 4, 6} {
			if got, err := arr.At(ctx, i); err != nil || got != want {
				t.Fatal(tc.source, got, err)
			}
		}
	}
	calls = 0
	p, err := plan.Compile(parse(t, "$ + [1]"), schema, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.EvalContext(ctx, a, nil); err == nil || calls != 0 {
		t.Fatal("length mismatch should fail before reading values")
	}
	if _, err := p.EvalContext(ctx, store.Wrap(a), nil); err == nil || calls != 2 {
		t.Fatal("length mismatch on a traversal-only view should stop at the first extra entry")
	}
	failure := errors.New("read failed")
	right, err := generated.NewArray(schema, 3, func(ctx context.Context, i int) (int64, error) {
		if i == 1 {
			return 0, failure
		}
		return 1, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err = plan.Compile(parse(t, "$ + $right"), schema, map[string]expr.Type{"right": schema}, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	calls = 0
	if got, err := p.EvalContext(ctx, a, expr.Record{"right": right}); got != nil || !errors.Is(err, failure) || calls != 2 {
		t.Fatal(got, err, calls)
	}
}

func TestMixedStoredOperands(t *testing.T) {
	schema := types.ArrayOf(types.IntType)
	a, err := generated.NewArray(schema, 3, func(_ context.Context, i int) (int64, error) {
		return int64(i + 1), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	scale, err := generated.NewScalar(types.FloatType, func(context.Context) (float64, error) {
		calls++
		return 0.5, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(parse(t, "$ * $scale"), schema, map[string]expr.Type{"scale": types.FloatType}, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.EvalContext(t.Context(), a, expr.Record{"scale": scale})
	if err != nil {
		t.Fatal(err)
	}
	out := v.(store.Array[any])
	if !p.Type().Equal(types.ArrayOf(types.FloatType)) || !out.Type().Equal(p.Type()) || calls != 1 {
		t.Fatal(p.Type(), out.Type(), calls)
	}
	for i, want := range []float64{0.5, 1, 1.5} {
		if got, err := out.At(t.Context(), i); err != nil || got != want {
			t.Fatalf("index %d got %v, %v", i, got, err)
		}
	}
}

func TestFloatLiteralSpelling(t *testing.T) {
	tree := parse(t, "1.2500e+1")
	p, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != 12.5 {
		t.Fatal(got, err)
	}
	if wire, err := json.Marshal(p); err != nil || string(wire) != "1.2500e+1" {
		t.Fatal(string(wire), err)
	}
}

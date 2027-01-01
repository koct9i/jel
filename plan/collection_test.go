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

func TestTypedCollectionsInExpressions(t *testing.T) {
	user, root := userSchema()
	arrayType := types.ArrayOf(user)
	mapType := types.MapOf(types.StringType, user)
	var rows []expr.Record
	for _, row := range users()["users"].(expr.Array) {
		rows = append(rows, row.(expr.Record))
	}
	a, err := memory.NewArray(arrayType, rows)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	m, err := generated.NewMap(mapType, []string{"a", "b", "c"}, func(ctx context.Context, key string) (expr.Record, error) {
		calls++
		return rows[key[0]-'a'], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Compile(parse(t, "$.users[$.age >= 18].name"), root, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Eval(expr.Record{"users": a}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := out.(store.Array[any])
	if !names.Type().Equal(types.ArrayOf(types.StringType)) {
		t.Fatal(names.Type())
	}
	for i, want := range []string{"Ada", "Cy"} {
		if got, err := names.At(t.Context(), i); err != nil || got != want {
			t.Fatal(got, err)
		}
	}

	p, err = plan.Compile(parse(t, "$users[$.age >= 18].($.name)"), types.NeverType, map[string]expr.Type{"users": mapType}, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Type().Equal(types.MapOf(types.StringType, types.StringType)) {
		t.Fatal(p.Type())
	}
	out, err = p.EvalContext(t.Context(), nil, expr.Record{"users": store.Wrap(m)})
	if err != nil {
		t.Fatal(err)
	}
	byID := out.(store.Map[any, any])
	if !byID.Type().Equal(p.Type()) || calls != 3 {
		t.Fatalf("type %s, generator calls %d", byID.Type(), calls)
	}
	for key, want := range map[string]string{"a": "Ada", "b": "", "c": "Cy"} {
		opt, err := byID.Lookup(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := opt.Get()
		if ok != (want != "") || (ok && got != want) {
			t.Errorf("%s: %v, %v", key, got, ok)
		}
	}
}

func TestGeneratorEvalContext(t *testing.T) {
	schema := types.ArrayOf(types.IntType)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	a, err := generated.NewArray(schema, 10, func(got context.Context, i int) (int64, error) {
		if got != ctx {
			t.Fatal("generator lost evaluation context")
		}
		calls++
		cancel()
		return int64(i), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	constant, err := plan.Compile(parse(t, "1"), schema, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := constant.EvalContext(ctx, a, nil); err != nil || v != int64(1) || calls != 0 {
		t.Fatalf("read unused input %v, %v", v, err)
	}
	filter, err := plan.Compile(parse(t, "$[$ >= 0]"), schema, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filter.EvalContext(ctx, a, nil); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancellation after %d reads: %v", calls, err)
	}
}

func TestTypeKeyLookupInExpressions(t *testing.T) {
	schema := types.MapOf(types.TypeType, types.StringType)
	signature := types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)
	registry, err := memory.NewMap(schema, []store.Entry[types.Type, string]{{Key: signature, Value: "add.checked.v1"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tree := range []*expr.Tree{
		parse(t, "$registry($signature((+) : function<(int, int), int>))"),
		decode(t, `{"$registry":[{"@type":{"->":[{"tuple":["int","int"]},"int"]}}]}`),
	} {
		p, err := plan.Compile(tree, types.NeverType, map[string]types.Type{"registry": schema}, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Eval(nil, types.Record{"registry": registry})
		if err != nil {
			t.Fatal(err)
		}
		value, present := out.(store.Option[any]).Get()
		if !p.Type().Equal(types.OptionOf(types.StringType)) || !present || value != "add.checked.v1" {
			t.Fatal(p.Type(), value, present)
		}
	}
}

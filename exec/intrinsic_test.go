package exec_test

import (
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestNativeIntrinsicMap(t *testing.T) {
	registry := exec.Registry{}
	table := registry.Intrinsics()
	if !table.Type().Equal(lang.IntrinsicMapType) {
		t.Fatal(table.Type())
	}
	want := 0
	for _, operation := range exec.Builtins() {
		want += len(operation.Overloads)
	}
	count := 0
	for entry, err := range table.Entries(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		key, _ := types.AsRecord(entry.Key)
		function := entry.Value.(exec.FunctionValue)
		if !function.Type().Equal(key["signature"].(types.Type)) || function.Code().Kernel.Name != key["name"] {
			t.Fatal("intrinsic key does not describe its implementation", key)
		}
		key["name"] = "mutated"
	}
	if count != want || count == 0 {
		t.Fatal(count, want)
	}
	lookup := table.(store.Lookup[any, any])
	for _, key := range []any{
		types.Record{"name": exec.NativeIntrinsicName(exec.OpAdd), "signature": types.Signature([]types.Type{types.IntType, types.IntType}, types.IntType)},
		map[string]any{"signature": types.FunctionOf(types.TupleOf(types.IntType, types.IntType), types.IntType), "name": "jel.Add.native.v1"},
	} {
		option, err := lookup.Lookup(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		value, present := option.Get()
		if !present {
			t.Fatal("missing Int addition intrinsic")
		}
		function := value.(exec.FunctionValue)
		got, err := function.Apply(&exec.Run{Context: t.Context()}, function, []any{int64(2), int64(3)})
		if err != nil || got != int64(5) {
			t.Fatal(got, err)
		}
	}
}

func TestExtendIntrinsicMap(t *testing.T) {
	function := exec.FunctionValue{Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
		Apply: func(_ *exec.Run, _ any, args []any) (any, error) { return args[0], nil }}
	entry := exec.Intrinsic{Name: "test.identity.v1", Function: function}
	base := exec.Registry{}
	extended, err := base.WithIntrinsics(entry)
	if err != nil {
		t.Fatal(err)
	}
	key := entry.Key()
	for _, tc := range []struct {
		registry exec.Registry
		present  bool
	}{{base, false}, {extended, true}} {
		option, err := tc.registry.Intrinsics().(store.Lookup[any, any]).Lookup(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		if _, present := option.Get(); present != tc.present {
			t.Fatal("modified the wrong registry", present)
		}
	}
	duplicate := entry
	duplicate.Function.Signature = types.FunctionOf(types.IntType, types.IntType)
	if _, err := extended.WithIntrinsics(duplicate); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal("accepted duplicate intrinsic", err)
	}
	for _, invalid := range []exec.Intrinsic{
		{}, {Name: "missing"}, {Function: function},
		{Name: "missing implementation", Function: exec.FunctionValue{Signature: function.Signature}},
		{Name: "invalid signature", Function: exec.FunctionValue{Signature: new(types.FunctionType), Apply: function.Apply}},
		{Name: "invalid constructor", Function: function, Factory: true},
	} {
		if _, err := base.WithIntrinsics(invalid); err == nil {
			t.Fatalf("accepted invalid intrinsic %q", invalid.Name)
		}
	}
}

func TestRequireMapEntry(t *testing.T) {
	schema := types.MapOf(types.StringType, types.IntType)
	table, err := memory.NewMap(schema, []store.Entry[string, int64]{{Key: "present", Value: 7}})
	if err != nil {
		t.Fatal(err)
	}
	code, err := (exec.Registry{}).Checker().Resolve(lang.OperatorType(lang.OpRequire), schema, types.StringType)
	if err != nil {
		t.Fatal(err)
	}
	if !code.Result.Equal(types.IntType) {
		t.Fatal(code.Result)
	}
	for _, key := range []string{"present", "absent"} {
		got, err := code.Invoke(&exec.Run{Context: t.Context()}, exec.OperatorValue{ID: lang.OpRequire}, table, key)
		if key == "present" {
			if err != nil || got != int64(7) {
				t.Fatal(got, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "missing Map key") {
			t.Fatal(got, err)
		}
	}
}

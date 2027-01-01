package code_test

import (
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func TestLookupReflectionBuiltins(t *testing.T) {
	add := must(code.Lookup(lang.OpAdd, types.IntType, types.IntType))
	signature := must(exec.New(must(code.Lookup(lang.OpSignature, add.Type()))))
	if got := must(signature.Eval(t.Context(), add)).(types.Type); !got.Equal(add.Type()) {
		t.Fatal(got)
	}
	describe := must(exec.New(must(code.Lookup(lang.OpDescribe, lang.OpAdd))))
	got := must(describe.Eval(t.Context(), lang.OperatorValue{Op: lang.OpAdd})).(types.Record)
	if got["operator"] != "Add" || len(got["overloads"].(types.List)) == 0 {
		t.Fatal(got)
	}
}

func TestLookupFourArgumentBuiltin(t *testing.T) {
	schema := types.MapOf(types.StrType, types.IntType)
	a := must(memory.NewMap(schema, []store.Entry[string, int64]{{Key: "x", Value: 2}}))
	b := must(memory.NewMap(schema, []store.Entry[string, int64]{{Key: "x", Value: 3}}))
	zip := must(exec.New(must(code.Lookup(lang.OpZipWith, schema, schema, types.StrType, lang.OpMul))))
	got := must(zip.Eval(t.Context(), a, b, "exact", lang.OperatorValue{Op: lang.OpMul})).(store.Map[any, any])
	if value, present := must(got.Lookup(t.Context(), "x")).Get(); !present || value != int64(6) {
		t.Fatal(value)
	}
}

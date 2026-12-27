package lang_test

import (
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestOperatorNamesAndOpaqueIdentity(t *testing.T) {
	named, err := lang.NamedOperator("Add")
	raw := types.OperatorOf("+")
	if err != nil || named != lang.OperatorType(lang.OpAdd) || named.String() != "Operator<Add>" || raw.Name() != "+" || !named.Equal(raw) || !raw.AssignableTo(named) {
		t.Fatal(named, raw, err)
	}
	if _, err := lang.NamedOperator("And"); err == nil {
		t.Fatal("a short-circuit form became a callable value")
	}
	if typ, err := lang.NamedOperator("Custom"); err == nil || typ != types.InvalidType {
		t.Fatal(typ, err)
	}
	custom := lang.OperatorType("application.Custom")
	if custom.ID() != "application.Custom" || custom.Name() != "application.Custom" {
		t.Fatal(custom)
	}
}

func TestOperationMetadataAndOwnership(t *testing.T) {
	operations := lang.Operations()
	identities, names, sources := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, op := range operations {
		if identities[op.ID] || names[op.Name] || sources[op.Source] {
			t.Fatal("duplicate definition", op)
		}
		identities[op.ID], names[op.Name], sources[op.Source] = true, true, true
		if op.Builtin && (!op.Callable || op.Evaluation != lang.Eager) {
			t.Fatal(op)
		}
	}
	operations[0].Name = "changed"
	if op, ok := lang.LookupOperation(lang.OpAdd); !ok || op.Name != "Add" {
		t.Fatal(op, ok)
	}
	if op, ok := lang.LookupOperation(lang.OpAnd); !ok || op.Evaluation != lang.ShortCircuit || op.Callable || lang.Precedence(op.Source) != 4 {
		t.Fatal(op)
	}
	if op, ok := lang.LookupOperation(lang.OpFilter); !ok || op.Evaluation != lang.Contextual {
		t.Fatal(op)
	}
	if !lang.StrictOperator(lang.OpSub) || lang.StrictOperator(lang.OpMapEach) || lang.StrictOperator(lang.OpAnd) || lang.StrictOperator("custom") {
		t.Fatal("invalid operator value classification")
	}
	if n, ok := lang.BuiltinArity(lang.OpZipWith); !ok || n != 4 {
		t.Fatal(n, ok)
	}
	if _, ok := lang.Builtin("Add"); ok {
		t.Fatal("an operation identity became a lexical builtin")
	}
	if value, ok := lang.Builtin("map"); !ok || value.Type() != lang.OperatorType(lang.OpMapEach) {
		t.Fatal(value, ok)
	}
}

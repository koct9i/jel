package lang_test

import (
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestOperatorNamesAndDeclarationIdentity(t *testing.T) {
	named, err := lang.NamedOperator("Add")
	if err != nil || named != lang.OpAdd || named.String() != "operator<Add>" {
		t.Fatal(named, err)
	}
	other := types.OperatorOf(lang.OpAdd.Name())
	if named.Equal(other) || other.AssignableTo(named) {
		t.Fatal("the same name created an alias of a declaration")
	}
	if _, err := lang.NamedOperator("And"); err == nil {
		t.Fatal("a short-circuit form became callable")
	}
	if typ, err := lang.NamedOperator("Custom"); err == nil || typ != types.InvalidType {
		t.Fatal(typ, err)
	}
}

func TestOperationMetadataAndOwnership(t *testing.T) {
	operations := lang.Operations()
	seen := map[lang.Op]bool{}
	names, sources := map[string]bool{}, map[string]bool{}
	for _, op := range operations {
		if err := op.Check(); err != nil {
			t.Fatal(op, err)
		}
		if seen[op] || names[op.Name()] || sources[op.Source()] {
			t.Fatal("duplicate definition", op)
		}
		seen[op], names[op.Name()], sources[op.Source()] = true, true, true
		if found, ok := lang.LookupSource(op.Source()); !ok || found != op {
			t.Fatal("source index lost the declaration", op)
		}
		if op.Callable() {
			if named, err := lang.NamedOperator(op.Name()); err != nil || named != op {
				t.Fatal(named, err)
			}
		}
		if op.Builtin() {
			if !op.Callable() || op.Evaluation() != types.Eager {
				t.Fatal(op)
			}
			if value, ok := lang.Builtin(op.Source()); !ok || value.Type != op || value.Value.(lang.OperatorValue).Op != op {
				t.Fatal("builtin index lost the declaration", op)
			}
		}
		if lang.Precedence(op.Source()) != op.Precedence() {
			t.Fatal(op)
		}
	}
	operations[0] = types.OperatorOf("Changed")
	if lang.OpAdd.Name() != "Add" {
		t.Fatal("the declaration list shares its backing slice")
	}
	if lang.OpAnd.Evaluation() != types.ShortCircuit || lang.OpAnd.Callable() || lang.OpFilter.Evaluation() != types.Contextual {
		t.Fatal("incorrect evaluation metadata")
	}
	if !lang.StrictOperator(lang.OpSub) || lang.StrictOperator(lang.OpMapEach) || lang.StrictOperator(lang.OpAnd) || lang.StrictOperator(nil) {
		t.Fatal("incorrect operator-value classification")
	}
	if !lang.OpZipWith.Builtin() || lang.OpZipWith.Arity() != 4 {
		t.Fatal(lang.OpZipWith)
	}
	if _, ok := lang.Builtin("Add"); ok {
		t.Fatal("a type name became a lexical builtin")
	}
}

func TestUnknownOperatorLookups(t *testing.T) {
	if op, ok := lang.LookupSource("missing"); ok || op != nil {
		t.Fatal(op, ok)
	}
	if n := lang.Precedence("missing"); n != 0 {
		t.Fatal(n)
	}
	if _, ok := lang.Builtin("missing"); ok {
		t.Fatal("unknown lexical builtin")
	}
}

package expr

import (
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestExprType(t *testing.T) {
	var e Expr = at("1:1", &Int{N: 1})
	var shared lang.Expr = e
	if shared.Origin() != "1:1" || shared.Type() != types.UnresolvedType {
		t.Fatalf("initial type = %v", e.Type())
	}
	for _, typ := range []types.Type{types.IntType, types.Nominal("ID", types.IntType), types.InvalidType} {
		e.SetType(typ)
		if e.Type() != typ || shared.Type() != typ {
			t.Fatalf("got %v, want the supplied descriptor %v", e.Type(), typ)
		}
	}
}

func TestOperatorPointersAcrossSyntax(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   lang.Op
	}{
		{`1+2`, lang.OpAdd},
		{`1==2`, lang.OpEq},
		{`-($)`, lang.OpSub},
		{`not $`, lang.OpNot},
		{`$ and true`, lang.OpAnd},
		{`(+)`, lang.OpAdd},
		{`(==)`, lang.OpEq},
	} {
		tree, err := Parse(tc.source)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := EncodeJSON(tree)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := DecodeJSON(wire)
		if err != nil {
			t.Fatal(err)
		}
		for _, root := range []Expr{tree.Root(), loaded.Root(), Clone(loaded.Root())} {
			var op lang.Op
			switch n := root.(type) {
			case *Binary:
				op = n.Op
			case *Unary:
				op = n.Op
			case *Logical:
				op = n.Op
			case *OperatorRef:
				op = n.Op
			}
			if op != tc.want {
				t.Fatalf("%s lost the shared operator pointer", tc.source)
			}
		}
	}
}

func TestSyntaxRejectsDifferentOperatorDeclaration(t *testing.T) {
	other := types.NewOperator(types.OperatorDefinition{Name: "Add", Source: "+", Arity: 2, Callable: true})
	for _, root := range []Expr{
		&OperatorRef{Op: other},
		&Binary{Op: other, Pair: Pair[Expr]{&Int{N: 1}, &Int{N: 2}}},
	} {
		if _, err := NewTree(root); err == nil {
			t.Fatal("encoded another declaration as the language operator")
		}
	}
}

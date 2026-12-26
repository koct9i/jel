package ast

import (
	"testing"

	"github.com/koct9i/jel/types"
)

func TestExprType(t *testing.T) {
	var e Expr = at("1:1", &Integer{N: 1})
	if e.Type() != types.UnresolvedType {
		t.Fatalf("initial type = %v", e.Type())
	}
	for _, typ := range []Type{types.IntType, types.Nominal("ID", types.IntType), types.InvalidType} {
		e.setType(typ)
		if e.Type() != typ {
			t.Fatalf("got %v, want the supplied descriptor %v", e.Type(), typ)
		}
	}
}

func TestCheckedExprTypes(t *testing.T) {
	tree, err := Parse("1 : Number")
	if err != nil {
		t.Fatal(err)
	}
	p, err := tree.Compile(types.NeverType, nil)
	if err != nil {
		t.Fatal(err)
	}
	original := tree.Root().(*Ascription)
	if original.Type() != types.UnresolvedType || original.Expr.Type() != types.UnresolvedType {
		t.Fatal("compilation annotated the original expressions")
	}
	checked := p.root.(*Ascription)
	if checked.Type() != types.NumberType || checked.Expr.Type() != types.IntType {
		t.Fatalf("ascription type = %v, operand type = %v", checked.Type(), checked.Expr.Type())
	}
}

package expr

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

func TestCheckedExecutors(t *testing.T) {
	tree, err := Parse("not ($ >= 3) and true")
	if err != nil {
		t.Fatal(err)
	}
	p, err := tree.Compile(types.IntType, nil)
	if err != nil {
		t.Fatal(err)
	}
	original := tree.Root().(*Logical)
	if original.impl != nil || original.Left.(*Unary).impl != nil {
		t.Fatal("compilation attached executors to the parsed tree")
	}
	logical := p.root.(*Logical)
	unary := logical.Left.(*Unary)
	binary := unary.Operand.(*Binary)
	if binary.kernel == nil || binary.kernel.Result != types.BoolType || binary.kernel.Op != ">=" {
		t.Fatal("missing checked Bool kernel")
	}
	for _, op := range []*operation{&logical.operation, &unary.operation} {
		if op.impl == nil || op.impl.Type() != types.BoolType {
			t.Fatal("missing checked Bool executor")
		}
	}
	// Only the bound implementations are needed for evaluation.
	logical.Op, unary.Op, binary.Op = "", "", ""
	for _, v := range []int64{1, 3} {
		if got, err := p.Eval(v, nil); err != nil || got != (v < 3) {
			t.Fatal(got, err)
		}
	}
}

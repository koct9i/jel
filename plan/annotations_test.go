package plan

import (
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestCheckedExprTypes(t *testing.T) {
	tree, err := expr.Parse("1 : number")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Compile(tree, types.NeverType, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	original := tree.Root().(*expr.Ascription)
	if original.Type() != types.UnresolvedType || original.Expr.Type() != types.UnresolvedType {
		t.Fatal("compilation annotated the original expressions")
	}
	checked := p.root.(*expr.Ascription)
	if checked.Type() != types.NumberType || checked.Expr.Type() != types.IntType {
		t.Fatalf("ascription type = %v, operand type = %v", checked.Type(), checked.Expr.Type())
	}
}

func TestCheckedExecutors(t *testing.T) {
	tree, err := expr.Parse("not ($ >= 3) and true")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Compile(tree, types.IntType, nil, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	original := tree.Root().(*expr.Logical)
	if original.Type() != types.UnresolvedType || original.Left.Type() != types.UnresolvedType {
		t.Fatal("compilation annotated the source")
	}
	logical := p.root.(*expr.Call)
	unary := logical.Args[1].(*expr.Call)
	binary := unary.Args[1].(*expr.Call)
	var shared lang.Expr = binary
	if shared.Type() != types.BoolType || shared.Metrics() != (lang.Metrics{Work: 3}) {
		t.Fatal("missing shared expression annotations")
	}
	// All executable choices are visible as ordinary expression syntax.
	executableTree, err := expr.NewTree(p.root)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := expr.EncodeJSON(executableTree)
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) == 0 {
		t.Fatal("missing executable syntax")
	}
	for _, v := range []int64{1, 3} {
		if got, err := p.Eval(v, nil); err != nil || got != (v < 3) {
			t.Fatal(got, err)
		}
	}
}

package plan

import (
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestCheckedExprTypes(t *testing.T) {
	tree, err := expr.Parse("1 : Number")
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
	if original.Code() != nil || original.Left.Code() != nil {
		t.Fatal("compilation attached executors to the parsed tree")
	}
	logical := p.root.(*expr.Logical)
	unary := logical.Left.(*expr.Unary)
	binary := unary.Operand.(*expr.Binary)
	if p.nodes[binary].code == nil || p.nodes[binary].code.Result != types.BoolType || p.nodes[binary].code.Op != ">=" {
		t.Fatal("missing checked Bool code")
	}
	var shared lang.Expr = binary
	if shared.Metrics() != (lang.Metrics{Work: 3}) {
		t.Fatal("shared view lost subtree metrics")
	}
	inspected := shared.Code()
	inspected.Form = "changed"
	if shared.Code().Form != p.nodes[binary].code.Form {
		t.Fatal("shared view exposed mutable code metadata")
	}
	for _, op := range []expr.Expr{logical, unary} {
		if k := op.Code(); k == nil || k.Result != types.BoolType {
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

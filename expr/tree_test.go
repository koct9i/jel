package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestCloneSyntaxAndAnnotations(t *testing.T) {
	for _, source := range []string{
		`[none, unit, null]`,
		`map {"a" => 1, "b" => 2}`,
		`$ ~> $map((+)(_, 1))`,
		`function($x: Array<Int>) {$x : Array<Int>}`,
		`$x: Int := 1; $x`,
	} {
		t.Run(source, func(t *testing.T) {
			original := parse(t, source)
			copy := expr.Clone(original.Root())
			tree, err := expr.NewTree(copy)
			if err != nil {
				t.Fatal(err)
			}
			if copy == original.Root() || canonical(t, tree) != canonical(t, original) {
				t.Fatal("clone changed syntax or reused the root")
			}
			var before, after []expr.Expr
			if err := expr.Walk(original.Root(), func(e expr.Expr) error { before = append(before, e); return nil }); err != nil {
				t.Fatal(err)
			}
			if err := expr.Walk(copy, func(e expr.Expr) error { after = append(after, e); return nil }); err != nil {
				t.Fatal(err)
			}
			for i := range before {
				if before[i] == after[i] {
					t.Fatal("clone reused a syntax occurrence")
				}
			}
		})
	}
	fn := parse(t, `function($x: Array<Int>) {$x}`).Root().(*expr.Function)
	copy := expr.Clone(fn).(*expr.Function)
	copy.Params[0].Type.(*expr.TypeApply).Args[0].(*expr.TypeName).Name = "String"
	if fn.Params[0].Type.(*expr.TypeApply).Args[0].(*expr.TypeName).Name != "Int" {
		t.Fatal("clone shared annotation syntax")
	}
}

func TestStructuralAnnotationMethods(t *testing.T) {
	n := &expr.Integer{N: 2}
	var shared lang.Expr = n
	n.SetOrigin("generated")
	n.SetType(types.IntType)
	n.SetOriginal(&expr.Integer{N: 1})
	n.SetCode(&lang.Code{Form: "checked"})
	n.SetMetrics(lang.Metrics{Work: 3})
	copy := expr.Rebuild(n, nil)
	copy.SetType(types.NumberType)
	copy.SetCode(&lang.Code{Form: "replacement"})
	inspected := shared.Code()
	inspected.Form = "inspection mutation"
	if shared.Origin() != "generated" || shared.Type() != types.IntType || shared.Code().Form != "checked" || shared.Metrics().Work != 3 || copy.Original() != n.Original() {
		t.Fatal("structural methods lost annotations or exposed inspection state")
	}
}

func TestRebuildOwnsOperandSlices(t *testing.T) {
	first, second := &expr.Integer{N: 1}, &expr.Integer{N: 2}
	children := []expr.Expr{first}
	array := expr.Rebuild(&expr.ArrayExpr{Items: []expr.Expr{second}}, children).(*expr.ArrayExpr)
	children[0] = second
	if array.Items[0] != first {
		t.Fatal("array retained the caller's operand slice")
	}
	callee := &expr.Ref{Name: "f"}
	children = []expr.Expr{callee, first}
	call := expr.Rebuild(&expr.Call{Callee: callee, Args: []expr.Expr{second}}, children).(*expr.Call)
	children[1] = second
	if call.Args[0] != first {
		t.Fatal("call retained the caller's operand slice")
	}
}

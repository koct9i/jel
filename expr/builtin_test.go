package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestExplicitBuiltinReferences(t *testing.T) {
	for _, wire := range []string{
		`{"@builtin":"intr"}`,
		`{"()":[{"@builtin":"require"},{"@builtin":"intr"},"key"]}`,
	} {
		tree := decode(t, wire)
		if canonical(t, tree) != wire {
			t.Fatal("lost explicit builtin reference", canonical(t, tree))
		}
		copy, err := expr.NewTree(expr.Clone(tree.Root()))
		if err != nil || !expr.Equal(tree, copy) {
			t.Fatal("lost builtin binding when cloning", err)
		}
		if _, err := expr.Format(tree); err == nil {
			t.Fatal("formatted a builtin reference as a lexical reference")
		}
	}
	for _, wire := range []string{`{"@builtin":null}`, `{"@builtin":""}`, `{"@builtin":"two words"}`} {
		if _, err := expr.DecodeJSON([]byte(wire)); err == nil {
			t.Fatal("accepted invalid builtin reference", wire)
		}
	}
	if _, err := expr.NewTree(&expr.Ref{Builtin: true}); err == nil {
		t.Fatal("accepted an unnamed builtin reference")
	}
}

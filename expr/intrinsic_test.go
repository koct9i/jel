package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestIntrinsicCallSyntax(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`"Add"(1, 2)`, `{"()":[{"str":"Add"},1,2]}`},
		{`"zero"()`, `{"()":[{"str":"zero"}]}`},
		{`"Add"("Mul"(2, 3), 4)`, `{"()":[{"str":"Add"},{"()":[{"str":"Mul"},2,3]},4]}`},
		{`{Call: [1]}`, `{"Call":[1]}`},
		{`.Call`, `{".":"Call"}`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tree, err := expr.Parse(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			wire, err := expr.EncodeJSON(tree)
			if err != nil || string(wire) != tc.wire {
				t.Fatal(string(wire), err)
			}
			loaded, err := expr.DecodeJSON(wire)
			if err != nil {
				t.Fatal(err)
			}
			text, err := expr.Format(loaded)
			if err != nil {
				t.Fatal(err)
			}
			again, err := expr.Parse(text)
			if err != nil || !expr.Equal(tree, again) {
				t.Fatal(text, err)
			}
			copy, err := expr.NewTree(expr.Clone(loaded.Root()))
			if err != nil || !expr.Equal(tree, copy) {
				t.Fatal(err)
			}
		})
	}
}

func TestIntrinsicCallMalformedSyntax(t *testing.T) {
	for _, source := range []string{`""()`, `"Add"(_, 2)`} {
		if _, err := expr.Parse(source); err == nil {
			t.Fatal("accepted malformed call", source)
		}
	}
	for _, wire := range []string{
		`{"()":[]}`, `{"()":{"str":"Add"}}`, `{"()":[{"str":""}]}`,
		`{"()":[{"str":"Add"},{"blank":null},2]}`,
	} {
		if _, err := expr.DecodeJSON([]byte(wire)); err == nil {
			t.Fatal("accepted malformed call", wire)
		}
	}
	call := &expr.Call{Callee: &expr.Str{Text: "cycle"}}
	call.Args = []expr.Expr{call}
	if _, err := expr.NewTree(call); err == nil {
		t.Fatal("accepted cyclic call")
	}
}

func TestIntrinsicCallResultSelector(t *testing.T) {
	for _, wire := range []string{
		`{"()":[{"str":"Add"},{"type":"int"},1,2]}`,
		`{"()":[{"str":"zero"},{"type":"str"}]}`,
		`{"()":[{"str":"type"},{"type":"int"},{"type":"str"}]}`,
	} {
		tree := decode(t, wire)
		call := tree.Root().(*expr.Call)
		if _, selector, _, named := call.Intrinsic(); !named || selector == nil || canonical(t, tree) != wire {
			t.Fatal("lost result selector", wire)
		}
		copy, err := expr.NewTree(expr.Clone(call))
		if err != nil || !expr.Equal(tree, copy) {
			t.Fatal(err)
		}
		text, err := expr.Format(tree)
		if err != nil || !expr.Equal(tree, parse(t, text)) {
			t.Fatal(text, err)
		}
	}
}

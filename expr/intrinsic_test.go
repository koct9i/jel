package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestIntrinsicCallSyntax(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`Ic("Add", 1, 2)`, `{"Ic":["Add",1,2]}`},
		{`Ic("zero")`, `{"Ic":["zero"]}`},
		{`Ic("Add", Ic("Mul", 2, 3), 4)`, `{"Ic":["Add",{"Ic":["Mul",2,3]},4]}`},
		{`{Ic: [1]}`, `{"@record":{"Ic":[1]}}`},
		{`$.Ic`, `{".":"Ic"}`},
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
	for _, source := range []string{`Ic()`, `Ic(1)`, `Ic("")`, `Ic($name, 1)`, `Ic("Add", _, 2)`} {
		if _, err := expr.Parse(source); err == nil {
			t.Fatal("accepted malformed call", source)
		}
	}
	for _, wire := range []string{
		`{"Ic":[]}`, `{"Ic":"Add"}`, `{"Ic":[1]}`, `{"Ic":[""]}`,
		`{"Ic":[{"$":"name"},1]}`, `{"Ic":["Add",{"@blank":null},2]}`,
	} {
		if _, err := expr.DecodeJSON([]byte(wire)); err == nil {
			t.Fatal("accepted malformed call", wire)
		}
	}
	call := &expr.IntrinsicCall{Name: "cycle"}
	call.Args = []expr.Expr{call}
	if _, err := expr.NewTree(call); err == nil {
		t.Fatal("accepted cyclic call")
	}
}

func TestIntrinsicCallResultSelector(t *testing.T) {
	for _, wire := range []string{
		`{"Ic":["Add",{"@type":"Int"},1,2]}`,
		`{"Ic":["zero",{"@type":"String"}]}`,
		`{"Ic":["type",{"@type":"Int"},{"@type":"String"}]}`,
	} {
		tree := decode(t, wire)
		call := tree.Root().(*expr.IntrinsicCall)
		if call.Result == nil || canonical(t, tree) != wire {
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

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
		text, err := expr.Format(tree)
		if err != nil || !expr.Equal(tree, parse(t, text)) {
			t.Fatal("lost builtin binding in text", text, err)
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

func TestDefaultBuiltinNamespaceSyntax(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`map`, `{"@builtin":"map"}`},
		{`int`, `{"@builtin":"int"}`},
		{`unknown`, `{"@builtin":"unknown"}`},
		{`$.map`, `{".":"map"}`},
		{`.map`, `{".":"map"}`},
		{`.true`, `{".":"true"}`},
		{`.user.name`, `{".":[{".":"user"},"name"]}`},
		{`."two words"`, `{".":"two words"}`},
		{`.map(1)`, `{"()":[{".":"map"},1]}`},
		{`[1.5, .value]`, `[1.5,{".":"value"}]`},
		{`$map`, `{"$":"map"}`},
		{`map([1], (+))`, `{"()":[{"@builtin":"map"},[1],{"@operator":"+"}]}`},
		{`$T := int; $T(1)`, `{"@block":[{":=":["T",{"@builtin":"int"}]},{"$T":[1]}]}`},
		{`array<int>`, `{"@type":{"array":"int"}}`},
		{`$ ~> app.id`, `{"~>":[{"$":null},{".":[{"@builtin":"app"},"id"]}]}`},
		{`(type)(1)`, `{"()":[{"@builtin":"type"},1]}`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tree := parse(t, tc.source)
			if got := canonical(t, tree); got != tc.wire {
				t.Fatal(got, tc.wire)
			}
			text, err := expr.Format(decode(t, tc.wire))
			if err != nil || !expr.Equal(tree, parse(t, text)) {
				t.Fatal(text, err)
			}
		})
	}
}

func TestBuiltinLiteralConstants(t *testing.T) {
	for _, tc := range []struct{ name, wire string }{
		{"true", `true`}, {"false", `false`}, {"null", `null`}, {"unit", `{"@unit":null}`},
	} {
		tree := parse(t, tc.name)
		ref, ok := tree.Root().(*expr.Ref)
		if !ok || !ref.Builtin || ref.Name != tc.name {
			t.Fatal("constant did not use builtin resolution", tc.name)
		}
		if got := canonical(t, tree); got != tc.wire {
			t.Fatal(got, tc.wire)
		}
		literal := decode(t, tc.wire)
		text, err := expr.Format(literal)
		if err != nil || !expr.Equal(literal, parse(t, text)) {
			t.Fatal(tc.name, text, err)
		}
	}
	wire := `{"@guard":{"checks":[{"@builtin":"true"}],"then":1,"else":2}}`
	tree := decode(t, wire)
	if !expr.Equal(tree, decode(t, canonical(t, tree))) {
		t.Fatal("guard lost its builtin reference")
	}
}

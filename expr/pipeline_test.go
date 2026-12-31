package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestTupleAndPipelineSyntax(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`(1,2)`, `{"@tuple":[1,2]}`},
		{`(1,)`, `{"@tuple":[1]}`},
		{`()`, `{"@unit":null}`},
		{`((1,2),)`, `{"@tuple":[{"@tuple":[1,2]}]}`},
		{`(1,2) ~> $name`, `{"~>":[{"@tuple":[1,2]},{"$":"name"}]}`},
		{`(1,2) ~> "Add" ~> Int`, `{"~>":[{"@tuple":[1,2]},"Add",{"@type":"Int"}]}`},
		{`$ ~> Array<Int>`, `{"~>":[{"$":null},{"@type":{"Array":"Int"}}]}`},
		{`$ ~> (Int | String)`, `{"~>":[{"$":null},{"@type":{"|":["Int","String"]}}]}`},
		{`$ ~> {value: Int}`, `{"~>":[{"$":null},{"@type":{"@record":{"value":"Int"}}}]}`},
		{`[1,2] ~> $reduce((+))`, `{"~>":[[1,2],{"$reduce":[{"@operator":"+"}]}]}`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tree := parse(t, tc.source)
			if got := canonical(t, tree); got != tc.wire {
				t.Fatal(got, tc.wire)
			}
			loaded := decode(t, tc.wire)
			text, err := expr.Format(loaded)
			if err != nil {
				t.Fatal(err)
			}
			if !expr.Equal(tree, parse(t, text)) {
				t.Fatal(text)
			}
			clone, err := expr.NewTree(expr.Clone(loaded.Root()))
			if err != nil || !expr.Equal(loaded, clone) {
				t.Fatal(err)
			}
		})
	}
}
func TestMalformedTupleAndPipelineSyntax(t *testing.T) {
	for _, source := range []string{`(,)`, `(1,,2)`, `(1,_)`, `1 ~> ""`, `1 ~> []`, `1 ~> true`, `1 ~> (2,3)`} {
		if _, err := expr.Parse(source); err == nil {
			t.Fatal("accepted", source)
		}
	}
	for _, wire := range []string{`{"@tuple":[]}`, `{"@tuple":1}`, `{"~>":[1,""]}`, `{"~>":[1,true]}`} {
		if _, err := expr.DecodeJSON([]byte(wire)); err == nil {
			t.Fatal("accepted", wire)
		}
	}
}

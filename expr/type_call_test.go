package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestTypeValueAndCallSyntax(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`type(Int)`, `{"@type":"Int"}`},
		{`type(app.scalar)`, `{"@type":"app.scalar"}`},
		{`Int(1)`, `{"()":[{"@type":"Int"},1]}`},
		{`type(Int)(1)`, `{"()":[{"@type":"Int"},1]}`},
		{`Array<Int>([1,2])`, `{"()":[{"@type":{"Array":"Int"}},[1,2]]}`},
		{`app.ID($value)`, `{"()":[{"@type":"app.ID"},{"$":"value"}]}`},
		{`type(app.scalar)($value)`, `{"()":[{"@type":"app.scalar"},{"$":"value"}]}`},
		{`type(type.ID)(1)`, `{"()":[{"@type":"type.ID"},1]}`},
		{`type(Ic.ID)(1)`, `{"()":[{"@type":"Ic.ID"},1]}`},
		{`type(function.ID)(1)`, `{"()":[{"@type":"function.ID"},1]}`},
		{`type({a:Int})({a:1})`, `{"()":[{"@type":{"@record":{"a":"Int"}}},{"a":1}]}`},
		{`type(Int | String)(1)`, `{"()":[{"@type":{"|":["Int","String"]}},1]}`},
		{`$T := type(Int); $T(1)`, `{"@block":[{":=":["T",{"@type":"Int"}]},{"$T":[1]}]}`},
		{`Ic("Add",type(Int),1,2)`, `{"Ic":["Add",{"@type":"Int"},1,2]}`},
		{`$.Int(1)`, `{"()":[{".":"Int"},1]}`},
		{`$.app.ID(1)`, `{"()":[{".":[{".":"app"},"ID"]},1]}`},
		{`$.type(1)`, `{"()":[{".":"type"},1]}`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			tree := parse(t, tc.source)
			if got := canonical(t, tree); got != tc.wire {
				t.Fatal(got, tc.wire)
			}
			loaded := decode(t, tc.wire)
			text, err := expr.Format(loaded)
			if err != nil || !expr.Equal(tree, parse(t, text)) {
				t.Fatal(text, err)
			}
		})
	}
}

func TestMalformedTypeValueSyntax(t *testing.T) {
	for _, source := range []string{`type()`, `type(1)`, `type(Int,String)`, `type(Array<>)`, `Array<Int,String>(1)`} {
		if _, err := expr.Parse(source); err == nil {
			t.Fatal("accepted", source)
		}
	}
}

package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestTypeValueAndCallSyntax(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`type<int>`, `{"@type":"int"}`},
		{`type<type>`, `{"@type":"type"}`},
		{`type<app.scalar>`, `{"@type":"app.scalar"}`},
		{`int(1)`, `{"()":[{"@builtin":"int"},1]}`},
		{`type(3)`, `{"()":[{"@builtin":"type"},3]}`},
		{`type(int)`, `{"()":[{"@builtin":"type"},{"@builtin":"int"}]}`},
		{`type(type)`, `{"()":[{"@builtin":"type"},{"@builtin":"type"}]}`},
		{`type<null>`, `{"@type":"null"}`},
		{`type<unit>`, `{"@type":"unit"}`},
		{`type<null>(null)`, `{"()":[{"@type":"null"},null]}`},
		{`type<unit>(unit)`, `{"()":[{"@type":"unit"},{"@unit":null}]}`},
		{`type(null)`, `{"()":[{"@builtin":"type"},null]}`},
		{`type(type<null>)`, `{"()":[{"@builtin":"type"},{"@type":"null"}]}`},
		{`map<int,string>`, `{"@type":{"map":["int","string"]}}`},
		{`map<int,string>($value)`, `{"()":[{"@type":{"map":["int","string"]}},{"$":"value"}]}`},
		{`function<int,string>`, `{"@type":{"->":["int","string"]}}`},
		{`type<int>(1)`, `{"()":[{"@type":"int"},1]}`},
		{`array<int>([1,2])`, `{"()":[{"@type":{"array":"int"}},[1,2]]}`},
		{`app.ID($value)`, `{"()":[{".":[{"@builtin":"app"},"ID"]},{"$":"value"}]}`},
		{`type<app.scalar>($value)`, `{"()":[{"@type":"app.scalar"},{"$":"value"}]}`},
		{`type<type.ID>(1)`, `{"()":[{"@type":"type.ID"},1]}`},
		{`type<Ic.ID>(1)`, `{"()":[{"@type":"Ic.ID"},1]}`},
		{`type<function.ID>(1)`, `{"()":[{"@type":"function.ID"},1]}`},
		{`type<{a:int}>({a:1})`, `{"()":[{"@type":{"@record":{"a":"int"}}},{"a":1}]}`},
		{`type<int | string>(1)`, `{"()":[{"@type":{"|":["int","string"]}},1]}`},
		{`$T := type<int>; $T(1)`, `{"@block":[{":=":["T",{"@type":"int"}]},{"$T":[1]}]}`},
		{`Ic("Add",type<int>,1,2)`, `{"Ic":["Add",{"@type":"int"},1,2]}`},
		{`$.int(1)`, `{"()":[{".":"int"},1]}`},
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
	for _, source := range []string{`type<>`, `type<1>`, `type<int,string>`, `type<array<>>`, `array<int,string>(1)`} {
		if _, err := expr.Parse(source); err == nil {
			t.Fatal("accepted", source)
		}
	}
}

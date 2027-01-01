package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestTypeValueAndCallSyntax(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`type<int>`, `{"type":"int"}`},
		{`type<type>`, `{"type":"type"}`},
		{`type<app.scalar>`, `{"type":"app.scalar"}`},
		{`int(1)`, `{"()":["int",1]}`},
		{`opt`, `"opt"`},
		{`opt(3)`, `{"()":["opt",3]}`},
		{`opt<int>()`, `{"()":[{"type":{"opt":"int"}}]}`},
		{`opt<int>(none)`, `{"()":[{"type":{"opt":"int"}},{"none":null}]}`},
		{`opt<int>()(7)`, `{"()":[{"()":[{"type":{"opt":"int"}}]},7]}`},
		{`type(3)`, `{"()":["type",3]}`},
		{`type(int)`, `{"()":["type","int"]}`},
		{`type(type)`, `{"()":["type","type"]}`},
		{`type<null>`, `{"type":"null"}`},
		{`type<none>`, `{"type":"none"}`},
		{`type<null>(null)`, `{"()":[{"type":"null"},null]}`},
		{`type<none>(none)`, `{"()":[{"type":"none"},{"none":null}]}`},
		{`type(null)`, `{"()":["type",null]}`},
		{`type(type<null>)`, `{"()":["type",{"type":"null"}]}`},
		{`map<int,str>`, `{"type":{"map":["int","str"]}}`},
		{`map<int,str>($value)`, `{"()":[{"type":{"map":["int","str"]}},{"$":"value"}]}`},
		{`func<int,str>`, `{"type":{"->":["int","str"]}}`},
		{`type<int>(1)`, `{"()":[{"type":"int"},1]}`},
		{`list<int>([1,2])`, `{"()":[{"type":{"list":"int"}},[1,2]]}`},
		{`app.ID($value)`, `{"()":[{".":["app","ID"]},{"$":"value"}]}`},
		{`type<app.scalar>($value)`, `{"()":[{"type":"app.scalar"},{"$":"value"}]}`},
		{`type<type.ID>(1)`, `{"()":[{"type":"type.ID"},1]}`},
		{`type<app.ID>(1)`, `{"()":[{"type":"app.ID"},1]}`},
		{`type<func.ID>(1)`, `{"()":[{"type":"func.ID"},1]}`},
		{`type<{a:int}>({a:1})`, `{"()":[{"type":{"record":{"a":"int"}}},{"a":1}]}`},
		{`type<int | str>(1)`, `{"()":[{"type":{"|":["int","str"]}},1]}`},
		{`$T := type<int>; $T(1)`, `{"block":[{":=":["T",{"type":"int"}]},{"$T":[1]}]}`},
		{`"Add"(type<int>,1,2)`, `{"()":[{"str":"Add"},{"type":"int"},1,2]}`},
		{`.int(1)`, `{"()":[{".":"int"},1]}`},
		{`.app.ID(1)`, `{"()":[{".":[{".":"app"},"ID"]},1]}`},
		{`.type(1)`, `{"()":[{".":"type"},1]}`},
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
	for _, source := range []string{`type<>`, `type<1>`, `type<int,str>`, `type<list<>>`, `list<int,str>(1)`} {
		if _, err := expr.Parse(source); err == nil {
			t.Fatal("accepted", source)
		}
	}
}

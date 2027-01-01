package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestJSONBuiltinNamesAndStrs(t *testing.T) {
	for _, tc := range []struct{ source, wire string }{
		{`map`, `"map"`},
		{`"map"`, `{"str":"map"}`},
		{`str`, `"str"`},
		{`"str"`, `{"str":"str"}`},
		{`""`, `{"str":""}`},
		{`"two words\n雪"`, `{"str":"two words\n雪"}`},
		{`str("value")`, `{"()":["str",{"str":"value"}]}`},
		{`type("map")`, `{"()":["type",{"str":"map"}]}`},
		{`"Add"(1, 2)`, `{"()":[{"str":"Add"},1,2]}`},
		{`type<str>`, `{"type":"str"}`},
		{`{str: "value"}`, `{"record":{"str":{"str":"value"}}}`},
		{`{type: str}`, `{"record":{"type":"str"}}`},
		{`$str`, `{"$":"str"}`},
		{`.str`, `{".":"str"}`},
		{`func($str: str) { $str }`, `{"func":{"body":{"$":"str"},"params":[{"name":"str","type":"str"}]}}`},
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

func TestJSONStrLiteralValidationAndRawData(t *testing.T) {
	for _, wire := range []string{`{"str":null}`, `{"str":1}`, `{"str":true}`, `{"str":[]}`, `{"str":{}}`} {
		if _, err := expr.DecodeJSON([]byte(wire)); err == nil {
			t.Fatal("accepted a non-string literal payload", wire)
		}
	}
	tree := decode(t, `{"literal":{"str":"map","type":"str","values":["int","unknown builtin",""]}}`)
	want := `{"str":{"str":"map"},"type":{"str":"str"},"values":[{"str":"int"},{"str":"unknown builtin"},{"str":""}]}`
	if got := canonical(t, tree); got != want {
		t.Fatal(got, want)
	}
}

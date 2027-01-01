package plan_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

func TestJSONBuiltinAndStrValues(t *testing.T) {
	c := plan.Compiler{Operations: exec.Registry{}}
	for _, tc := range []struct {
		wire string
		want any
	}{
		{`"str"`, types.StrType},
		{`{"str":"str"}`, "str"},
		{`{"str":"string"}`, "string"},
		{`{"type":"str"}`, types.StrType},
		{`{"()":["str",{"str":"text"}]}`, "text"},
		{`{"()":["type",{"str":"text"}]}`, types.StrType},
		{`{"()":[{"str":"Add"},1,2]}`, int64(3)},
		{`{"()":["map",[1,2],{"func":{"params":[{"name":"x","type":"int"}],"body":{ "+":[{"$":"x"},1]}}}]}`, types.List{int64(2), int64(3)}},
		{`{"record":{"type":{"str":"map"}}}`, types.Record{"type": "map"}},
		{`{"literal":{"str":"map","values":["type","str"]}}`, types.Record{"str": "map", "values": types.List{"type", "str"}}},
	} {
		t.Run(tc.wire, func(t *testing.T) {
			tree := decode(t, tc.wire)
			before := canonical(t, tree)
			p := compilePlan(t, c, tree, types.NeverType)
			p = reloadProgram(t, c, p, types.NeverType, nil)
			if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, err, tc.want)
			}
			if canonical(t, tree) != before {
				t.Fatal("changed source Str and reference syntax")
			}
		})
	}
}

func TestStrTypeUsesStrName(t *testing.T) {
	c := plan.Compiler{Operations: exec.Registry{}}
	for _, wire := range []string{`"string"`, `{"type":"string"}`} {
		if _, err := c.Compile(decode(t, wire), types.NeverType, nil); err == nil || !strings.Contains(err.Error(), `"string"`) {
			t.Fatal("accepted the old type name", wire, err)
		}
	}
	if types.StrType.Name() != "str" || string(types.StrType.Kind()) != "str" {
		t.Fatal("old type spelling remains in reflection", types.StrType)
	}
}

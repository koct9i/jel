package plan_test

import (
	"reflect"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

func TestListAndFuncSyntaxAndExecution(t *testing.T) {
	list := types.ListOf(types.IntType)
	fn := types.FuncOf(list, types.IntType)
	c := plan.Compiler{Operations: code.Registry{}}
	for _, tc := range []struct {
		source, wire string
		typ          types.Type
		want         any
	}{
		{`[] : list<int>`, `{":":[[],{"list":"int"}]}`, list, types.List{}},
		{`list<number>([1,2])`, `{"()":[{"type":{"list":"number"}},[1,2]]}`, types.ListOf(types.NumberType), types.List{int64(1), int64(2)}},
		{`func($x: int) { $x + 1 }(2)`, `{"()":[{"func":{"params":[{"name":"x","type":"int"}],"body":{ "+":[{"$":"x"},1]}}},2]}`, types.IntType, int64(3)},
		{`func<list<int>,int>`, `{"type":{"->":[{"list":"int"},"int"]}}`, types.TypeType, fn},
		{`["array","function"]`, `[{"str":"array"},{"str":"function"}]`, types.ListOf(types.StrType), types.List{"array", "function"}},
		{`{func: "value"}`, `{"record":{"func":{"str":"value"}}}`, types.RecordOf(map[string]types.Type{"func": types.StrType}), types.Record{"func": "value"}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			source := parse(t, tc.source)
			wire := decode(t, tc.wire)
			if !expr.Equal(source, wire) {
				t.Fatal("source and JSON differ", canonical(t, source), canonical(t, wire))
			}
			for _, tree := range []*expr.Tree{source, wire} {
				p := compilePlan(t, c, tree, types.NeverType)
				p = reloadProgram(t, c, p, types.NeverType, nil)
				if got, err := p.Eval(nil, nil); err != nil || !p.Type().Equal(tc.typ) || !reflect.DeepEqual(got, tc.want) {
					t.Fatal(p.Type(), got, err, tc.want)
				}
			}
		})
	}
}

func TestListAndFuncTypeNames(t *testing.T) {
	var resolver types.Resolver
	for _, tc := range []struct {
		name string
		args []types.Type
		want string
	}{
		{"list", []types.Type{types.IntType}, "list<int>"},
		{"func", []types.Type{types.IntType, types.StrType}, "func<int, str>"},
	} {
		typ, err := resolver.Resolve(tc.name, tc.args...)
		if err != nil || typ.Name() != tc.want || string(typ.Kind()) != tc.name {
			t.Fatal(tc.name, typ, err)
		}
	}
	for _, source := range []string{`array<int>`, `function<int,int>`, `function($x:int){$x}`} {
		tree, err := expr.Parse(source)
		if err == nil {
			_, err = plan.Compile(tree, types.NeverType, nil, code.Registry{})
		}
		if err == nil {
			t.Fatal("accepted an old type or keyword spelling", source)
		}
	}
}

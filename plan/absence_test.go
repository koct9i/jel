package plan_test

import (
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/types"
)

func TestAbsenceAndNull(t *testing.T) {
	compiler := plan.Compiler{Operations: code.Registry{}}
	for _, source := range []string{
		`opt<int>==opt<int>`, `opt<int>!=opt<str>`,
		`none == none`, `not (none != none)`, `null != none`, `none != null`,
		`not (null == none)`, `not (none == null)`,
		`type(none) == type<none>`, `type(none : opt<int>) == opt<int>`,
		`func($x:opt<int>){$x == none}(none)`,
		`func($x:opt<null>){none == $x}(none)`,
		`lookup(map {"present": null}, "present") != none`,
		`lookup(map {"present": null}, "missing") == none`,
		`none == lookup(map {"present": null}, "missing")`,
		`lookup(map {"present": none}, "present") != none`,
		`require(map {"present": none}, "present") == none`,
		`lookup(map {} : set<str>, "missing") == none`,
		`func($set:set<str>){lookup($set,"missing") == none}(map {})`,
		`type(func($xs:list<int>){$xs}([])) == list<int>`,
		`type([] + 2) == list<int>`, `type(not []) == list<bool>`,
		`type(()) == tuple<>`, `type(func(){none}) == func<(),none>`,
	} {
		t.Run(source, func(t *testing.T) {
			p := compilePlan(t, compiler, parse(t, source), nil)
			for range 2 {
				p = reloadProgram(t, compiler, p, nil, nil)
				if got, err := p.Eval(nil, nil); err != nil || got != true {
					t.Fatal(got, err)
				}
			}
		})
	}
}

func TestNullSetLookupRetainsPresence(t *testing.T) {
	p := compilePlan(t, plan.Compiler{Operations: code.Registry{}}, parse(t, `map {"a":null} : set<str>`), nil)
	if !p.Type().Equal(types.MapOf(types.StrType, types.NullType)) {
		t.Fatal(p.Type())
	}
	value, err := p.Eval(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	set := value.(store.Map[any, any])
	present, err := set.Lookup(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if payload, ok := present.Get(); !ok || payload != nil {
		t.Fatal("lost a present null", payload, ok)
	}
	missing, err := set.Lookup(t.Context(), "b")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := missing.Get(); ok {
		t.Fatal("missing entry is present")
	}
}

func TestRemovedTypesAreRejected(t *testing.T) {
	compiler := plan.Compiler{Operations: code.Registry{}}
	for _, source := range []string{`unit`, `never`, `type<unit>`, `type<never>`, `type<option<int>>`, `map {}`} {
		if _, err := compiler.Compile(parse(t, source), nil, nil); err == nil {
			t.Fatal("accepted", source)
		}
	}
}

package plan_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

func userSchema() (types.Type, types.Type) {
	user := types.RecordOf(map[string]types.Type{"age": types.IntType, "name": types.StrType})
	root := types.RecordOf(map[string]types.Type{"users": types.ListOf(user)})
	return user, root
}

func users() types.Record {
	return types.Record{"users": types.List{
		types.Record{"name": "Ada", "age": int64(18)},
		types.Record{"name": "Bo", "age": int64(16)},
		types.Record{"name": "Cy", "age": int64(25)},
	}}
}

func TestDocumentedProgram(t *testing.T) {
	_, root := userSchema()
	source := parse(t, `.users[.age >= $minimum].name`)
	wire := decode(t, `{".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}`)
	for _, tree := range []*expr.Tree{source, wire} {
		original := canonical(t, tree)
		program, err := plan.Compile(tree, root, map[string]types.Type{"minimum": types.IntType}, code.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if got := program.Type().String(); got != "list<str>" {
			t.Fatalf("result type: %s", got)
		}
		for _, tc := range []struct {
			minimum int64
			want    string
		}{{18, `["Ada","Cy"]`}, {21, `["Cy"]`}, {30, `[]`}, {18, `["Ada","Cy"]`}} {
			value, err := program.Eval(users(), types.Record{"minimum": tc.minimum})
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(value)
			if err != nil || string(got) != tc.want {
				t.Fatalf("minimum %d: %s, %v; want %s", tc.minimum, got, err, tc.want)
			}
		}
		// Resolution and checking must not annotate or otherwise change syntax.
		if canonical(t, tree) != original {
			t.Fatal("compilation mutated source tree")
		}
		data := program.SourceJSON()
		if !expr.Equal(tree, decode(t, string(data))) {
			t.Fatalf("checked syntax changed: %s, %v", data, err)
		}
		if _, err := plan.Compile(tree, root, map[string]types.Type{"minimum": types.StrType}, code.Registry{}); err == nil {
			t.Fatal("accepted an incompatible second compilation")
		}
		if _, err := program.Eval(users(), types.Record{"minimum": int64(18)}); err != nil {
			t.Fatalf("failed compilation invalidated the first program: %v", err)
		}
		// A caller editing the public parsed nodes cannot change an existing Program.
		tree.Root().(*expr.Field).Name = "missing"
		if _, err := program.Eval(users(), types.Record{"minimum": int64(18)}); err != nil {
			t.Fatalf("parsed tree aliases program: %v", err)
		}
	}
}

func TestCompileErrors(t *testing.T) {
	_, root := userSchema()
	for _, tc := range []struct {
		source string
		names  map[string]types.Type
		want   string
	}{
		{`.users[.age >= $minimum].name`, nil, "undefined $minimum"},
		{`.users[.age >= $minimum].name`, map[string]types.Type{"minimum": types.StrType}, "unsupported int >= str"},
		{`.users[.age].name`, nil, "predicate must be bool"},
		{`.users[.age >= 18].missing`, nil, `has no field "missing"`},
		{`.users.name[1]`, nil, "predicate must be bool"},
		{`.users[true].age.name`, nil, `int has no field "name"`},
		{`.users[1 >= "x"]`, nil, "unsupported int >= str"},
		{`.users[true and 1]`, nil, "requires bool operands"},
		{`.users[not .age]`, nil, "unsupported not int"},
		{`1[true]`, nil, "filter requires a list"},
		{`1.(.name)`, nil, "projection requires a list"},
		{`$f()`, map[string]types.Type{"f": types.AnyType}, "compilation is not implemented"},
		{`1e999`, nil, "overflows float"},
		{`9223372036854775808`, nil, "overflows int"},
		{`1 + true`, nil, "unsupported int + bool"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			if _, err := plan.Compile(parse(t, tc.source), root, tc.names, code.Registry{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := plan.Compile(parse(t, `$`), nil, nil, code.Registry{}); err == nil {
		t.Fatal("accepted an undeclared context")
	}
	if _, err := plan.Compile(parse(t, `1`), nil, map[string]types.Type{"bad-name": types.IntType}, code.Registry{}); err == nil {
		t.Fatal("accepted invalid external name")
	}
}

func TestCompileNilTypePanics(t *testing.T) {
	tree := parse(t, "1")
	for label, typ := range map[string]types.Type{"nil": nil, "typedNil": (*types.ListType)(nil)} {
		for _, target := range []string{"input", "external"} {
			if typ == nil && target == "input" {
				continue // A nil input schema explicitly leaves the context unbound.
			}
			t.Run(label+"/"+target, func(t *testing.T) {
				defer func() {
					if recover() == nil {
						t.Fatal("expected a panic for a nil type")
					}
				}()
				if target == "input" {
					plan.
						Compile(tree, typ, nil, code.Registry{})
				} else {
					plan.
						Compile(tree, nil, map[string]types.Type{"x": typ}, code.Registry{})
				}
			})
		}
	}
}

func TestNullInput(t *testing.T) {
	p, err := plan.Compile(parse(t, "$"), types.NullType, nil, code.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != nil || p.Type() != types.NullType {
		t.Fatalf("expected a bound null input, got %v, %v, %v", p.Type(), got, err)
	}
}

func TestRuntimeValidation(t *testing.T) {
	_, root := userSchema()
	p, err := plan.Compile(parse(t, `.users[.age >= $minimum].name`), root, map[string]types.Type{"minimum": types.IntType}, code.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input lang.Value
		vars  types.Record
		want  string
	}{
		{users(), nil, "missing value for $minimum"},
		{users(), types.Record{"minimum": "18"}, "expected int"},
		{types.Record{}, types.Record{"minimum": int64(18)}, `missing field "users"`},
		{types.Record{"users": types.List{int64(1)}}, types.Record{"minimum": int64(18)}, "expected {"},
		{types.Record{"users": types.List{types.Record{"age": 18, "name": "Ada"}}}, types.Record{"minimum": int64(18)}, "expected int"},
		{types.Record{"users": types.List{}, "other": 1}, types.Record{"minimum": int64(18)}, "unknown field"},
	} {
		if _, err := p.Eval(tc.input, tc.vars); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
	if result, err := p.Eval(map[string]any{"users": []any{map[string]any{"age": int64(20), "name": "Ada"}}}, types.Record{"minimum": int64(18)}); err != nil {
		t.Fatal(err)
	} else if data, _ := json.Marshal(result); string(data) != `["Ada"]` {
		t.Fatalf("Go container integration: %s", data)
	}
	if result, err := p.Eval(types.Record{"users": types.List{}}, types.Record{"minimum": int64(18)}); err != nil {
		t.Fatal(err)
	} else if data, _ := json.Marshal(result); string(data) != `[]` {
		t.Fatalf("empty shape: %s", data)
	}
}

func TestNestedContextsAndShape(t *testing.T) {
	user, _ := userSchema()
	group := types.RecordOf(map[string]types.Type{"label": types.StrType, "users": types.ListOf(user)})
	root := types.RecordOf(map[string]types.Type{"groups": types.ListOf(group)})
	input := types.Record{"groups": types.List{
		types.Record{"label": "first", "users": users()["users"]},
		types.Record{"label": "empty", "users": types.List{}},
	}}
	for _, tc := range []struct{ source, want string }{
		{`.groups.(.users[.age >= $minimum].name)`, `[["Ada","Cy"],[]]`},
		{`.groups.({before:.label, picked:.users[.age >= $minimum].name, after:.label})`, `[{"after":"first","before":"first","picked":["Ada","Cy"]},{"after":"empty","before":"empty","picked":[]}]`},
		{`.groups.users`, `[[{"age":18,"name":"Ada"},{"age":16,"name":"Bo"},{"age":25,"name":"Cy"}],[]]`},
	} {
		p, err := plan.Compile(parse(t, tc.source), root, map[string]types.Type{"minimum": types.IntType}, code.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		v, err := p.Eval(input, types.Record{"minimum": int64(18)})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(v); string(got) != tc.want {
			t.Fatalf("%s: %s, want %s", tc.source, got, tc.want)
		}
	}
	if _, err := plan.Compile(parse(t, `.groups.users.name`), root, nil, code.Registry{}); err == nil {
		t.Fatal("implicitly projected through two collection layers")
	}
}

func TestScalarAndConstruction(t *testing.T) {
	for _, tc := range []struct{ source, value, typ string }{
		{`"z" >= "a"`, `true`, "bool"},
		{`-2 >= -1`, `false`, "bool"},
		{`-(1)`, `-1`, "int"},
		{`not false`, `true`, "bool"},
		{`[]`, `[]`, "list<any>"},
		{`[1,"x",null]`, `[1,"x",null]`, "list<any>"},
		{`[{name:"Ada"}].name`, `["Ada"]`, "list<str>"},
		{`{name:"Ada"}.name`, `"Ada"`, "str"},
		{`[1,2,3][$ >= 2]`, `[2,3]`, "list<int>"},
	} {
		p, err := plan.Compile(parse(t, tc.source), nil, nil, code.Registry{})
		if err != nil {
			t.Fatalf("%s: %v", tc.source, err)
		}
		if p.Type().String() != tc.typ {
			t.Errorf("%s: got type %s, want %s", tc.source, p.Type(), tc.typ)
		}
		v, err := p.Eval(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(v); string(got) != tc.value {
			t.Errorf("%s: got %s, want %s", tc.source, got, tc.value)
		}
	}
}

func TestShortCircuit(t *testing.T) {
	overflow := `(-( -9223372036854775808)) >= 0`
	for _, tc := range []struct {
		source string
		fails  bool
	}{
		{`false and (` + overflow + `)`, false},
		{`true or (` + overflow + `)`, false},
		{`true and (` + overflow + `)`, true},
		{`false or (` + overflow + `)`, true},
	} {
		p, err := plan.Compile(parse(t, tc.source), nil, nil, code.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Eval(nil, nil); (err != nil) != tc.fails {
			t.Fatalf("%s: %v", tc.source, err)
		}
	}
}

func TestConcurrentCompilationAndEvaluation(t *testing.T) {
	trees := []*expr.Tree{parse(t, `$x >= $y`), parse(t, `intr("Ge")($x, $y)`)}
	var wg sync.WaitGroup
	errors := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			kind := types.IntType
			vars := types.Record{"x": int64(2), "y": int64(1)}
			if i%2 == 1 {
				kind, vars = types.StrType, types.Record{"x": "b", "y": "a"}
			}
			p, err := plan.Compile(trees[(i/2)%len(trees)], nil, map[string]types.Type{"x": kind, "y": kind}, code.Registry{})
			if err != nil {
				errors <- err
				return
			}
			for range 10 {
				v, err := p.Eval(nil, vars)
				if err != nil || v != true {
					errors <- fmt.Errorf("result %v: %v", v, err)
					return
				}
			}
		})
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	_, root := userSchema()
	p, err := plan.Compile(parse(t, `.users[.age >= $minimum].name`), root, map[string]types.Type{"minimum": types.IntType}, code.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		wg.Go(func() {
			minimum := int64(18 + i)
			if _, err := p.Eval(users(), types.Record{"minimum": minimum}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestTypeDescriptors(t *testing.T) {
	fields := map[string]types.Type{"name": types.StrType}
	a := types.RecordOf(fields)
	fields["name"] = types.IntType
	b := types.RecordOf(map[string]types.Type{"name": types.StrType})
	if !a.Equal(b) || !types.ListOf(a).Equal(types.ListOf(b)) {
		t.Fatal("structural type equality depends on allocation")
	}
	returned := a.Fields()
	returned["name"] = types.IntType
	if !a.Equal(b) {
		t.Fatal("schema storage is mutable through Fields")
	}
	if types.ListOf(a).Element() != a {
		t.Fatal("incorrect list element descriptor")
	}
	if types.IntType.Equal(types.StrType) || a.Equal(types.ListOf(b)) {
		t.Fatal("distinct types compare equal")
	}
	if err := types.NoneType.Validate(int64(1)); err == nil {
		t.Fatal("none accepted a present value")
	}
}

func ExampleCompile() {
	tree, err := expr.Parse(`.users[.age >= $minimum].name`)
	if err != nil {
		panic(err)
	}
	user := types.RecordOf(map[string]types.Type{"age": types.IntType, "name": types.StrType})
	root := types.RecordOf(map[string]types.Type{"users": types.ListOf(user)})
	program, err := plan.Compile(tree, root, map[string]types.Type{"minimum": types.IntType}, code.Registry{})
	if err != nil {
		panic(err)
	}
	input := types.Record{"users": types.List{
		types.Record{"name": "Ada", "age": int64(18)},
		types.Record{"name": "Bo", "age": int64(16)},
		types.Record{"name": "Cy", "age": int64(25)},
	}}
	for _, minimum := range []int64{18, 21, 30} {
		value, err := program.Eval(input, types.Record{"minimum": minimum})
		if err != nil {
			panic(err)
		}
		data, err := json.Marshal(value)
		if err != nil {
			panic(err)
		}
		fmt.Println(minimum, string(data))
	}
	// Output:
	// 18 ["Ada","Cy"]
	// 21 ["Cy"]
	// 30 []
}

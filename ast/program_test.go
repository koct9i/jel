package ast_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/koct9i/jel/ast"
	"github.com/koct9i/jel/types"
)

func userSchema() (ast.Type, ast.Type) {
	user := ast.RecordOf(map[string]ast.Type{"age": ast.IntType, "name": ast.StringType})
	root := ast.RecordOf(map[string]ast.Type{"users": ast.ArrayOf(user)})
	return user, root
}

func users() ast.Record {
	return ast.Record{"users": ast.Array{
		ast.Record{"name": "Ada", "age": int64(18)},
		ast.Record{"name": "Bo", "age": int64(16)},
		ast.Record{"name": "Cy", "age": int64(25)},
	}}
}

func TestDocumentedProgram(t *testing.T) {
	_, root := userSchema()
	source := parse(t, `users[age >= $minimum].name`)
	wire := decode(t, `{".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}`)
	for _, tree := range []*ast.Tree{source, wire} {
		original := canonical(t, tree)
		program, err := tree.Compile(root, map[string]ast.Type{"minimum": ast.IntType})
		if err != nil {
			t.Fatal(err)
		}
		if got := program.Type().String(); got != "Array<String>" {
			t.Fatalf("result type: %s", got)
		}
		for _, tc := range []struct {
			minimum int64
			want    string
		}{{18, `["Ada","Cy"]`}, {21, `["Cy"]`}, {30, `[]`}, {18, `["Ada","Cy"]`}} {
			value, err := program.Eval(users(), ast.Record{"minimum": tc.minimum})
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
		data, err := json.Marshal(program)
		if err != nil || !ast.Equal(tree, decode(t, string(data))) {
			t.Fatalf("checked syntax changed: %s, %v", data, err)
		}
		if _, err := tree.Compile(root, map[string]ast.Type{"minimum": ast.StringType}); err == nil {
			t.Fatal("accepted an incompatible second compilation")
		}
		if _, err := program.Eval(users(), ast.Record{"minimum": int64(18)}); err != nil {
			t.Fatalf("failed compilation invalidated the first program: %v", err)
		}
		// A caller editing the public parsed nodes cannot change an existing Program.
		tree.Root().(*ast.Field).Name = "missing"
		if _, err := program.Eval(users(), ast.Record{"minimum": int64(18)}); err != nil {
			t.Fatalf("parsed tree aliases program: %v", err)
		}
	}
}

func TestCompileErrors(t *testing.T) {
	_, root := userSchema()
	for _, tc := range []struct {
		source string
		names  map[string]ast.Type
		want   string
	}{
		{`users[age >= $minimum].name`, nil, "undefined $minimum"},
		{`users[age >= $minimum].name`, map[string]ast.Type{"minimum": ast.StringType}, "unsupported Int >= String"},
		{`users[age].name`, nil, "predicate must be Bool"},
		{`users[age >= 18].missing`, nil, `has no field "missing"`},
		{`users.name[1]`, nil, "predicate must be Bool"},
		{`users[true].age.name`, nil, `Int has no field "name"`},
		{`users[1 >= "x"]`, nil, "unsupported Int >= String"},
		{`users[true and 1]`, nil, "requires Bool operands"},
		{`users[not age]`, nil, "unsupported @not Int"},
		{`1[true]`, nil, "filter requires an Array"},
		{`1.(name)`, nil, "projection requires an Array"},
		{`map {}`, nil, "compilation is not implemented"},
		{`$f()`, map[string]ast.Type{"f": ast.AnyType}, "compilation is not implemented"},
		{`1e999`, nil, "overflows Float"},
		{`9223372036854775808`, nil, "overflows Int"},
		{`1 + true`, nil, "unsupported Int + Bool"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			if _, err := parse(t, tc.source).Compile(root, tc.names); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := parse(t, `$`).Compile(types.NeverType, nil); err == nil {
		t.Fatal("accepted an undeclared context")
	}
	if _, err := parse(t, `1`).Compile(types.NeverType, map[string]ast.Type{"bad-name": ast.IntType}); err == nil {
		t.Fatal("accepted invalid external name")
	}
}

func TestCompileNilTypePanics(t *testing.T) {
	tree := parse(t, "1")
	for label, typ := range map[string]ast.Type{"nil": nil, "typedNil": (*types.ArrayType)(nil)} {
		for _, target := range []string{"input", "external"} {
			t.Run(label+"/"+target, func(t *testing.T) {
				defer func() {
					if recover() == nil {
						t.Fatal("expected a panic for a nil Type")
					}
				}()
				if target == "input" {
					tree.Compile(typ, nil)
				} else {
					tree.Compile(types.NeverType, map[string]ast.Type{"x": typ})
				}
			})
		}
	}
}

func TestNullInput(t *testing.T) {
	p, err := parse(t, "$").Compile(types.NullType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || got != nil || p.Type() != types.NullType {
		t.Fatalf("expected a bound null input, got %v, %v, %v", p.Type(), got, err)
	}
}

func TestRuntimeValidation(t *testing.T) {
	_, root := userSchema()
	p, err := parse(t, `users[age >= $minimum].name`).Compile(root, map[string]ast.Type{"minimum": ast.IntType})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input ast.Value
		vars  ast.Record
		want  string
	}{
		{users(), nil, "missing value for $minimum"},
		{users(), ast.Record{"minimum": "18"}, "expected Int"},
		{ast.Record{}, ast.Record{"minimum": int64(18)}, `missing field "users"`},
		{ast.Record{"users": ast.Array{int64(1)}}, ast.Record{"minimum": int64(18)}, "expected {"},
		{ast.Record{"users": ast.Array{ast.Record{"age": 18, "name": "Ada"}}}, ast.Record{"minimum": int64(18)}, "expected Int"},
		{ast.Record{"users": ast.Array{}, "other": 1}, ast.Record{"minimum": int64(18)}, "unknown field"},
	} {
		if _, err := p.Eval(tc.input, tc.vars); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
	if result, err := p.Eval(map[string]any{"users": []any{map[string]any{"age": int64(20), "name": "Ada"}}}, ast.Record{"minimum": int64(18)}); err != nil {
		t.Fatal(err)
	} else if data, _ := json.Marshal(result); string(data) != `["Ada"]` {
		t.Fatalf("Go container integration: %s", data)
	}
	if result, err := p.Eval(ast.Record{"users": ast.Array{}}, ast.Record{"minimum": int64(18)}); err != nil {
		t.Fatal(err)
	} else if data, _ := json.Marshal(result); string(data) != `[]` {
		t.Fatalf("empty shape: %s", data)
	}
}

func TestNestedContextsAndShape(t *testing.T) {
	user, _ := userSchema()
	group := ast.RecordOf(map[string]ast.Type{"label": ast.StringType, "users": ast.ArrayOf(user)})
	root := ast.RecordOf(map[string]ast.Type{"groups": ast.ArrayOf(group)})
	input := ast.Record{"groups": ast.Array{
		ast.Record{"label": "first", "users": users()["users"]},
		ast.Record{"label": "empty", "users": ast.Array{}},
	}}
	for _, tc := range []struct{ source, want string }{
		{`groups.(users[age >= $minimum].name)`, `[["Ada","Cy"],[]]`},
		{`groups.({before:label, picked:users[age >= $minimum].name, after:label})`, `[{"after":"first","before":"first","picked":["Ada","Cy"]},{"after":"empty","before":"empty","picked":[]}]`},
		{`groups.users`, `[[{"age":18,"name":"Ada"},{"age":16,"name":"Bo"},{"age":25,"name":"Cy"}],[]]`},
	} {
		p, err := parse(t, tc.source).Compile(root, map[string]ast.Type{"minimum": ast.IntType})
		if err != nil {
			t.Fatal(err)
		}
		v, err := p.Eval(input, ast.Record{"minimum": int64(18)})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(v); string(got) != tc.want {
			t.Fatalf("%s: %s, want %s", tc.source, got, tc.want)
		}
	}
	if _, err := parse(t, `groups.users.name`).Compile(root, nil); err == nil {
		t.Fatal("implicitly projected through two collection layers")
	}
}

func TestScalarAndConstruction(t *testing.T) {
	for _, tc := range []struct{ source, value, typ string }{
		{`"z" >= "a"`, `true`, "Bool"},
		{`-2 >= -1`, `false`, "Bool"},
		{`-(1)`, `-1`, "Int"},
		{`not false`, `true`, "Bool"},
		{`[]`, `[]`, "Array<Never>"},
		{`[1,"x",null]`, `[1,"x",null]`, "Array<Any>"},
		{`[{name:"Ada"}].name`, `["Ada"]`, "Array<String>"},
		{`{name:"Ada"}.name`, `"Ada"`, "String"},
		{`[1,2,3][$ >= 2]`, `[2,3]`, "Array<Int>"},
	} {
		p, err := parse(t, tc.source).Compile(types.NeverType, nil)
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
		p, err := parse(t, tc.source).Compile(types.NeverType, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Eval(nil, nil); (err != nil) != tc.fails {
			t.Fatalf("%s: %v", tc.source, err)
		}
	}
}

func TestConcurrentCompilationAndEvaluation(t *testing.T) {
	tree := parse(t, `$x >= $y`)
	var wg sync.WaitGroup
	errors := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			kind := ast.IntType
			vars := ast.Record{"x": int64(2), "y": int64(1)}
			if i%2 == 1 {
				kind, vars = ast.StringType, ast.Record{"x": "b", "y": "a"}
			}
			p, err := tree.Compile(types.NeverType, map[string]ast.Type{"x": kind, "y": kind})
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
	p, err := parse(t, `users[age >= $minimum].name`).Compile(root, map[string]ast.Type{"minimum": ast.IntType})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		wg.Go(func() {
			minimum := int64(18 + i)
			if _, err := p.Eval(users(), ast.Record{"minimum": minimum}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestTypeDescriptors(t *testing.T) {
	fields := map[string]ast.Type{"name": ast.StringType}
	a := ast.RecordOf(fields)
	fields["name"] = ast.IntType
	b := ast.RecordOf(map[string]ast.Type{"name": ast.StringType})
	if !a.Equal(b) || !ast.ArrayOf(a).Equal(ast.ArrayOf(b)) {
		t.Fatal("structural type equality depends on allocation")
	}
	returned := a.Fields()
	returned["name"] = ast.IntType
	if !a.Equal(b) {
		t.Fatal("schema storage is mutable through Fields")
	}
	if ast.ArrayOf(a).Element() != a {
		t.Fatal("incorrect Array element descriptor")
	}
	if ast.IntType.Equal(ast.StringType) || a.Equal(ast.ArrayOf(b)) {
		t.Fatal("distinct types compare equal")
	}
	if err := ast.NeverType.Validate(int64(1)); err == nil {
		t.Fatal("Never accepted a value")
	}
}

func ExampleTree_Compile() {
	tree, err := ast.Parse(`users[age >= $minimum].name`)
	if err != nil {
		panic(err)
	}
	user := ast.RecordOf(map[string]ast.Type{"age": ast.IntType, "name": ast.StringType})
	root := ast.RecordOf(map[string]ast.Type{"users": ast.ArrayOf(user)})
	program, err := tree.Compile(root, map[string]ast.Type{"minimum": ast.IntType})
	if err != nil {
		panic(err)
	}
	input := ast.Record{"users": ast.Array{
		ast.Record{"name": "Ada", "age": int64(18)},
		ast.Record{"name": "Bo", "age": int64(16)},
		ast.Record{"name": "Cy", "age": int64(25)},
	}}
	for _, minimum := range []int64{18, 21, 30} {
		value, err := program.Eval(input, ast.Record{"minimum": minimum})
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

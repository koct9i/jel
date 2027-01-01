package expr_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
)

func decode(t *testing.T, data string) *expr.Tree {
	t.Helper()
	tree, err := expr.DecodeJSON([]byte(data))
	if err != nil {
		t.Fatalf("DecodeJSON(%s): %v", data, err)
	}
	return tree
}

func parse(t *testing.T, source string) *expr.Tree {
	t.Helper()
	tree, err := expr.Parse(source)
	if err != nil {
		t.Fatalf("Parse(%q): %v", source, err)
	}
	return tree
}

func canonical(t *testing.T, tree *expr.Tree) string {
	t.Helper()
	data, err := expr.EncodeJSON(tree)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTextAndJSON(t *testing.T) {
	cases := []struct{ source, json string }{
		{`.users[.age >= 18].name`, `{".":[{"[]":[{".":"users"},{">=":[{".":"age"},18]}]},"name"]}`},
		{`.users[.age >= $minimum].name`, `{".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}`},
		{`$`, `{"$":null}`},
		{`$ and true`, `{"and":[{"$":null},true]}`},
		{`$ or false`, `{"or":[{"$":null},false]}`},
		{`$and()`, `{"$and":[]}`},
		{`$_x2`, `{"$":"_x2"}`},
		{`$минимум`, `{"$":"минимум"}`},
		{`"$limit"`, `{"str":"$limit"}`},
		{`[true, false, null, none]`, `[true,false,null,{"none":null}]`},
		{`[]`, `[]`},
		{`[1,]`, `[1]`},
		{`[1,2,]`, `[1,2]`},
		{"[\n1, // last item\n]", `[1]`},
		{`{}`, `{}`},
		{`map {}`, `{"map":[]}`},
		{`map {"a": 1, "b": 2}`, `{"map":[[{"str":"a"},1],[{"str":"b"},2]]}`},
		{`map {"a": 1,}`, `{"map":[[{"str":"a"},1]]}`},
		{`map {"a": 1, "b": 2,}`, `{"map":[[{"str":"a"},1],[{"str":"b"},2]]}`},
		{"map {\n\"a\": 1, // last entry\n}", `{"map":[[{"str":"a"},1]]}`},
		{`map {(1,2,): [3,],}`, `{"map":[[{"tuple":[1,2]},[3]]]}`},
		{`map {1+2: 3*4}`, `{"map":[[{"+":[1,2]},{"*":[3,4]}]]}`},
		{`map {$key: $value : int}`, `{"map":[[{"$":"key"},{":":[{"$":"value"},"int"]}]]}`},
		{`map {($key : int): $value}`, `{"map":[[{":":[{"$":"key"},"int"]},{"$":"value"}]]}`},
		{`map {$key ~> int: "value"}`, `{"map":[[{"~>":[{"$":"key"},"int"]},{"str":"value"}]]}`},
		{`map {$key ~> {id: int}: 3}`, `{"map":[[{"~>":[{"$":"key"},{"type":{"record":{"id":"int"}}}]},3]]}`},
		{`map {$f($key : int): map {"nested": $value}}`, `{"map":[[{"$f":[{":":[{"$":"key"},"int"]}]},{"map":[[{"str":"nested"},{"$":"value"}]]}]]}`},
		{`.account.owner.address.city`, `{".":[{".":"account"},"owner","address","city"]}`},
		{`$user.name`, `{".":[{"$":"user"},"name"]}`},
		{`."two words".""`, `{".":[{".":"two words"},""]}`},
		{`.true`, `{".":"true"}`},
		{`.users[.active]`, `{"[]":[{".":"users"},{".":"active"}]}`},
		{`.users.(.age * 2)`, `{".()":[{".":"users"},{"*":[{".":"age"},2]}]}`},
		{`.users.orders[.active]`, `{"[]":[{".":[{".":"users"},"orders"]},{".":"active"}]}`},
		{`.users.(.orders[.active])`, `{".()":[{".":"users"},{"[]":[{".":"orders"},{".":"active"}]}]}`},
		{`-.x`, `{"-":[{".":"x"}]}`},
		{`-(1)`, `{"-":[1]}`},
		{`-1`, `-1`},
		{`-0`, `-0`},
		{`1.2300e+99`, `1.2300e+99`},
		{`123456789012345678901234567890`, `123456789012345678901234567890`},
		{`.a - .b - .c`, `{"-":[{"-":[{".":"a"},{".":"b"}]},{".":"c"}]}`},
		{`.a - (.b - .c)`, `{"-":[{".":"a"},{"-":[{".":"b"},{".":"c"}]}]}`},
		{`.a + .b * .c / .d % .e`, `{"+":[{".":"a"},{"%":[{"/":[{"*":[{".":"b"},{".":"c"}]},{".":"d"}]},{".":"e"}]}]}`},
		{`.a == .b`, `{"==":[{".":"a"},{".":"b"}]}`},
		{`1==2`, `{"==":[1,2]}`},
		{`list<int>==list<int>`, `{"==":[{"type":{"list":"int"}},{"type":{"list":"int"}}]}`},
		{`list<list<int>>==list<list<int>>`, `{"==":[{"type":{"list":{"list":"int"}}},{"type":{"list":{"list":"int"}}}]}`},
		{`type<list<int>>==list<int>`, `{"==":[{"type":{"list":"int"}},{"type":{"list":"int"}}]}`},
		{`list<int>!=list<str>`, `{"!=":[{"type":{"list":"int"}},{"type":{"list":"str"}}]}`},
		{`1>=2`, `{">=":[1,2]}`},
		{`(==)`, `{"operator":"=="}`},
		{`(==)(1, 2)`, `{"()":[{"operator":"=="},1,2]}`},
		{`.a != .b`, `{"!=":[{".":"a"},{".":"b"}]}`},
		{`.a < .b`, `{"<":[{".":"a"},{".":"b"}]}`},
		{`.a <= .b`, `{"<=":[{".":"a"},{".":"b"}]}`},
		{`.a > .b`, `{">":[{".":"a"},{".":"b"}]}`},
		{`not .a and .b or .c`, `{"or":[{"and":[{"not":[{".":"a"}]},{".":"b"}]},{".":"c"}]}`},
		{`(.age >= $minimum and .active) or $override`, `{"or":[{"and":[{">=":[{".":"age"},{"$":"minimum"}]},{".":"active"}]},{"$":"override"}]}`},
		{`$now()`, `{"$now":[]}`},
		{`$f(1, 2)`, `{"()":[{"$":"f"},1,2]}`},
		{`$sum([1, 2])`, `{"$sum":[[1,2]]}`},
		{`$factory(1)(2)`, `{"()":[{"$factory":[1]},2]}`},
		{`$(1)`, `{"()":[{"$":null},1]}`},
		{`(func($x) {$x})(1)`, `{"()":[{"func":{"params":["x"],"body":{"$":"x"}}},1]}`},
		{`.orders[.status == "completed"].(.quantity * .price) ~> $sum()`, `{"~>":[{".()":[{"[]":[{".":"orders"},{"==":[{".":"status"},{"str":"completed"}]}]},{"*":[{".":"quantity"},{".":"price"}]}]},{"$sum":[]}]}`},
		{`.x ~> $f(1) ~> $g()`, `{"~>":[{"~>":[{".":"x"},{"$f":[1]}]},{"$g":[]}]}`},
		{`{label: "age", value: .age, adult: .age >= 18}`, `{"label":{"str":"age"},"value":{".":"age"},"adult":{">=":[{".":"age"},18]}}`},
		{`{"+": 3}`, `{"record":{"+":3}}`},
		{`map {{host: "a", region: "eu"}: 10, {host: "b", region: "eu"}: $load}`, `{"map":[[{"host":{"str":"a"},"region":{"str":"eu"}},10],[{"host":{"str":"b"},"region":{"str":"eu"}},{"$":"load"}]]}`},
		{`func($x: int, $factor) { $x * $factor }`, `{"func":{"params":[{"name":"x","type":"int"},"factor"],"body":{"*":[{"$":"x"},{"$":"factor"}]}}}`},
		{`func() { none }`, `{"func":{"params":[],"body":{"none":null}}}`},
		{`($minimum : int := 18; $adults := .users[.age >= $minimum]; $adults.{id: .id, name: .name})`, `{"block":[{":=":[{"name":"minimum","type":"int"},18]},{":=":["adults",{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]}]},{".()":[{"$":"adults"},{"id":{".":"id"},"name":{".":"name"}}]}]}`},
		{`map {} : map<{host: Hostname, time: timestamp}, float>`, `{":":[{"map":[]},{"map":[{"record":{"host":"Hostname","time":"timestamp"}},"float"]}]}`},
		{`[] : list<opt<str>>`, `{":":[[],{"list":{"opt":"str"}}]}`},
		{`$f : func<int, bool>`, `{":":[{"$":"f"},{"->":["int","bool"]}]}`},
		{`$x : A | B & C | D`, `{":":[{"$":"x"},{"|":["A",{"&":["B","C"]},"D"]}]}`},
		{`$x : (A | B) | (C | D)`, `{":":[{"$":"x"},{"|":[{"|":["A","B"]},{"|":["C","D"]}]}]}`},
		{`$x : custom.Box<core.int>`, `{":":[{"$":"x"},{"custom.Box":"core.int"}]}`},
		{"/* begin */ .users[\n .age >= 18 // comment\n].name", `{".":[{"[]":[{".":"users"},{">=":[{".":"age"},18]}]},"name"]}`},
	}
	for _, tc := range cases {
		t.Run(tc.source, func(t *testing.T) {
			text := parse(t, tc.source)
			wire := decode(t, tc.json)
			if !expr.Equal(text, wire) {
				t.Fatalf("source: %s\nJSON:   %s", canonical(t, text), canonical(t, wire))
			}
			for _, tree := range []*expr.Tree{text, wire} {
				formatted, err := expr.Format(tree)
				if err != nil {
					t.Fatal(err)
				}
				if got := parse(t, formatted); !expr.Equal(tree, got) {
					t.Fatalf("format %q: got %s, want %s", formatted, canonical(t, got), canonical(t, tree))
				}
				normal, err := expr.Normalize(tree)
				if err != nil {
					t.Fatal(err)
				}
				if twice, err := expr.Normalize(normal); err != nil || !expr.Equal(normal, twice) {
					t.Fatalf("normalization is not idempotent: %v", err)
				}
			}
		})
	}
}

func TestCanonicalJSON(t *testing.T) {
	cases := []struct{ input, want string }{
		{`{"()":[{"$":"f"},{".":[{".":[{".":"user"},"address"]},"city"]}]}`, `{"$f":[{".":[{".":"user"},"address","city"]}]}`},
		{`{"~>":[{"~>":[0,{"$f":[]}]},{"$g":[]},{"$h":[]}]}`, `{"~>":[0,{"$f":[]},{"$g":[]},{"$h":[]}]}`},
		{`{"record":{"hello":1}}`, `{"hello":1}`},
		{`{"literal":{"+":[1,2]}}`, `{"record":{"+":[1,2]}}`},
		{`{"literal":{"$":"x"}}`, `{"record":{"$":{"str":"x"}}}`},
		{`{"literal":{"or":[{"type":"int"}]}}`, `{"record":{"or":[{"record":{"type":{"str":"int"}}}]}}`},
		{`{"record":{"+":{"+":[1,2]}}}`, `{"record":{"+":{"+":[1,2]}}}`},
		{`{"$f":[[1,2]]}`, `{"$f":[[1,2]]}`},
		{`{"z":1,"a":2}`, `{"a":2,"z":1}`},
		{`{"$x":[],"@unknown":3}`, `{"$x":[],"@unknown":3}`},
		{`{"":1}`, `{"":1}`},
		{`{"record":{"and":[1,2]}}`, `{"record":{"and":[1,2]}}`},
		{`{"! word":1}`, `{"! word":1}`},
		{`{"type":{"func":["int","bool"]}}`, `{"type":{"->":["int","bool"]}}`},
		{`{"map":[[{"str":"b"},1],[{"str":"a"},2],[{"str":"b"},3]]}`, `{"map":[[{"str":"b"},1],[{"str":"a"},2],[{"str":"b"},3]]}`},
		{`{"$":null}`, `{"$":null}`},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			tree := decode(t, tc.input)
			if got := canonical(t, tree); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
			if got := canonical(t, decode(t, tc.want)); got != tc.want {
				t.Fatalf("not idempotent: %s", got)
			}
		})
	}
}

func TestJSONValidation(t *testing.T) {
	invalid := []string{
		``, `{`, `1 2`, `[] {}`, `{"x":}`, `01`, `1e`, `NaN`,
		`{"+":[1]}`, `{"+":[1,2,3]}`, `{"-":[]}`, `{"-":[1,2,3]}`, `{"*":null}`,
		`{"not":[1,2]}`, `{"and":[true]}`, `{"or":false}`,
		`{"=":[1,2]}`, `{"operator":"="}`, `{"==":[1]}`, `{"==":[1,2,3]}`,
		`{"()":[]}`, `{"$sum":42}`, `{"$sum":null}`, `{"$sum":{}}`,
		`{"$":""}`, `{"$":1}`, `{"$":"bad-name"}`, `{"$bad-name":[]}`, `{"$$x":[]}`,
		`{".":[]}`, `{".":[1]}`, `{".":[1,{}]}`, `{".":null}`, `{"[]":[[]]}`, `{".()":[[]]}`,
		`{"none":[]}`, `{"record":[]}`, `{"map":null}`, `{"map":[[1]]}`, `{"map":[[1,2,3]]}`,
		`{"!?":[]}`, `{"!":[]}`, `{"->":[1,2]}`, `{":=":["x",1]}`,
		`{"~>":[1]}`, `{"~>":[1,[]]}`,
		`{"func":{"params":[]}}`, `{"func":{"params":[],"body":1,"extra":2}}`,
		`{"func":{"params":null,"body":1}}`, `{"func":{"params":["$x"],"body":1}}`,
		`{"func":{"params":[{"name":"x"}],"body":1}}`,
		`{"func":{"params":[{"name":"x","type":"int","extra":1}],"body":1}}`,
		`{"block":[]}`, `{"block":[1,2]}`, `{"block":[{":=":["x",1]}]}`,
		`{"block":[{":=":["x"]},1]}`, `{"block":[{":=":["$x",1]},1]}`,
		`{":":[1]}`, `{":":[1,42]}`, `{":":[1,""]}`, `{"type":[]}`,
		`{"type":{"list":["int"]}}`, `{"type":{"opt":[]}}`, `{"type":{"bag":["int","int"]}}`,
		`{"type":{"map":"int"}}`, `{"type":{"->":["int"]}}`, `{"type":{"|":["int"]}}`,
		`{"type":{"&":[]}}`, `{"type":{"int":"str","bool":"int"}}`,
		`{"type":{"record":[]}}`, `{"type":{"record":{"x":42}}}`, `{"type":{"@unknown":"int"}}`,
		`{"$":"x","$":"y"}`, `{"a":1,"\u0061":2}`, `{"x":{"y":1,"y":2}}`,
		`{"literal":{"x":1,"x":2}}`, `{"type":{"record":{"x":"int","x":"str"}}}`,
	}
	for _, data := range invalid {
		t.Run(data, func(t *testing.T) {
			if _, err := expr.DecodeJSON([]byte(data)); err == nil {
				t.Fatalf("accepted invalid JSON AST %s", data)
			}
		})
	}
	// Recognition does not depend on a standard library or a runtime schema.
	for _, data := range []string{`{"$unknown":[]}`, `{"[]":[[1,2],0]}`, `{"literal":{"@unknown":[]}}`, `{"block":[1]}`} {
		decode(t, data)
	}
}

func TestTextValidation(t *testing.T) {
	for _, src := range []string{
		``, `users[`, `users[]`, `users.`, `(1`, `1)`, `a +`, `a > = b`, `a ! b`, `1 2`,
		`1 = 1`, `(=)`, `1===1`, `1= =1`, `list<int>===list<int>`,
		`"bad\q"`, `"unterminated`, `/* unterminated`, `01`, `1e`, `0xFF`, `+1`,
		`[,]`, `[,1]`, `[1,,]`, `[1,,2]`, `[1 2]`, `{x:1,x:2}`, `{x 1}`, `map {1}`, `map {1:}`,
		`map {,}`, `map {,1: 2}`, `map {1: 2,,}`, `map {1: 2,,3: 4}`,
		`map {: 1}`, `map {1 => 2}`, `map {($key : int):}`, `map {$key ~> int:}`,
		`func(x) {x}`, `func($) {1}`, `func($ x) {1}`, `func($x,){1}`, `func($x) {}`, `func($x) 1`,
		`$f(1,)`, `$f(_,)`,
		`($x := 1)`, `($x := 1;)`, `$x := 1`,
		`1 : list<int,>`, `1 : list<int,str>`, `1 : map<int>`, `1 : {x:int,x:str}`, `1 : {x}`, `1 : list<>`, `1 : list<int`,
		string([]byte{0xff}),
	} {
		t.Run(src, func(t *testing.T) {
			if _, err := expr.Parse(src); err == nil {
				t.Fatalf("accepted invalid source %q", src)
			}
		})
	}
}

func TestPrecision(t *testing.T) {
	for _, n := range []string{
		`9007199254740993`, `9223372036854775808`, `-9223372036854775809`,
		`1234567890123456789012345678901234567890`, `0.12345678901234567890123456789`,
		`1.230000`, `1e1000000000`, `-0`, `-0.0`, `1E-001`,
	} {
		if got := canonical(t, decode(t, n)); got != n {
			t.Errorf("number changed: got %s, want %s", got, n)
		}
	}
}

func TestAnnotationsAndUnmarshal(t *testing.T) {
	tree := parse(t, ".users[\n .age >= 18].name")
	if tree.Root().Origin() != "2:13" {
		t.Errorf("source origin: %s", tree.Root().Origin())
	}
	if !strings.HasPrefix(decode(t, `{".":[{"$":"x"},"a/b~"]}`).Root().Origin(), "#/") {
		t.Fatal("missing JSON origin")
	}
	_, err := expr.DecodeJSON([]byte(`{"a/b~":{"+":[1]}}`))
	var se *expr.SyntaxError
	if !errors.As(err, &se) || se.Origin != "#/a~1b~0/+" {
		t.Fatalf("escaped diagnostic path: %v", err)
	}
	want := canonical(t, tree)
	if err := json.Unmarshal([]byte(`{"+":[1]}`), tree); err == nil || canonical(t, tree) != want {
		t.Fatal("failed UnmarshalJSON mutated the tree")
	}
	if err := json.Unmarshal([]byte(`{"$":"x"}`), tree); err != nil || canonical(t, tree) != `{"$":"x"}` {
		t.Fatalf("UnmarshalJSON: %v", err)
	}
	if got, err := json.Marshal(tree); err != nil || string(got) != `{"$":"x"}` {
		t.Fatalf("MarshalJSON: %s, %v", got, err)
	}
}

func TestTraversal(t *testing.T) {
	tree := decode(t, `{"$f":[[1,2],{".":[{"$":"user"},"name"]},{":":[3,{"list":"int"}]}]}`)
	var kinds []string
	err := expr.Walk(tree.Root(), func(e expr.Expr) error {
		kinds = append(kinds, fmt.Sprintf("%T", e))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "*expr.Call,*expr.Ref,*expr.ListExpr,*expr.Int,*expr.Int,*expr.Field,*expr.Ref,*expr.Ascription,*expr.Int"
	if strings.Join(kinds, ",") != want {
		t.Fatalf("expression positions: %v", kinds)
	}
	ascription := tree.Root().(*expr.Call).Args[2].(*expr.Ascription)
	var types []string
	if err := expr.WalkType(ascription.TypeExpr, func(t expr.TypeExpr) error {
		types = append(types, fmt.Sprintf("%T", t))
		return nil
	}); err != nil || strings.Join(types, ",") != "*expr.TypeApply,*expr.TypeName" {
		t.Fatalf("type traversal: %v, %v", types, err)
	}
	stop := errors.New("stop")
	visits := 0
	if err := expr.Walk(tree.Root(), func(e expr.Expr) error { visits++; return stop }); !errors.Is(err, stop) || visits != 1 {
		t.Fatal("Walk failed to stop at the first error")
	}
	children := expr.Children(tree.Root())
	children[0] = nil
	if expr.Children(tree.Root())[0] == nil {
		t.Fatal("Children returned mutable internal storage")
	}
}

func TestGeneratedTrees(t *testing.T) {
	good, err := expr.NewTree(&expr.RecordExpr{Fields: map[string]expr.Expr{"+": &expr.Int{N: 3}}})
	if err != nil || canonical(t, good) != `{"record":{"+":3}}` {
		t.Fatalf("generated record: %v", err)
	}
	cycle := &expr.Field{Name: "x"}
	cycle.Base = cycle
	typeCycle := &expr.TypeApply{Name: "list"}
	typeCycle.Args = []expr.TypeExpr{typeCycle}
	for _, e := range []expr.Expr{
		nil, (*expr.Ref)(nil), cycle, &expr.Field{Name: "x"}, &expr.Number{Text: " 1"},
		&expr.Number{Text: "1 "}, &expr.Number{Text: "null"}, &expr.Number{Text: "01"},
		&expr.Ref{Name: "bad name"}, &expr.Unary{Op: lang.OpAdd, Operand: &expr.Int{}},
		&expr.Binary{Op: lang.OpFilter, Pair: expr.Pair[expr.Expr]{Left: &expr.Int{}, Right: &expr.Int{}}},
		&expr.Logical{Op: lang.OpAdd}, &expr.Pipeline{Input: &expr.Int{}},
		&expr.Pipeline{Input: &expr.Int{}, Stages: []expr.Expr{nil}},
		&expr.Func{Params: []expr.Parameter{{Name: "$x"}}, Body: &expr.Int{}},
		&expr.TypeApply{Name: "list", Args: []expr.TypeExpr{}},
		typeCycle,
	} {
		if _, err := expr.NewTree(e); err == nil {
			t.Errorf("accepted invalid generated tree: %T", e)
		}
	}
	if err := expr.Walk(cycle, func(expr.Expr) error { return nil }); err == nil {
		t.Fatal("Walk accepted a cycle")
	}
	if err := expr.WalkType(typeCycle, func(expr.TypeExpr) error { return nil }); err == nil {
		t.Fatal("WalkType accepted a cycle")
	}
	for _, data := range []string{`{"block":[1]}`} {
		if _, err := expr.Format(decode(t, data)); err == nil {
			t.Fatalf("expected unsupported text spelling: %s", data)
		}
	}
}

func TestDepthLimit(t *testing.T) {
	data := strings.Repeat("[", 600) + "0" + strings.Repeat("]", 600)
	if _, err := expr.DecodeJSON([]byte(data)); err == nil {
		t.Fatal("accepted excessive JSON nesting")
	}
	text := strings.Repeat("(", 600) + "0" + strings.Repeat(")", 600)
	if _, err := expr.Parse(text); err == nil {
		t.Fatal("accepted excessive text nesting")
	}
	// Expression and wire depths differ: each binary node adds both an object
	// and an operand array. A valid generated tree must still round-trip.
	var root expr.Expr = &expr.Int{N: 1}
	for range 300 {
		root = &expr.Binary{Op: lang.OpAdd, Pair: expr.Pair[expr.Expr]{Left: root, Right: &expr.Int{N: 1}}}
	}
	tree, err := expr.NewTree(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := decode(t, canonical(t, tree)); !expr.Equal(tree, got) {
		t.Fatal("valid tree's wire depth prevents round-trip")
	}
}

func FuzzJSONRoundTrip(f *testing.F) {
	for _, seed := range []string{
		`null`, `1`, `{".":[{".":"user"},"name"]}`, `{"$f":[[1,2]]}`,
		`{"literal":{"@unknown":[1,2]}}`, `{"type":{"map":["str","int"]}}`,
		`"map"`, `"true"`,
		`{"guard":{"predicate":"test.guard","checks":["true"],"then":1,"else":2}}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data string) {
		tree, err := expr.DecodeJSON([]byte(data))
		if err != nil {
			return
		}
		wire := canonical(t, tree)
		if got := canonical(t, decode(t, wire)); got != wire {
			t.Fatalf("unstable JSON: %s -> %s", wire, got)
		}
		if source, err := expr.Format(tree); err == nil {
			if other := parse(t, source); !expr.Equal(tree, other) {
				t.Fatalf("text changed syntax: %s -> %q -> %s", wire, source, canonical(t, other))
			}
		}
	})
}

func FuzzTextRoundTrip(f *testing.F) {
	for _, seed := range []string{`.users[.age >= $minimum].name`, `($x := 1; $f($x))`, `map {} : map<str, int>`, `-1`, `not .active`, `.users[.age >= 18].name`, `map([1], func($x:int){$x})`, `[int, true, ."two words"]`} {
		f.Add(seed)
	}
	for _, seed := range []string{`type(3)`, `type<{a:int}>`, `type<int | str>`, `"Add"(type<int>,1,2)`} {
		f.Add(seed)
	}
	for _, seed := range []string{`map {"a": 1}`, `map {($key : int): $value : str}`, `map {$key ~> {id: int}: map {1: 2}}`} {
		f.Add(seed)
	}
	f.Add(`map {(1,2,): [3,],}`)
	f.Fuzz(func(t *testing.T, source string) {
		tree, err := expr.Parse(source)
		if err != nil {
			return
		}
		formatted, err := expr.Format(tree)
		if err != nil {
			t.Fatal(err)
		}
		if got := parse(t, formatted); !expr.Equal(tree, got) {
			t.Fatalf("text changed syntax: %s -> %q -> %s", canonical(t, tree), formatted, canonical(t, got))
		}
	})
}

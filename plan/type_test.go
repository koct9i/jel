package plan_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/plan"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/types"
)

func TestResolvedTypeSyntax(t *testing.T) {
	host := types.Nominal("infra.Host", types.StringType)
	r, err := types.NewResolver(map[string]types.Type{"Host": host, "Sample": types.IntType})
	if err != nil {
		t.Fatal(err)
	}
	tree := parse(t, "function($x: Map<{host: Host, time: Timestamp}, Option<Sample | Int>>) { $x }")
	syntax := tree.Root().(*expr.Function).Params[0].Type
	bound, err := plan.ResolveType(syntax, r)
	if err != nil {
		t.Fatal(err)
	}
	if bound.Resolved().Key().Field("host") != host || bound.Resolved().Value().Element() != types.IntType {
		t.Fatalf("unexpected descriptor %v", bound.Resolved())
	}
	members := bound.(*expr.TypeApply).Args[1].(*expr.TypeApply).Args[0].(*expr.UnionType).Members
	if len(members) != 2 || members[0].(*expr.TypeName).Name != "Sample" || members[0].Resolved() != types.IntType {
		t.Fatal("normalization lost the original alias or members")
	}
	for _, typeExpr := range []expr.TypeExpr{syntax, bound} {
		if err := expr.WalkType(typeExpr, func(node expr.TypeExpr) error {
			if node.Type() != types.TypeType || node.Origin() == "" {
				t.Errorf("%T has static type %v and origin %q", node, node.Type(), node.Origin())
			}
			if node.Resolved().Valid() != (typeExpr == bound) {
				t.Errorf("unexpected annotation on %T", node)
			}
			if typeExpr == syntax && node.Resolved() != types.UnresolvedType {
				t.Errorf("parsed %T has type %v", node, node.Resolved())
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	cycle := &expr.TypeApply{Name: "Array"}
	cycle.Args = []expr.TypeExpr{cycle}
	for _, bad := range []expr.TypeExpr{nil, cycle, &expr.TypeApply{Name: "Int"}, &expr.TypeName{Name: "Missing"}, &expr.UnionType{}} {
		if _, err := plan.ResolveType(bad, r); err == nil {
			t.Errorf("accepted invalid %T", bad)
		}
	}
}

func TestCompileRejectsPlaceholderSchemas(t *testing.T) {
	tree := parse(t, "1")
	for _, placeholder := range []types.Type{types.UnresolvedType, types.InvalidType} {
		if _, err := plan.Compile(tree, placeholder, nil, exec.Registry{}); err == nil {
			t.Errorf("accepted %s as an input schema", placeholder)
		}
		if _, err := plan.Compile(tree, types.NeverType, map[string]types.Type{"x": types.ArrayOf(placeholder)}, exec.Registry{}); err == nil {
			t.Errorf("accepted %s in an external schema", placeholder)
		}
	}
}

func TestTypeExprInValueAndAnnotationPositions(t *testing.T) {
	// Reuse one type expression as an array element and an annotation.
	var typ expr.TypeExpr = &expr.TypeName{Name: "Type"}
	tree, err := expr.NewTree(&expr.Ascription{
		Expr:     &expr.ArrayExpr{Items: []expr.Expr{typ, &expr.TypeName{Name: "Int"}}},
		TypeExpr: &expr.TypeApply{Name: "Array", Args: []expr.TypeExpr{typ}},
	})
	if err != nil {
		t.Fatal(err)
	}
	const wire = `{":":[[{"@type":"Type"},{"@type":"Int"}],{"Array":"Type"}]}`
	if got := canonical(t, tree); got != wire {
		t.Fatalf("unexpected type encoding %s", got)
	}
	for _, input := range []*expr.Tree{tree, decode(t, wire)} {
		p, err := plan.Compile(input, types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		if !p.Type().Equal(types.ArrayOf(types.TypeType)) {
			t.Fatalf("unexpected result type %v", p.Type())
		}
		got, err := p.Eval(nil, nil)
		if err != nil || !reflect.DeepEqual(got, expr.Array{types.TypeType, types.IntType}) {
			t.Fatalf("unexpected type values %v, %v", got, err)
		}
	}
}

func TestTypeExprTraversal(t *testing.T) {
	tree := decode(t, `{"@type":{"Array":"Int"}}`)
	root := tree.Root().(*expr.TypeApply)
	bound, err := plan.ResolveType(root, types.Resolver{})
	if err != nil {
		t.Fatal(err)
	}
	for _, typeExpr := range []expr.TypeExpr{root, bound} {
		var origins []string
		if err := expr.Walk(typeExpr, func(e expr.Expr) error {
			origins = append(origins, e.Origin())
			if e.Type() != types.TypeType {
				t.Errorf("unexpected static type %v", e.Type())
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(origins, []string{"#/@type", "#/@type/Array"}) {
			t.Fatalf("unexpected origins %v", origins)
		}
	}
	if root.Resolved() != types.UnresolvedType || !bound.Resolved().Equal(types.ArrayOf(types.IntType)) {
		t.Fatalf("unexpected resolution %v -> %v", root.Resolved(), bound.Resolved())
	}
}

func TestTypeExprEvaluation(t *testing.T) {
	for _, tc := range []struct {
		wire string
		want types.Type
	}{
		{`{"@type":"Int"}`, types.IntType},
		{`{"@type":{"Array":"Int"}}`, types.ArrayOf(types.IntType)},
		{`{"@type":{"@record":{"x":"Int"}}}`, types.RecordOf(map[string]types.Type{"x": types.IntType})},
		{`{"@type":{"|":["Int","String"]}}`, types.UnionOf(types.IntType, types.StringType)},
		{`{"@type":{"&":["Int","Number"]}}`, types.IntersectionOf(types.IntType, types.NumberType)},
	} {
		tree := decode(t, tc.wire)
		p, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		v, err := p.Eval(nil, nil)
		if err != nil || p.Type() != types.TypeType || !tc.want.Equal(v.(types.Type)) {
			t.Errorf("%s evaluated to %v of type %v, %v", tc.wire, v, p.Type(), err)
		}
	}
}

func TestTypeExpressionsAndEnvironments(t *testing.T) {
	tree := decode(t, `{"@type":{"Map":[{"@record":{"id":"app.ID"}},{"Array":"String"}]}}`)
	syntax := tree.Root().(expr.TypeExpr)
	original := canonical(t, tree)
	for _, repr := range []types.Type{types.IntType, types.StringType} {
		t.Run(repr.String(), func(t *testing.T) {
			t.Parallel()
			id := types.Nominal("app.ID", repr)
			env, err := types.NewResolver(map[string]types.Type{"app.ID": id})
			if err != nil {
				t.Fatal(err)
			}
			p, err := plan.CompileWithTypes(tree, types.NeverType, nil, env, exec.Registry{})
			if err != nil {
				t.Fatal(err)
			}
			if p.Type() != types.TypeType {
				t.Fatalf("got %s, want Type", p.Type())
			}
			v, err := p.Eval(nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if v.(types.Type).Key().Field("id") != id {
				t.Errorf("wrong nominal identity %v", v)
			}
			if syntax.Resolved() != types.UnresolvedType || canonical(t, tree) != original {
				t.Error("compiler annotated parsed syntax")
			}
			data, err := json.Marshal(p)
			if err != nil || string(data) != original {
				t.Fatalf("changed syntax %s, %v", data, err)
			}
		})
	}
	if _, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), `#/@type: Map argument 1: field "id": unknown type "app.ID"`) {
		t.Fatalf("missing type name diagnostic: %v", err)
	}
}

func TestAscription(t *testing.T) {
	for _, tree := range []*expr.Tree{
		parse(t, `([] : Array<{name: String}>).name`),
		decode(t, `{".":[{":":[[],{"Array":{"@record":{"name":"String"}}}]},"name"]}`),
	} {
		p, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{})
		if err != nil {
			t.Fatal(err)
		}
		v, err := p.Eval(nil, nil)
		if err != nil || !p.Type().Equal(types.ArrayOf(types.StringType)) || !reflect.DeepEqual(v, expr.Array{}) {
			t.Fatalf("projection of typed empty Array: %s, %#v, %v", p.Type(), v, err)
		}
	}
	tree := parse(t, "$Count : Count")
	env, err := types.NewResolver(map[string]types.Type{"Count": types.NumberType})
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.CompileWithTypes(tree, types.NeverType, map[string]types.Type{"Count": types.IntType}, env, exec.Registry{})
	if err != nil {
		t.Fatal(err)
	}
	tree.Root().(*expr.Ascription).TypeExpr.(*expr.TypeName).Name = "String"
	got, err := p.Eval(nil, expr.Record{"Count": int64(5)})
	if err != nil || got != int64(5) || p.Type() != types.NumberType {
		t.Fatalf("%v, %v, %v", p.Type(), got, err)
	}
	if data, err := json.Marshal(p); err != nil || string(data) != `{":":[{"$":"Count"},"Count"]}` {
		t.Fatalf("compiled syntax retained mutable type nodes: %s, %v", data, err)
	}
}

func TestAscriptionErrors(t *testing.T) {
	for _, tc := range []struct{ source, message string }{
		{`1 : String`, "1:3: Int is not assignable to String"},
		{`(1 : Any) : Int`, "Any is not assignable to Int"},
		{`[1] : Array<String>`, "not assignable"},
		{`[] : Array<Missing>`, "unknown type"},
		{`[] : Custom<Int>`, "unknown type"},
		{`1 : Map<Float, Int>`, "not keyable"},
		{`{x:1} : {y:Int}`, "not assignable"},
	} {
		tree := parse(t, tc.source)
		if _, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{}); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: got %v, want %q", tc.source, err, tc.message)
		}
	}
}

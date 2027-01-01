package plan_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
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

// selectedForm inspects the executable recipe, not hidden compiler state.
func selectedForm(e expr.Expr) string {
	switch n := e.(type) {
	case *expr.Guard:
		return selectedForm(n.Then)
	case *expr.Ascription:
		return selectedForm(n.Expr)
	case *expr.Call:
		name, _, args, intrinsic := n.Intrinsic()
		if !intrinsic {
			return selectedForm(n.Callee)
		}
		if name == "jel.at.v1" {
			return selectedForm(args[1])
		}
		if name == "jel.code.operator.v1" {
			ref := args[0].(*expr.Call)
			name := ref.Args[1].(*expr.RecordExpr).Fields["name"].(*expr.Str).Text
			if _, err := lang.NamedOperator(name); err == nil {
				return "native"
			}
			return name
		}
		if strings.HasPrefix(name, "jel.code.") {
			return strings.TrimSuffix(strings.TrimPrefix(name, "jel.code."), ".v1")
		}
		return "native"
	}
	return ""
}
func hasIntrinsic(e expr.Expr, name string) bool {
	found := false
	_ = expr.Walk(e, func(e expr.Expr) error {
		switch n := e.(type) {
		case *expr.Call:
			selected, _, _, named := n.Intrinsic()
			found = found || named && selected == name
		case *expr.RecordExpr:
			if s, ok := n.Fields["name"].(*expr.Str); ok {
				found = found || s.Text == name
			}
		}
		return nil
	})
	return found
}
func namedImplementation(name string, m plan.Match[expr.Expr]) (*lang.Implementation, error) {
	root := m.Covered[0]
	var target types.Type
	switch n := root.(type) {
	case *expr.Binary:
		target = n.Op
	case *expr.Call:
		target = n.Callee.Type()
	default:
		return nil, fmt.Errorf("unsupported rewrite root %T", root)
	}
	args := make([]types.Type, len(m.Inputs))
	for i, input := range m.Inputs {
		args[i] = input.Type()
	}
	return code.NamedImplementation(name, target, args, root.Type(), types.Resolver{})
}

type callPlanner func(expr.Expr, lang.FuncValue) (lang.CallFunc, bool)

func (p callPlanner) Prepare(e lang.Expr, local lang.FuncValue) (lang.FuncValue, bool, error) {
	apply, accepted := p(e.(expr.Expr), local)
	if !accepted {
		return local, false, nil
	}
	local.Apply = apply
	return local, true, nil
}

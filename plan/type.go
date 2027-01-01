package plan

import (
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func typeAt[N expr.TypeExpr](origin string, n N) N {
	n.SetOrigin(origin)
	n.SetType(types.TypeType)
	n.SetResolved(types.UnresolvedType)
	return n
}

// ResolveType returns a fresh copy of the type syntax with each occurrence
// linked to its runtime descriptor. It can also be used for parameter and
// binding annotations independently of compiling the enclosing expression.
func ResolveType(input expr.TypeExpr, resolver types.Resolver) (expr.TypeExpr, error) {
	if err := expr.WalkType(input, func(expr.TypeExpr) error { return nil }); err != nil {
		return nil, err
	}
	var bind func(expr.TypeExpr) (expr.TypeExpr, error)
	bind = func(input expr.TypeExpr) (expr.TypeExpr, error) {
		resolved := func(node expr.TypeExpr, t types.Type) expr.TypeExpr {
			typeAt(input.Origin(), node)
			node.SetOriginal(input)
			node.SetResolved(t)
			return node
		}

		var name string
		var args []expr.TypeExpr
		switch n := input.(type) {
		case *expr.TypeName:
			t, err := resolver.Resolve(n.Name)
			if err != nil {
				return nil, err
			}
			return resolved(&expr.TypeName{Name: n.Name}, t), nil
		case *expr.RecordType:
			fields := make(map[string]expr.TypeExpr, len(n.Fields))
			schema := make(map[string]types.Type, len(n.Fields))
			for _, k := range sortedKeys(n.Fields) {
				field, err := bind(n.Fields[k])
				if err != nil {
					return nil, fmt.Errorf("field %q: %w", k, err)
				}
				fields[k], schema[k] = field, field.Resolved()
			}
			t := types.RecordOf(schema)
			if err := t.Check(); err != nil {
				return nil, err
			}
			return resolved(&expr.RecordType{Fields: fields}, t), nil
		case *expr.TypeApply:
			if (len(n.Args) == 0 && n.Name != "tuple") || (n.Name != "->" && !expr.ValidTypeName(n.Name)) {
				return nil, fmt.Errorf("invalid type application %q", n.Name)
			}
			if n.Name == "operator" {
				if len(n.Args) != 1 {
					return nil, fmt.Errorf("operator expects one identity")
				}
				id, ok := n.Args[0].(*expr.TypeName)
				if !ok || id == nil {
					return nil, fmt.Errorf("expected an operator identity")
				}
				t, err := lang.NamedOperator(id.Name)
				if err != nil {
					return nil, err
				}
				arg := typeAt(id.Origin(), &expr.TypeName{Name: id.Name})
				arg.SetOriginal(id)
				arg.SetResolved(t)
				return resolved(&expr.TypeApply{Name: n.Name, Args: []expr.TypeExpr{arg}}, t), nil
			}
			name, args = n.Name, n.Args
		case *expr.UnionType:
			name, args = "|", n.Members
		case *expr.IntersectionType:
			name, args = "&", n.Members
		default:
			return nil, fmt.Errorf("unknown type syntax %T", input)
		}

		bound := make([]expr.TypeExpr, len(args))
		params := make([]types.Type, len(args))
		for i, arg := range args {
			if name == "partial" && i > 0 {
				if blank, ok := arg.(*expr.TypeName); ok && blank.Name == "_" {
					node := typeAt(arg.Origin(), &expr.TypeName{Name: "_"})
					node.SetOriginal(arg)
					node.SetResolved(types.BlankType)
					bound[i] = node
					params[i] = types.BlankType
					continue
				}
			}
			a, err := bind(arg)
			if err != nil {
				return nil, fmt.Errorf("%s argument %d: %w", name, i+1, err)
			}
			bound[i], params[i] = a, a.Resolved()
		}
		t, err := resolver.Resolve(name, params...)
		if err != nil {
			return nil, err
		}
		switch name {
		case "|":
			return resolved(&expr.UnionType{Members: bound}, t), nil
		case "&":
			return resolved(&expr.IntersectionType{Members: bound}, t), nil
		default:
			return resolved(&expr.TypeApply{Name: name, Args: bound}, t), nil
		}
	}
	return bind(input)
}

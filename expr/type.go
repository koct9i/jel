package expr

import (
	"fmt"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

// Type aliases the runtime descriptor interface. AST nodes retain their own
// type syntax and store the descriptor on the resolved copy.
type Type = types.Type

var (
	InvalidType = types.InvalidType
	AnyType     = types.AnyType
	NeverType   = types.NeverType
	IntType     = types.IntType
	FloatType   = types.FloatType
	StringType  = types.StringType
	BoolType    = types.BoolType
	NullType    = types.NullType
)

func ArrayOf(element Type) Type            { return types.ArrayOf(element) }
func RecordOf(fields map[string]Type) Type { return types.RecordOf(fields) }

// ResolveType returns a fresh copy of the type syntax with each occurrence
// linked to its runtime descriptor. It can also be used for parameter and
// binding annotations independently of compiling the enclosing expression.
func ResolveType(expr TypeExpr, resolver types.Resolver) (TypeExpr, error) {
	w := writer{active: make(map[any]bool)}
	var bind func(TypeExpr) (TypeExpr, error)
	bind = func(expr TypeExpr) (TypeExpr, error) {
		if err := w.enter(expr); err != nil {
			return nil, err
		}
		defer w.leave(expr)

		resolved := func(node TypeExpr, t Type) TypeExpr {
			typeAt(expr.Origin(), node)
			node.info().original = expr
			node.setResolved(t)
			return node
		}

		var name string
		var args []TypeExpr
		switch n := expr.(type) {
		case *TypeName:
			t, err := resolver.Resolve(n.Name)
			if err != nil {
				return nil, err
			}
			return resolved(&TypeName{Name: n.Name}, t), nil
		case *RecordType:
			fields := make(map[string]TypeExpr, len(n.Fields))
			schema := make(map[string]Type, len(n.Fields))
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
			return resolved(&RecordType{Fields: fields}, t), nil
		case *TypeApply:
			if len(n.Args) == 0 || (n.Name != "->" && !typeName(n.Name)) {
				return nil, fmt.Errorf("invalid type application %q", n.Name)
			}
			if n.Name == "Operator" {
				if len(n.Args) != 1 {
					return nil, fmt.Errorf("Operator expects one identity")
				}
				id, ok := n.Args[0].(*TypeName)
				if !ok || id == nil {
					return nil, fmt.Errorf("expected an operator identity")
				}
				t, err := types.NamedOperator(id.Name)
				if err != nil {
					return nil, err
				}
				arg := typeAt(id.Origin(), &TypeName{Name: id.Name})
				arg.info().original = id
				arg.setResolved(t)
				return resolved(&TypeApply{Name: n.Name, Args: []TypeExpr{arg}}, t), nil
			}
			name, args = n.Name, n.Args
		case *UnionType:
			name, args = "|", n.Members
		case *IntersectionType:
			name, args = "&", n.Members
		default:
			return nil, fmt.Errorf("unknown type syntax %T", expr)
		}

		bound := make([]TypeExpr, len(args))
		params := make([]Type, len(args))
		for i, arg := range args {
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
			return resolved(&UnionType{Members: bound}, t), nil
		case "&":
			return resolved(&IntersectionType{Members: bound}, t), nil
		default:
			return resolved(&TypeApply{Name: name, Args: bound}, t), nil
		}
	}
	return bind(expr)
}

func (n *Ascription) resolve(s scope) (Expr, error) {
	x, err := resolve(n.Expr, s)
	if err != nil {
		return nil, err
	}
	typ, err := ResolveType(n.TypeExpr, s.resolver)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", n.origin, err)
	}
	return at(n.origin, &Ascription{Expr: x, TypeExpr: typ}), nil
}

func (n *Ascription) check(c *Compiler) (Type, error) {
	var err error
	n.view, err = c.ascribe(n.Expr, n.TypeExpr.Resolved())
	if err != nil {
		return InvalidType, fmt.Errorf("%s: %w", n.origin, err)
	}
	return n.TypeExpr.Resolved(), nil
}

func (n *Ascription) eval(run *exec.Run, f *frame) (Value, error) {
	return evaluateView(run, n.Expr, f, n.view)
}

func resolveTypeExpr(n TypeExpr, s scope) (Expr, error) {
	t, err := ResolveType(n, s.resolver)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", n.Origin(), err)
	}
	return t, nil
}

func (n *TypeName) resolve(s scope) (Expr, error)         { return resolveTypeExpr(n, s) }
func (n *TypeApply) resolve(s scope) (Expr, error)        { return resolveTypeExpr(n, s) }
func (n *RecordType) resolve(s scope) (Expr, error)       { return resolveTypeExpr(n, s) }
func (n *UnionType) resolve(s scope) (Expr, error)        { return resolveTypeExpr(n, s) }
func (n *IntersectionType) resolve(s scope) (Expr, error) { return resolveTypeExpr(n, s) }

func (n *typeInfo) check(c *Compiler) (Type, error)       { return types.TypeType, nil }
func (n *typeInfo) eval(*exec.Run, *frame) (Value, error) { return n.Resolved(), nil }

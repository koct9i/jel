package expr

import (
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// DescribeType constructs portable type-value syntax in a declaration environment.
func DescribeType(t types.Type, resolver types.Resolver, origin string) (TypeExpr, error) {
	finish := func(node TypeExpr) (TypeExpr, error) {
		node.SetOrigin(origin)
		node.SetType(types.TypeType)
		node.SetResolved(t)
		return node, nil
	}
	if name, ok := resolver.NameOf(t); ok {
		return finish(&TypeName{Name: name})
	}
	if op, ok := t.(*types.OperatorType); ok {
		if named, err := lang.NamedOperator(op.Name()); err == nil && named == op {
			identity := &TypeName{Name: op.Name()}
			identity.SetOrigin(origin)
			identity.SetType(types.TypeType)
			identity.SetResolved(t)
			return finish(&TypeApply{Name: "operator", Args: []TypeExpr{identity}})
		}
		return nil, fmt.Errorf("operator type %s needs a name in the type resolver", t)
	}
	if t.Kind() == types.KindNominal {
		return nil, fmt.Errorf("type %s needs a name in the type resolver", t)
	}
	if record, ok := t.(*types.RecordType); ok {
		fields := record.Fields()
		node := &RecordType{Fields: make(map[string]TypeExpr, len(fields))}
		for _, name := range sortedKeys(fields) {
			child, err := DescribeType(fields[name], resolver, origin)
			if err != nil {
				return nil, err
			}
			node.Fields[name] = child
		}
		return finish(node)
	}
	args := t.Args()
	children := make([]TypeExpr, len(args))
	for i, arg := range args {
		if t.Kind() == types.KindPartial && i > 0 && arg == types.BlankType {
			child := &TypeName{Name: "_"}
			child.SetType(types.TypeType)
			child.SetResolved(types.BlankType)
			children[i] = child
			continue
		}
		child, err := DescribeType(arg, resolver, origin)
		if err != nil {
			return nil, err
		}
		children[i] = child
	}
	switch t.Kind() {
	case types.KindUnion:
		return finish(&UnionType{Members: children})
	case types.KindIntersection:
		return finish(&IntersectionType{Members: children})
	default:
		return finish(&TypeApply{Name: string(t.Kind()), Args: children})
	}
}

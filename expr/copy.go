package expr

import "slices"

// rebuild replaces expression edges in Children order. Symbols and execution
// metadata are immutable. Each occurrence gets its own syntax containers.
func rebuild(e Expr, children []Expr) Expr {
	switch n := e.(type) {
	case *Integer:
		v := *n
		return &v
	case *Number:
		v := *n
		return &v
	case *String:
		v := *n
		return &v
	case *Boolean:
		v := *n
		return &v
	case *Null:
		v := *n
		return &v
	case *Ref:
		v := *n
		return &v
	case *OperatorRef:
		v := *n
		return &v
	case *Blank:
		v := *n
		return &v
	case *Binary:
		v := *n
		v.Pair = Pair[Expr]{children[0], children[1]}
		return &v
	case *Logical:
		v := *n
		v.Pair = Pair[Expr]{children[0], children[1]}
		return &v
	case *Unary:
		v := *n
		v.Operand = children[0]
		return &v
	case *Field:
		v := *n
		v.Base = children[0]
		return &v
	case *Projection:
		v := *n
		v.Base, v.Body = children[0], children[1]
		return &v
	case *Filter:
		v := *n
		v.Base, v.Predicate = children[0], children[1]
		return &v
	case *Call:
		v := *n
		v.Callee, v.Args = children[0], children[1:]
		v.views = slices.Clone(n.views)
		return &v
	case *ArrayExpr:
		v := *n
		v.Items = children
		return &v
	case *RecordExpr:
		v := *n
		v.Fields = make(map[string]Expr, len(children))
		for i, name := range sortedKeys(n.Fields) {
			v.Fields[name] = children[i]
		}
		return &v
	case *Function:
		v := *n
		v.Params = slices.Clone(n.Params)
		for i := range v.Params {
			v.Params[i].Type = copyType(v.Params[i].Type)
		}
		v.Body = children[0]
		return &v
	case *Block:
		v := *n
		v.Bindings = slices.Clone(n.Bindings)
		v.views = slices.Clone(n.views)
		for i := range v.Bindings {
			v.Bindings[i].Value = children[i]
			v.Bindings[i].Type = copyType(v.Bindings[i].Type)
		}
		v.Result = children[len(children)-1]
		return &v
	case *Ascription:
		v := *n
		v.Expr = children[0]
		v.TypeExpr = copyType(n.TypeExpr)
		return &v
	case *TypeName:
		v := *n
		return &v
	case *TypeApply:
		v := *n
		v.Args = typeList(children)
		return &v
	case *RecordType:
		v := *n
		v.Fields = make(map[string]TypeExpr, len(children))
		for i, name := range sortedKeys(n.Fields) {
			v.Fields[name] = children[i].(TypeExpr)
		}
		return &v
	case *UnionType:
		v := *n
		v.Members = typeList(children)
		return &v
	case *IntersectionType:
		v := *n
		v.Members = typeList(children)
		return &v
	default:
		panic("unexpected checked expression")
	}
}

func copyTree(e Expr) Expr {
	children := Children(e)
	for i, child := range children {
		children[i] = copyTree(child)
	}
	return rebuild(e, children)
}

func copyType(t TypeExpr) TypeExpr {
	if t == nil {
		return nil
	}
	return copyTree(t).(TypeExpr)
}

func typeList(children []Expr) []TypeExpr {
	out := make([]TypeExpr, len(children))
	for i, child := range children {
		out[i] = child.(TypeExpr)
	}
	return out
}

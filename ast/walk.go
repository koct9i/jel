package ast

// Children returns immediate expression operands in syntax order. Record fields
// use lexical name order. Field labels, declarations, type syntax and quoted
// data are never mistaken for expression operands. @literal is already expanded
// into constant expression nodes by DecodeJSON.
func Children(e Expr) []Expr {
	if nilNode(e) {
		return nil
	}
	switch n := e.(type) {
	case *Field:
		return []Expr{n.Base}
	case *Filter:
		return []Expr{n.Base, n.Predicate}
	case *Projection:
		return []Expr{n.Base, n.Body}
	case *Unary:
		return []Expr{n.Operand}
	case *Binary:
		return []Expr{n.Left, n.Right}
	case *Logical:
		return []Expr{n.Left, n.Right}
	case *ArrayExpr:
		return append([]Expr(nil), n.Items...)
	case *RecordExpr:
		out := make([]Expr, 0, len(n.Fields))
		for _, name := range sortedKeys(n.Fields) {
			out = append(out, n.Fields[name])
		}
		return out
	case *MapExpr:
		out := make([]Expr, 0, len(n.Entries)*2)
		for _, pair := range n.Entries {
			out = append(out, pair.Left, pair.Right)
		}
		return out
	case *Call:
		return append([]Expr{n.Callee}, n.Args...)
	case *Pipeline:
		out := []Expr{n.Input}
		for _, call := range n.Stages {
			out = append(out, call)
		}
		return out
	case *Function:
		return []Expr{n.Body}
	case *Block:
		out := make([]Expr, 0, len(n.Bindings)+1)
		for _, b := range n.Bindings {
			out = append(out, b.Value)
		}
		return append(out, n.Result)
	case *Ascription:
		return []Expr{n.Expr}
	}
	return nil
}

// Walk visits each expression occurrence in preorder, stopping at the first
// error. A shared subtree is visited for each occurrence. Cycles are rejected.
func Walk(root Expr, visit func(Expr) error) error {
	w := writer{active: make(map[any]bool)}
	var walk func(Expr) error
	walk = func(e Expr) error {
		if err := w.enter(e); err != nil {
			return err
		}
		defer w.leave(e)
		if err := visit(e); err != nil {
			return err
		}
		for _, child := range Children(e) {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

// TypeChildren returns type operands, separately from expression operands.
func TypeChildren(t TypeExpr) []TypeExpr {
	if nilNode(t) {
		return nil
	}
	switch n := t.(type) {
	case *TypeApply:
		return append([]TypeExpr(nil), n.Args...)
	case *RecordType:
		out := make([]TypeExpr, 0, len(n.Fields))
		for _, k := range sortedKeys(n.Fields) {
			out = append(out, n.Fields[k])
		}
		return out
	case *UnionType:
		return append([]TypeExpr(nil), n.Members...)
	case *IntersectionType:
		return append([]TypeExpr(nil), n.Members...)
	}
	return nil
}

// WalkType visits type syntax in preorder, stopping at the first error.
func WalkType(root TypeExpr, visit func(TypeExpr) error) error {
	w := writer{active: make(map[any]bool)}
	var walk func(TypeExpr) error
	walk = func(t TypeExpr) error {
		if err := w.enter(t); err != nil {
			return err
		}
		defer w.leave(t)
		if err := visit(t); err != nil {
			return err
		}
		for _, child := range TypeChildren(t) {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

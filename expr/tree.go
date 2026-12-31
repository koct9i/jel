package expr

import "slices"

// Pair holds two ordered operands.
type Pair[T any] struct{ Left, Right T }

// Map applies fn left to right and stops at the first error.
func (p Pair[T]) Map[R any](fn func(T) (R, error)) (Pair[R], error) {
	l, err := fn(p.Left)
	if err != nil {
		return Pair[R]{}, err
	}
	r, err := fn(p.Right)
	if err != nil {
		return Pair[R]{}, err
	}
	return Pair[R]{l, r}, nil
}

// Tree contains an unbound expression. Use NewTree for generated syntax.
type Tree struct{ root Expr }

func (t *Tree) Root() Expr { return t.root }

// NewTree validates syntax, including cycles, before returning a tree.
func NewTree(root Expr) (*Tree, error) {
	t := &Tree{root: root}
	if _, err := EncodeJSON(t); err != nil {
		return nil, err
	}
	return t, nil
}

// Children returns immediate expression operands in syntax order. Record fields
// use lexical name order. Type values include their type operands. Annotations
// on declarations and ascriptions are visited separately with WalkType.
func Children(e Expr) []Expr {
	if nilNode(e) {
		return nil
	}
	switch n := e.(type) {
	case *Guard:
		out := make([]Expr, 0, len(n.Checks)+2)
		for _, check := range n.Checks {
			out = append(out, check)
		}
		return append(out, n.Then, n.Else)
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
	case *TupleExpr:
		return slices.Clone(n.Items)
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
	case *IntrinsicCall:
		if n.Result != nil {
			return append([]Expr{n.Result}, n.Args...)
		}
		return slices.Clone(n.Args)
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
	case TypeExpr:
		var out []Expr
		for _, child := range TypeChildren(n) {
			out = append(out, child)
		}
		return out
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

// TypeChildren returns the immediate operands of a type expression.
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
	return Walk(root, func(e Expr) error { return visit(e.(TypeExpr)) })
}

// Rebuild copies a node with replacement operands in Children order.
// The caller supplies exactly one expression for each child. Syntax containers
// are copied, annotations are retained, and source links are not followed.
func Rebuild(e Expr, children []Expr) Expr {
	switch n := e.(type) {
	case *Guard:
		v := *n
		v.Checks = make([]*Ref, len(n.Checks))
		for i := range v.Checks {
			v.Checks[i] = children[i].(*Ref)
		}
		v.Then, v.Else = children[len(n.Checks)], children[len(n.Checks)+1]
		return &v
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
	case *None:
		v := *n
		return &v
	case *Unit:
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
		v.Callee, v.Args = children[0], slices.Clone(children[1:])
		return &v
	case *IntrinsicCall:
		v := *n
		if n.Result != nil {
			v.Result, children = children[0].(TypeExpr), children[1:]
		}
		v.Args = slices.Clone(children)
		return &v
	case *ArrayExpr:
		v := *n
		v.Items = slices.Clone(children)
		return &v
	case *TupleExpr:
		v := *n
		v.Items = slices.Clone(children)
		return &v
	case *RecordExpr:
		v := *n
		v.Fields = make(map[string]Expr, len(children))
		for i, name := range sortedKeys(n.Fields) {
			v.Fields[name] = children[i]
		}
		return &v
	case *MapExpr:
		v := *n
		v.Entries = make([]Pair[Expr], len(n.Entries))
		for i := range v.Entries {
			v.Entries[i] = Pair[Expr]{children[2*i], children[2*i+1]}
		}
		return &v
	case *Pipeline:
		v := *n
		v.Input = children[0]
		v.Stages = slices.Clone(children[1:])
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
		panic("unknown expression structure")
	}
}

// Clone copies an entire expression tree, including annotation syntax.
// Original links and immutable type descriptors are retained.
func Clone(e Expr) Expr {
	children := Children(e)
	for i, child := range children {
		children[i] = Clone(child)
	}
	return Rebuild(e, children)
}

func copyType(t TypeExpr) TypeExpr {
	if t == nil {
		return nil
	}
	return Clone(t).(TypeExpr)
}

func typeList(children []Expr) []TypeExpr {
	out := make([]TypeExpr, len(children))
	for i, child := range children {
		out[i] = child.(TypeExpr)
	}
	return out
}

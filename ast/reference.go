package ast

import (
	"context"
	"fmt"
)

func (n *Integer) resolve(s scope) (Expr, error)                     { return at(n.origin, &Integer{N: n.N}), nil }
func (n *Integer) check() (Type, error)                              { return IntType, nil }
func (n *Integer) eval(ctx context.Context, f *frame) (Value, error) { return n.N, nil }

func (n *String) resolve(s scope) (Expr, error)                     { return at(n.origin, &String{Text: n.Text}), nil }
func (n *String) check() (Type, error)                              { return StringType, nil }
func (n *String) eval(ctx context.Context, f *frame) (Value, error) { return n.Text, nil }

func (n *Boolean) resolve(s scope) (Expr, error) {
	return at(n.origin, &Boolean{Value: n.Value}), nil
}
func (n *Boolean) check() (Type, error)                              { return BoolType, nil }
func (n *Boolean) eval(ctx context.Context, f *frame) (Value, error) { return n.Value, nil }

func (n *Null) resolve(s scope) (Expr, error)                     { return at(n.origin, &Null{}), nil }
func (n *Null) check() (Type, error)                              { return NullType, nil }
func (n *Null) eval(ctx context.Context, f *frame) (Value, error) { return nil, nil }

func (n *Ref) resolve(s scope) (Expr, error) {
	sym := s.current
	if n.Name != "" {
		sym = s.names[n.Name]
	}
	if sym == nil {
		return nil, fmt.Errorf("%s: undefined $%s", n.origin, n.Name)
	}
	return at(n.origin, &Ref{Name: n.Name, sym: sym}), nil
}

func (n *Ref) check() (Type, error) {
	if n.sym == nil || !n.sym.typ.Valid() {
		return InvalidType, fmt.Errorf("%s: missing type for $%s", n.origin, n.Name)
	}
	return n.sym.typ, nil
}

func (n *Ref) eval(ctx context.Context, f *frame) (Value, error) {
	for f != nil {
		if f.sym == n.sym {
			return readValue(ctx, f.value, n.origin)
		}
		f = f.parent
	}
	return nil, fmt.Errorf("%s: no value for $%s", n.origin, n.Name)
}

func (n *ArrayExpr) resolve(s scope) (Expr, error) {
	items := make([]Expr, len(n.Items))
	for i, e := range n.Items {
		x, err := resolve(e, s)
		if err != nil {
			return nil, err
		}
		items[i] = x
	}
	return at(n.origin, &ArrayExpr{Items: items}), nil
}

func (n *ArrayExpr) check() (Type, error) {
	element := NeverType
	for i, e := range n.Items {
		t, err := check(e)
		if err != nil {
			return InvalidType, err
		}
		if i == 0 {
			element = t
		} else if !element.Equal(t) {
			element = AnyType
		}
	}
	return ArrayOf(element), nil
}

func (n *ArrayExpr) eval(ctx context.Context, f *frame) (Value, error) {
	items := make(Array, len(n.Items))
	for i, e := range n.Items {
		x, err := evaluate(ctx, e, f)
		if err != nil {
			return nil, err
		}
		items[i] = x
	}
	return items, nil
}

func (n *RecordExpr) resolve(s scope) (Expr, error) {
	fields := make(map[string]Expr, len(n.Fields))
	for _, k := range sortedKeys(n.Fields) {
		x, err := resolve(n.Fields[k], s)
		if err != nil {
			return nil, err
		}
		fields[k] = x
	}
	return at(n.origin, &RecordExpr{Fields: fields}), nil
}

func (n *RecordExpr) check() (Type, error) {
	fields := make(map[string]Type, len(n.Fields))
	for _, k := range sortedKeys(n.Fields) {
		t, err := check(n.Fields[k])
		if err != nil {
			return InvalidType, err
		}
		fields[k] = t
	}
	return RecordOf(fields), nil
}

func (n *RecordExpr) eval(ctx context.Context, f *frame) (Value, error) {
	fields := make(Record, len(n.Fields))
	for _, k := range sortedKeys(n.Fields) {
		x, err := evaluate(ctx, n.Fields[k], f)
		if err != nil {
			return nil, err
		}
		fields[k] = x
	}
	return fields, nil
}

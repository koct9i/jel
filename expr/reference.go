package expr

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/koct9i/jel/exec"
)

func (n *Integer) resolve(s scope) (Expr, error)               { return at(n.origin, &Integer{N: n.N}), nil }
func (n *Integer) check(c *Compiler) (Type, error)             { return IntType, nil }
func (n *Integer) eval(run *exec.Run, f *frame) (Value, error) { return n.N, nil }

func (n *Number) resolve(s scope) (Expr, error) {
	// Plain integers outside int64 also parse as Number. Keep integer
	// overflow explicit instead of silently rounding them to Float.
	if n.Text != "-0" && !strings.ContainsAny(n.Text, ".eE") {
		i, err := strconv.ParseInt(n.Text, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: literal %s overflows Int", n.origin, n.Text)
		}
		return at(n.origin, &Integer{N: i}), nil
	}
	v, err := strconv.ParseFloat(n.Text, 64)
	if err != nil {
		return nil, fmt.Errorf("%s: literal %s overflows Float", n.origin, n.Text)
	}
	return at(n.origin, &Number{Text: n.Text, value: v}), nil
}

func (n *Number) check(c *Compiler) (Type, error)       { return FloatType, nil }
func (n *Number) eval(*exec.Run, *frame) (Value, error) { return n.value, nil }

func (n *String) resolve(s scope) (Expr, error)               { return at(n.origin, &String{Text: n.Text}), nil }
func (n *String) check(c *Compiler) (Type, error)             { return StringType, nil }
func (n *String) eval(run *exec.Run, f *frame) (Value, error) { return n.Text, nil }

func (n *Boolean) resolve(s scope) (Expr, error) {
	return at(n.origin, &Boolean{Value: n.Value}), nil
}
func (n *Boolean) check(c *Compiler) (Type, error)             { return BoolType, nil }
func (n *Boolean) eval(run *exec.Run, f *frame) (Value, error) { return n.Value, nil }

func (n *Null) resolve(s scope) (Expr, error)               { return at(n.origin, &Null{}), nil }
func (n *Null) check(c *Compiler) (Type, error)             { return NullType, nil }
func (n *Null) eval(run *exec.Run, f *frame) (Value, error) { return nil, nil }

func (n *Ref) resolve(s scope) (Expr, error) {
	sym := s.current
	if n.Name != "" {
		sym = s.names[n.Name]
		if sym == nil {
			if v, ok := exec.Builtin(n.Name); ok {
				sym = &symbol{name: "$" + n.Name, typ: v.Type(), builtin: true}
			}
		}
	}
	if sym == nil {
		return nil, fmt.Errorf("%s: undefined $%s", n.origin, n.Name)
	}
	return at(n.origin, &Ref{Name: n.Name, sym: sym}), nil
}

func (n *Ref) check(c *Compiler) (Type, error) {
	if n.sym == nil || !n.sym.typ.Valid() {
		return InvalidType, fmt.Errorf("%s: missing type for $%s", n.origin, n.Name)
	}
	return n.sym.typ, nil
}

func (n *Ref) eval(run *exec.Run, f *frame) (Value, error) {
	if n.sym.builtin {
		return exec.OperatorValue{ID: n.Name}, nil
	}
	for f != nil {
		if f.sym == n.sym {
			v, err := exec.Read(run.Context, f.value)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", n.origin, err)
			}
			return v, nil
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

func (n *ArrayExpr) check(c *Compiler) (Type, error) {
	element := NeverType
	for i, e := range n.Items {
		t, err := c.check(e)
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

func (n *ArrayExpr) eval(run *exec.Run, f *frame) (Value, error) {
	items := make(Array, len(n.Items))
	for i, e := range n.Items {
		x, err := evaluate(run, e, f)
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

func (n *RecordExpr) check(c *Compiler) (Type, error) {
	fields := make(map[string]Type, len(n.Fields))
	for _, k := range sortedKeys(n.Fields) {
		t, err := c.check(n.Fields[k])
		if err != nil {
			return InvalidType, err
		}
		fields[k] = t
	}
	return RecordOf(fields), nil
}

func (n *RecordExpr) eval(run *exec.Run, f *frame) (Value, error) {
	fields := make(Record, len(n.Fields))
	for _, k := range sortedKeys(n.Fields) {
		x, err := evaluate(run, n.Fields[k], f)
		if err != nil {
			return nil, err
		}
		fields[k] = x
	}
	return fields, nil
}

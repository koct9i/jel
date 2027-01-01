package expr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/koct9i/jel/lang"
)

func sortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func nilNode(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return r.IsNil()
	}
	return false
}

// EncodeJSON writes canonical JSON: named calls are compact, consecutive paths
// and left-associated pipelines are combined, and operator-shaped Records are
// escaped. It preserves grouping and every ordered operand list.
func EncodeJSON(t *Tree) ([]byte, error) {
	if t == nil {
		return nil, syntax("", "nil tree")
	}
	w := writer{active: make(map[any]bool)}
	v, err := w.expr(t.root)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'}), nil
}

func (t *Tree) MarshalJSON() ([]byte, error) { return EncodeJSON(t) }

// Normalize returns a new, unannotated tree in canonical form.
func Normalize(t *Tree) (*Tree, error) {
	data, err := EncodeJSON(t)
	if err != nil {
		return nil, err
	}
	return DecodeJSON(data)
}

// Equal compares canonical syntax, ignoring annotations and Record member order.
// Invalid trees compare unequal.
func Equal(a, b *Tree) bool {
	x, err := EncodeJSON(a)
	if err != nil {
		return false
	}
	y, err := EncodeJSON(b)
	return err == nil && bytes.Equal(x, y)
}

type writer struct {
	active map[any]bool
	depth  int
}

func (w *writer) enter(n any) error {
	if nilNode(n) {
		return syntax("", "missing syntax node")
	}
	if !reflect.TypeOf(n).Comparable() {
		return syntax("", "invalid syntax node %T", n)
	}
	if w.active[n] {
		return syntax("", "cycle in syntax tree")
	}
	if w.depth >= maxDepth {
		return syntax("", "syntax nesting exceeds %d", maxDepth)
	}
	w.active[n] = true
	w.depth++
	return nil
}

func (w *writer) leave(n any) {
	delete(w.active, n)
	w.depth--
}

func op(key string, payload any) map[string]any { return map[string]any{key: payload} }

func (w *writer) expr(e Expr) (any, error) {
	if t, ok := e.(TypeExpr); ok {
		payload, err := w.typ(t)
		return op("@type", payload), err
	}
	if err := w.enter(e); err != nil {
		return nil, err
	}
	defer w.leave(e)
	pos := e.Origin()
	switch n := e.(type) {
	case *Guard:
		refs := make([]any, len(n.Checks))
		for i, ref := range n.Checks {
			value, err := w.expr(ref)
			if err != nil {
				return nil, err
			}
			// A guard inspects references, including literal builtin names.
			if ref.Builtin {
				value = op("@builtin", ref.Name)
			}
			refs[i] = value
		}
		yes, err := w.expr(n.Then)
		if err != nil {
			return nil, err
		}
		no, err := w.expr(n.Else)
		return op("@guard", map[string]any{"checks": refs, "then": yes, "else": no}), err
	case *Integer:
		return n.N, nil
	case *Number:
		if !validNumber(n.Text) {
			return nil, syntax(pos, "invalid JSON number %q", n.Text)
		}
		return json.Number(n.Text), nil
	case *String:
		return n.Text, nil
	case *Boolean:
		return n.Value, nil
	case *Null:
		return nil, nil
	case *None:
		return op("@none", nil), nil
	case *Unit:
		return op("@unit", nil), nil
	case *OperatorRef:
		if _, known := jsonOperatorNames[n.Op]; !known || !lang.StrictOperator(n.Op) {
			return nil, syntax(pos, "invalid operator reference %q", n.Op)
		}
		return op("@operator", jsonOperatorNames[n.Op]), nil
	case *Blank:
		return nil, syntax(pos, "blank outside call argument")
	case *Ref:
		if n.Builtin {
			if !ValidIdentifier(n.Name) {
				return nil, syntax(pos, "invalid builtin name %q", n.Name)
			}
			if constant, ok := lang.Builtin(n.Name); ok {
				switch value := constant.Value.(type) {
				case bool:
					return value, nil
				case nil:
					return nil, nil
				case struct{}:
					return op("@unit", nil), nil
				}
			}
			return op("@builtin", n.Name), nil
		}
		if n.Name == "" {
			return op("$", nil), nil
		}
		if !ValidIdentifier(n.Name) {
			return nil, syntax(pos, "invalid variable name %q", n.Name)
		}
		return op("$", n.Name), nil
	case *Field:
		base, err := w.expr(n.Base)
		if err != nil {
			return nil, err
		}
		if ref, ok := n.Base.(*Ref); ok && ref.Name == "" {
			return op(".", n.Name), nil
		}
		if _, ok := n.Base.(*Field); ok {
			path := base.(map[string]any)["."]
			if parts, ok := path.([]any); ok {
				return op(".", append(parts, n.Name)), nil
			}
		}
		return op(".", []any{base, n.Name}), nil
	case *Filter:
		return w.operation("[]", []Expr{n.Base, n.Predicate})
	case *Projection:
		return w.operation(".()", []Expr{n.Base, n.Body})
	case *Unary:
		if n.Op != lang.OpSub && n.Op != lang.OpNot {
			return nil, syntax(pos, "invalid unary operator %q", n.Op)
		}
		return w.operation(jsonOperatorNames[n.Op], []Expr{n.Operand})
	case *Binary:
		if _, known := jsonOperatorNames[n.Op]; !known || !lang.StrictOperator(n.Op) {
			return nil, syntax(pos, "invalid binary operator %q", n.Op)
		}
		return w.operation(jsonOperatorNames[n.Op], []Expr{n.Left, n.Right})
	case *Logical:
		if n.Op != lang.OpAnd && n.Op != lang.OpOr {
			return nil, syntax(pos, "invalid logical operator %q", n.Op)
		}
		return w.operation(jsonOperatorNames[n.Op], []Expr{n.Left, n.Right})
	case *ArrayExpr:
		return w.list(n.Items)
	case *TupleExpr:
		if len(n.Items) == 0 {
			return nil, syntax(pos, "a tuple requires at least one item; use unit for an empty argument list")
		}
		return w.operation("@tuple", n.Items)
	case *RecordExpr:
		fields := make(map[string]any, len(n.Fields))
		for _, k := range sortedKeys(n.Fields) {
			v, err := w.expr(n.Fields[k])
			if err != nil {
				return nil, err
			}
			fields[k] = v
		}
		if len(fields) == 1 {
			for k := range fields {
				if Reserved(k) {
					return op("@record", fields), nil
				}
			}
		}
		return fields, nil
	case *MapExpr:
		entries := make([]any, len(n.Entries))
		for i, pair := range n.Entries {
			v, err := w.list([]Expr{pair.Left, pair.Right})
			if err != nil {
				return nil, err
			}
			entries[i] = v
		}
		return op("@map", entries), nil
	case *IntrinsicCall:
		if n.Name == "" {
			return nil, syntax(pos, "Ic requires a nonempty intrinsic name")
		}
		prefix := []any{n.Name}
		if n.Result != nil {
			typ, err := w.expr(n.Result)
			if err != nil {
				return nil, err
			}
			prefix = append(prefix, typ)
		} else if len(n.Args) > 0 {
			if _, typed := n.Args[0].(TypeExpr); typed {
				return nil, syntax(pos, "Ic with a leading type argument requires an explicit result type")
			}
		}
		args, err := w.list(n.Args)
		return op("Ic", append(prefix, args...)), err
	case *Call:
		callee, err := w.expr(n.Callee)
		if err != nil {
			return nil, err
		}
		args := make([]any, len(n.Args))
		for i, arg := range n.Args {
			if blank, ok := arg.(*Blank); ok && blank != nil {
				args[i] = op("@blank", nil)
				continue
			}
			args[i], err = w.expr(arg)
			if err != nil {
				return nil, err
			}
		}
		if ref, ok := n.Callee.(*Ref); ok && ref.Name != "" && !ref.Builtin {
			return op("$"+ref.Name, args), nil
		}
		return op("()", append([]any{callee}, args...)), nil
	case *Pipeline:
		if len(n.Stages) == 0 {
			return nil, syntax(pos, "pipeline requires at least one stage")
		}
		input, err := w.expr(n.Input)
		if err != nil {
			return nil, err
		}
		args := []any{input}
		if _, ok := n.Input.(*Pipeline); ok {
			args = input.(map[string]any)["~>"].([]any)
		}
		for _, call := range n.Stages {
			if !pipelineStage(call) {
				return nil, syntax(pos, "pipeline stage must be a call, intrinsic name, or type value")
			}
			stage, err := w.expr(call)
			if err != nil {
				return nil, err
			}
			args = append(args, stage)
		}
		return op("~>", args), nil
	case *Function:
		params := make([]any, len(n.Params))
		contexts := 0
		for i, p := range n.Params {
			if p.Context {
				contexts++
			}
			v, err := w.parameter(p, pos)
			if err != nil {
				return nil, err
			}
			params[i] = v
		}
		if contexts > 1 {
			return nil, syntax(pos, "a function has at most one context parameter")
		}
		body, err := w.expr(n.Body)
		return op("@function", map[string]any{"params": params, "body": body}), err
	case *Block:
		args := make([]any, 0, len(n.Bindings)+1)
		for _, b := range n.Bindings {
			if b.Context {
				return nil, syntax(pos, "a block binding cannot bind the context")
			}
			decl, err := w.parameter(b.Parameter, pos)
			if err != nil {
				return nil, err
			}
			value, err := w.expr(b.Value)
			if err != nil {
				return nil, err
			}
			args = append(args, op(":=", []any{decl, value}))
		}
		result, err := w.expr(n.Result)
		return op("@block", append(args, result)), err
	case *Ascription:
		e, err := w.expr(n.Expr)
		if err != nil {
			return nil, err
		}
		t, err := w.typ(n.TypeExpr)
		return op(":", []any{e, t}), err
	default:
		return nil, syntax(pos, "unknown expression %T", e)
	}
}

func (w *writer) list(es []Expr) ([]any, error) {
	out := make([]any, len(es))
	for i, e := range es {
		v, err := w.expr(e)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (w *writer) operation(key string, es []Expr) (any, error) {
	args, err := w.list(es)
	return op(key, args), err
}

func (w *writer) parameter(p Parameter, pos string) (any, error) {
	if !ValidIdentifier(p.Name) {
		return nil, syntax(pos, "invalid declaration name %q", p.Name)
	}
	if p.Type == nil && !p.Context {
		return p.Name, nil
	}
	out := map[string]any{"name": p.Name}
	if p.Type != nil {
		t, err := w.typ(p.Type)
		if err != nil {
			return nil, err
		}
		out["type"] = t
	}
	if p.Context {
		out["context"] = true
	}
	return out, nil
}

func (w *writer) typ(t TypeExpr) (any, error) {
	if err := w.enter(t); err != nil {
		return nil, err
	}
	defer w.leave(t)
	switch n := t.(type) {
	case *TypeName:
		if !ValidTypeName(n.Name) {
			return nil, syntax("", "invalid type name %q", n.Name)
		}
		return n.Name, nil
	case *RecordType:
		fields := make(map[string]any, len(n.Fields))
		for _, k := range sortedKeys(n.Fields) {
			v, err := w.typ(n.Fields[k])
			if err != nil {
				return nil, err
			}
			fields[k] = v
		}
		return op("@record", fields), nil
	case *TypeApply:
		if n.Name != "->" && !ValidTypeName(n.Name) {
			return nil, syntax("", "invalid type constructor %q", n.Name)
		}
		return w.typeApplication(n.Name, n.Args)
	case *UnionType:
		return w.typeApplication("|", n.Members)
	case *IntersectionType:
		return w.typeApplication("&", n.Members)
	default:
		return nil, fmt.Errorf("unknown type expression %T", t)
	}
}

func (w *writer) typeApplication(name string, types []TypeExpr) (any, error) {
	if name == "function" {
		name = "->"
	}
	if err := typeArity(name, len(types), len(types) != 1, ""); err != nil {
		return nil, err
	}
	args := make([]any, len(types))
	for i, t := range types {
		v, err := w.typ(t)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	if len(args) == 1 {
		return op(name, args[0]), nil
	}
	return op(name, args), nil
}

func validNumber(s string) bool {
	return s != "" && (s[0] == '-' || s[0] >= '0' && s[0] <= '9') &&
		bytes.Equal(bytes.TrimSpace([]byte(s)), []byte(s)) && json.Valid([]byte(s))
}

// JSON reserves explicit tags for logical forms; source spellings stay on the
// descriptors. The codec maps contain only the declared syntax operators.
var jsonOperatorNames = func() map[lang.Op]string {
	names := make(map[lang.Op]string)
	for _, op := range lang.Operations() {
		names[op] = op.Source()
	}
	names[lang.OpNot] = "@not"
	names[lang.OpAnd] = "@and"
	names[lang.OpOr] = "@or"
	return names
}()

var jsonOperators = func() map[string]lang.Op {
	operators := make(map[string]lang.Op, len(jsonOperatorNames))
	for op, name := range jsonOperatorNames {
		operators[name] = op
	}
	return operators
}()

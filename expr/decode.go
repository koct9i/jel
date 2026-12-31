package expr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/koct9i/jel/lang"
	"io"
	"strconv"
	"strings"

	"github.com/koct9i/jel/types"
)

const (
	maxDepth = 512
	// A nested block initializer adds four wire containers per expression.
	// Keep the wire limit large enough to read every accepted tree's output.
	maxJSONDepth = 4 * maxDepth
)

func pointer(path, key string) string {
	return path + "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(key)
}

// DecodeJSON reads one JSON AST document. Duplicate keys are rejected in every
// object, including declarations, types and raw data below @literal.
func DecodeJSON(data []byte) (*Tree, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := readJSON(d, "#", 0)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("unexpected trailing JSON value")
		}
		return nil, syntax("#", "%v", err)
	}
	root, err := decodeExpr(v, "#", false)
	if err != nil {
		return nil, err
	}
	return NewTree(root)
}

func (t *Tree) UnmarshalJSON(data []byte) error {
	parsed, err := DecodeJSON(data)
	if err == nil {
		*t = *parsed
	}
	return err
}

func readJSON(d *json.Decoder, pos string, depth int) (any, error) {
	if depth > maxJSONDepth {
		return nil, syntax(pos, "JSON nesting exceeds %d", maxJSONDepth)
	}
	tok, err := d.Token()
	if err != nil {
		return nil, syntax(pos, "%v", err)
	}
	switch tok {
	case json.Delim('{'):
		out := make(map[string]any)
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, syntax(pos, "%v", err)
			}
			name, ok := key.(string)
			if !ok {
				return nil, syntax(pos, "expected object key")
			}
			loc := pointer(pos, name)
			if _, exists := out[name]; exists {
				return nil, syntax(loc, "duplicate object key %q", name)
			}
			out[name], err = readJSON(d, loc, depth+1)
			if err != nil {
				return nil, err
			}
		}
		if _, err := d.Token(); err != nil {
			return nil, syntax(pos, "%v", err)
		}
		return out, nil
	case json.Delim('['):
		out := make([]any, 0)
		for d.More() {
			v, err := readJSON(d, pointer(pos, strconv.Itoa(len(out))), depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		if _, err := d.Token(); err != nil {
			return nil, syntax(pos, "%v", err)
		}
		return out, nil
	default:
		return tok, nil
	}
}

func numberExpr(text, pos string) Expr {
	if n, err := strconv.ParseInt(text, 10, 64); err == nil && text != "-0" {
		return at(pos, &Integer{N: n})
	}
	return at(pos, &Number{Text: text})
}

func decodeExpr(v any, pos string, literal bool) (Expr, error) {
	switch v := v.(type) {
	case nil:
		return at(pos, &Null{}), nil
	case bool:
		return at(pos, &Boolean{Value: v}), nil
	case string:
		return at(pos, &String{Text: v}), nil
	case json.Number:
		return numberExpr(string(v), pos), nil
	case []any:
		items, err := decodeList(v, pos, literal)
		return at(pos, &ArrayExpr{Items: items}), err
	case map[string]any:
		if !literal && len(v) == 1 {
			for op, payload := range v {
				if Reserved(op) {
					return decodeOp(op, payload, pointer(pos, op))
				}
			}
		}
		return decodeRecord(v, pos, literal)
	default:
		return nil, syntax(pos, "expected JSON expression")
	}
}

func decodeList(v []any, pos string, literal bool) ([]Expr, error) {
	out := make([]Expr, len(v))
	for i, x := range v {
		e, err := decodeExpr(x, pointer(pos, strconv.Itoa(i)), literal)
		if err != nil {
			return nil, err
		}
		out[i] = e
	}
	return out, nil
}

func decodeRecord(v map[string]any, pos string, literal bool) (Expr, error) {
	fields := make(map[string]Expr, len(v))
	for _, name := range sortedKeys(v) {
		e, err := decodeExpr(v[name], pointer(pos, name), literal)
		if err != nil {
			return nil, err
		}
		fields[name] = e
	}
	return at(pos, &RecordExpr{Fields: fields}), nil
}

func operands(v any, pos string, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min || (max >= 0 && len(a) > max) {
		if min == max {
			return nil, syntax(pos, "expected an array of %d operands", min)
		}
		return nil, syntax(pos, "expected an operand array with at least %d items", min)
	}
	return a, nil
}

func decodeOp(op string, payload any, pos string) (Expr, error) {
	switch op {
	case "@tuple":
		args, err := operands(payload, pos, 1, -1)
		if err != nil {
			return nil, err
		}
		items, err := decodeList(args, pos, false)
		return at(pos, &TupleExpr{Items: items}), err
	case "Ic":
		args, err := operands(payload, pos, 1, -1)
		if err != nil {
			return nil, err
		}
		name, ok := args[0].(string)
		if !ok || name == "" {
			return nil, syntax(pointer(pos, "0"), "Ic requires a nonempty literal intrinsic name")
		}
		items := make([]Expr, len(args)-1)
		for i, arg := range args[1:] {
			items[i], err = decodeExpr(arg, pointer(pos, strconv.Itoa(i+1)), false)
			if err != nil {
				return nil, err
			}
		}
		call := at(pos, &IntrinsicCall{Name: name, Args: items})
		if len(items) > 0 {
			if result, typed := items[0].(TypeExpr); typed {
				call.Result, call.Args = result, items[1:]
			}
		}
		return call, nil
	case "@guard":
		obj, ok := payload.(map[string]any)
		_, thenPresent := obj["then"]
		_, elsePresent := obj["else"]
		if !ok || len(obj) != 3 || !thenPresent || !elsePresent {
			return nil, syntax(pos, "expected guard checks, then and else")
		}
		checks, ok := obj["checks"].([]any)
		if !ok {
			return nil, syntax(pos, "expected guard reference array")
		}
		n := at(pos, &Guard{Checks: make([]*Ref, len(checks))})
		for i, raw := range checks {
			e, err := decodeExpr(raw, pointer(pointer(pos, "checks"), strconv.Itoa(i)), false)
			if err != nil {
				return nil, err
			}
			ref, ok := e.(*Ref)
			if !ok {
				return nil, syntax(pos, "guard checks must be references")
			}
			n.Checks[i] = ref
		}
		var err error
		n.Then, err = decodeExpr(obj["then"], pointer(pos, "then"), false)
		if err != nil {
			return nil, err
		}
		n.Else, err = decodeExpr(obj["else"], pointer(pos, "else"), false)
		return n, err
	case "@builtin":
		name, ok := payload.(string)
		if !ok || !ValidIdentifier(name) {
			return nil, syntax(pos, "invalid builtin name")
		}
		return at(pos, &Ref{Name: name, Builtin: true}), nil
	case "$":
		if payload == nil {
			return at(pos, &Ref{}), nil
		}
		name, ok := payload.(string)
		if !ok || !ValidIdentifier(name) {
			return nil, syntax(pos, "invalid variable name")
		}
		return at(pos, &Ref{Name: name}), nil
	case "@none", "@unit":
		if payload != nil {
			return nil, syntax(pos, "expected null payload")
		}
		if op == "@none" {
			return at(pos, &None{}), nil
		}
		return at(pos, &Unit{}), nil
	case "@operator":
		token, ok := payload.(string)
		operator := sourceOperator(token)
		if !ok || !lang.StrictOperator(operator) {
			return nil, syntax(pos, "invalid operator reference")
		}
		return at(pos, &OperatorRef{Op: operator}), nil
	case "@blank":
		if payload != nil {
			return nil, syntax(pos, "expected null blank payload")
		}
		return at(pos, &Blank{}), nil
	case "@literal":
		return decodeExpr(payload, pos, true)
	case "@record":
		obj, ok := payload.(map[string]any)
		if !ok {
			return nil, syntax(pos, "expected a Record object")
		}
		return decodeRecord(obj, pos, false)
	case "@type":
		return decodeType(payload, pos)
	case "@function":
		obj, ok := payload.(map[string]any)
		if !ok || len(obj) != 2 {
			return nil, syntax(pos, "expected function object with params and body")
		}
		params, ok := obj["params"].([]any)
		body, found := obj["body"]
		if !ok || !found {
			return nil, syntax(pos, "expected function params array and body")
		}
		out := at(pos, &Function{Params: make([]Parameter, len(params))})
		contexts := 0
		for i, param := range params {
			p, err := decodeParameter(param, pointer(pointer(pos, "params"), strconv.Itoa(i)))
			if err != nil {
				return nil, err
			}
			out.Params[i] = p
			if p.Context {
				contexts++
			}
		}
		if contexts > 1 {
			return nil, syntax(pos, "a function has at most one context parameter")
		}
		var err error
		out.Body, err = decodeExpr(body, pointer(pos, "body"), false)
		return out, err
	case "@block":
		args, err := operands(payload, pos, 1, -1)
		if err != nil {
			return nil, err
		}
		out := at(pos, &Block{Bindings: make([]Binding, 0, len(args)-1)})
		for i, v := range args[:len(args)-1] {
			loc := pointer(pos, strconv.Itoa(i))
			obj, ok := v.(map[string]any)
			if !ok || len(obj) != 1 {
				return nil, syntax(loc, "expected := binding")
			}
			pair, err := operands(obj[":="], pointer(loc, ":="), 2, 2)
			if err != nil {
				return nil, err
			}
			decl, err := decodeParameter(pair[0], pointer(pointer(loc, ":="), "0"))
			if err != nil {
				return nil, err
			}
			if decl.Context {
				return nil, syntax(loc, "a block binding cannot bind the context")
			}
			value, err := decodeExpr(pair[1], pointer(pointer(loc, ":="), "1"), false)
			if err != nil {
				return nil, err
			}
			out.Bindings = append(out.Bindings, Binding{Parameter: decl, Value: value})
		}
		out.Result, err = decodeExpr(args[len(args)-1], pointer(pos, strconv.Itoa(len(args)-1)), false)
		return out, err
	case "@map":
		args, err := operands(payload, pos, 0, -1)
		if err != nil {
			return nil, err
		}
		out := at(pos, &MapExpr{Entries: make([]Pair[Expr], len(args))})
		for i, entry := range args {
			loc := pointer(pos, strconv.Itoa(i))
			pair, err := operands(entry, loc, 2, 2)
			if err != nil {
				return nil, err
			}
			es, err := decodeList(pair, loc, false)
			if err != nil {
				return nil, err
			}
			out.Entries[i] = Pair[Expr]{es[0], es[1]}
		}
		return out, nil
	case ".":
		if name, ok := payload.(string); ok {
			return at(pos, &Field{Base: at(pos, &Ref{}), Name: name}), nil
		}
		args, err := operands(payload, pos, 2, -1)
		if err != nil {
			return nil, err
		}
		base, err := decodeExpr(args[0], pointer(pos, "0"), false)
		if err != nil {
			return nil, err
		}
		for i, label := range args[1:] {
			loc := pointer(pos, strconv.Itoa(i+1))
			name, ok := label.(string)
			if !ok {
				return nil, syntax(loc, "expected literal field name")
			}
			base = at(loc, &Field{Base: base, Name: name})
		}
		return base, nil
	case ":":
		args, err := operands(payload, pos, 2, 2)
		if err != nil {
			return nil, err
		}
		e, err := decodeExpr(args[0], pointer(pos, "0"), false)
		if err != nil {
			return nil, err
		}
		t, err := decodeType(args[1], pointer(pos, "1"))
		return at(pos, &Ascription{Expr: e, TypeExpr: t}), err
	case "~>":
		args, err := operands(payload, pos, 2, -1)
		if err != nil {
			return nil, err
		}
		es, err := decodeList(args, pos, false)
		if err != nil {
			return nil, err
		}
		out := at(pos, &Pipeline{Input: es[0], Stages: es[1:]})
		for i, stage := range es[1:] {
			if !pipelineStage(stage) {
				return nil, syntax(pointer(pos, strconv.Itoa(i+1)), "pipeline stage must be a call, intrinsic name, or type value")
			}
		}
		return out, nil
	case "()":
		args, err := operands(payload, pos, 1, -1)
		if err != nil {
			return nil, err
		}
		es, err := decodeList(args, pos, false)
		if err != nil {
			return nil, err
		}
		return at(pos, &Call{Callee: es[0], Args: es[1:]}), nil
	case "+", "-", "*", "/", "%", "=", "!=", "<", "<=", ">", ">=", "@and", "@or", "@not", "[]", ".()":
		min, max := 2, 2
		if op == "-" {
			min = 1
		}
		if op == "@not" {
			min, max = 1, 1
		}
		args, err := operands(payload, pos, min, max)
		if err != nil {
			return nil, err
		}
		es, err := decodeList(args, pos, false)
		if err != nil {
			return nil, err
		}
		if len(es) == 1 {
			return at(pos, &Unary{Op: jsonOperators[op], Operand: es[0]}), nil
		}
		pair := Pair[Expr]{es[0], es[1]}
		switch op {
		case "[]":
			return at(pos, &Filter{Base: es[0], Predicate: es[1]}), nil
		case ".()":
			return at(pos, &Projection{Base: es[0], Body: es[1]}), nil
		case "@and", "@or":
			return at(pos, &Logical{Op: jsonOperators[op], Pair: pair}), nil
		default:
			return at(pos, &Binary{Op: jsonOperators[op], Pair: pair}), nil
		}
	default:
		if strings.HasPrefix(op, "$") && ValidIdentifier(op[1:]) {
			args, err := operands(payload, pos, 0, -1)
			if err != nil {
				return nil, err
			}
			es, err := decodeList(args, pos, false)
			return at(pos, &Call{Callee: at(pos, &Ref{Name: op[1:]}), Args: es}), err
		}
		return nil, syntax(pos, "unknown or misplaced operator %q", op)
	}
}

func decodeParameter(v any, pos string) (Parameter, error) {
	if name, ok := v.(string); ok && ValidIdentifier(name) {
		return Parameter{Name: name}, nil
	}
	obj, ok := v.(map[string]any)
	if !ok || len(obj) < 2 || len(obj) > 3 {
		return Parameter{}, syntax(pos, "expected name or typed declaration")
	}
	name, ok := obj["name"].(string)
	if !ok || !ValidIdentifier(name) {
		return Parameter{}, syntax(pos, "expected declaration name and type")
	}
	p := Parameter{Name: name}
	for key, value := range obj {
		switch key {
		case "name":
		case "type":
			t, err := decodeType(value, pointer(pos, "type"))
			if err != nil {
				return Parameter{}, err
			}
			p.Type = t
		case "context":
			context, ok := value.(bool)
			if !ok || !context {
				return Parameter{}, syntax(pos, "context must be true")
			}
			p.Context = true
		default:
			return Parameter{}, syntax(pos, "unknown declaration property %q", key)
		}
	}
	if p.Type == nil && !p.Context {
		return Parameter{}, syntax(pos, "expected declaration type or context")
	}
	return p, nil
}

func decodeType(v any, pos string) (TypeExpr, error) {
	if name, ok := v.(string); ok && ValidTypeName(name) {
		return typeAt(pos, &TypeName{Name: name}), nil
	}
	obj, ok := v.(map[string]any)
	if !ok || len(obj) != 1 {
		return nil, syntax(pos, "expected type name or single-key type constructor")
	}
	for name, payload := range obj {
		loc := pointer(pos, name)
		if name == "@record" {
			fields, ok := payload.(map[string]any)
			if !ok {
				return nil, syntax(loc, "expected Record type fields")
			}
			out := typeAt(pos, &RecordType{Fields: make(map[string]TypeExpr, len(fields))})
			for _, k := range sortedKeys(fields) {
				t, err := decodeType(fields[k], pointer(loc, k))
				if err != nil {
					return nil, err
				}
				out.Fields[k] = t
			}
			return out, nil
		}
		if name != "->" && name != "|" && name != "&" && !ValidTypeName(name) {
			return nil, syntax(loc, "invalid type constructor %q", name)
		}
		args, array := payload.([]any)
		if !array {
			args = []any{payload}
		}
		if err := typeArity(name, len(args), array, loc); err != nil {
			return nil, err
		}
		ts := make([]TypeExpr, len(args))
		for i, arg := range args {
			path := loc
			if array {
				path = pointer(loc, strconv.Itoa(i))
			}
			t, err := decodeType(arg, path)
			if err != nil {
				return nil, err
			}
			ts[i] = t
		}
		switch name {
		case "|":
			return typeAt(pos, &UnionType{Members: ts}), nil
		case "&":
			return typeAt(pos, &IntersectionType{Members: ts}), nil
		default:
			return typeAt(pos, &TypeApply{Name: name, Args: ts}), nil
		}
	}
	panic("unreachable")
}

func typeArity(name string, n int, array bool, pos string) error {
	if n == 0 || (n == 1 && array) {
		return syntax(pos, "unary constructors take a type directly, multiple arguments take an array")
	}
	if err := types.CheckArity(name, n); err != nil {
		return syntax(pos, "%v", err)
	}
	return nil
}

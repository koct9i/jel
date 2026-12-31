package expr

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/koct9i/jel/lang"
)

// Format returns text whose parsed canonical tree equals t. A zero-binding
// Block and explicit builtin references have no distinct text
// spelling and return an error. JSON can round-trip every syntax node.
func Format(t *Tree) (string, error) {
	if _, err := EncodeJSON(t); err != nil {
		return "", err
	}
	return formatExpr(t.root)
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func fieldLabel(s string) string {
	if ValidIdentifier(s) {
		return s
	}
	return quote(s)
}

func formatExpr(e Expr) (string, error) {
	switch n := e.(type) {
	case *Guard:
		return "", fmt.Errorf("a guard has no source spelling")
	case *Integer:
		return strconv.FormatInt(n.N, 10), nil
	case *Number:
		return n.Text, nil
	case *String:
		return quote(n.Text), nil
	case *Boolean:
		return strconv.FormatBool(n.Value), nil
	case *Null:
		return "null", nil
	case *None:
		return "none", nil
	case *Unit:
		return "unit", nil
	case *Blank:
		return "_", nil
	case *OperatorRef:
		return "(" + n.Op.Source() + ")", nil
	case *Ref:
		if n.Builtin {
			return "", fmt.Errorf("explicit builtin reference has no text spelling")
		}
		return "$" + n.Name, nil
	case *Field:
		if ref, ok := n.Base.(*Ref); ok && ref.Name == "" && bareField(n.Name) {
			return n.Name, nil
		}
		base, err := formatExpr(n.Base)
		return base + "." + fieldLabel(n.Name), err
	case *Filter:
		base, err := formatExpr(n.Base)
		if err != nil {
			return "", err
		}
		pred, err := formatExpr(n.Predicate)
		return base + "[" + pred + "]", err
	case *Projection:
		base, err := formatExpr(n.Base)
		if err != nil {
			return "", err
		}
		body, err := formatExpr(n.Body)
		return base + ".(" + body + ")", err
	case *Unary:
		x, err := formatExpr(n.Operand)
		if n.Op == lang.OpNot {
			return "(not (" + x + "))", err
		}
		return "(-(" + x + "))", err
	case *Binary:
		return formatInfix(n.Left, n.Op.Source(), n.Right)
	case *Logical:
		return formatInfix(n.Left, n.Op.Source(), n.Right)
	case *ArrayExpr:
		items, err := formatList(n.Items)
		return "[" + strings.Join(items, ", ") + "]", err
	case *TupleExpr:
		items, err := formatList(n.Items)
		tail := ""
		if len(items) == 1 {
			tail = ","
		}
		return "(" + strings.Join(items, ", ") + tail + ")", err
	case *RecordExpr:
		fields := make([]string, 0, len(n.Fields))
		for _, k := range sortedKeys(n.Fields) {
			v, err := formatExpr(n.Fields[k])
			if err != nil {
				return "", err
			}
			fields = append(fields, fieldLabel(k)+": "+v)
		}
		return "{" + strings.Join(fields, ", ") + "}", nil
	case *MapExpr:
		entries := make([]string, len(n.Entries))
		for i, p := range n.Entries {
			key, err := formatExpr(p.Left)
			if err != nil {
				return "", err
			}
			value, err := formatExpr(p.Right)
			if err != nil {
				return "", err
			}
			entries[i] = key + " => " + value
		}
		return "map {" + strings.Join(entries, ", ") + "}", nil
	case *IntrinsicCall:
		args, err := formatList(n.Args)
		if n.Result != nil {
			args = append([]string{"type(" + formatType(n.Result) + ")"}, args...)
		}
		return "Ic(" + strings.Join(append([]string{quote(n.Name)}, args...), ", ") + ")", err
	case *Call:
		var callee string
		var err error
		if typ, ok := n.Callee.(TypeExpr); ok && typeCallSyntax(typ) {
			callee = formatType(typ)
		} else if field, ok := n.Callee.(*Field); ok && (capitalizedTypeName(field.Name) || field.Name == "type") {
			callee, err = formatCallField(field)
		} else {
			callee, err = formatExpr(n.Callee)
		}
		if err != nil {
			return "", err
		}
		args, err := formatList(n.Args)
		return callee + "(" + strings.Join(args, ", ") + ")", err
	case *Pipeline:
		input, err := formatExpr(n.Input)
		if err != nil {
			return "", err
		}
		parts := []string{input}
		for _, stage := range n.Stages {
			if typ, ok := stage.(TypeExpr); ok {
				parts = append(parts, formatType(typ))
				continue
			}
			s, err := formatExpr(stage)
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
		}
		return "(" + strings.Join(parts, " ~> ") + ")", nil
	case *Function:
		params := make([]string, len(n.Params))
		for i, param := range n.Params {
			if param.Context {
				return "", fmt.Errorf("a contextual parameter has no source spelling")
			}
			params[i] = formatParameter(param)
		}
		body, err := formatExpr(n.Body)
		return "function(" + strings.Join(params, ", ") + ") { " + body + " }", err
	case *Block:
		if len(n.Bindings) == 0 {
			return "", syntax(n.Origin(), "a zero-binding @block has no distinct text spelling")
		}
		parts := make([]string, 0, len(n.Bindings)+1)
		for _, b := range n.Bindings {
			v, err := formatExpr(b.Value)
			if err != nil {
				return "", err
			}
			parts = append(parts, formatParameter(b.Parameter)+" := "+v)
		}
		result, err := formatExpr(n.Result)
		return "(" + strings.Join(append(parts, result), "; ") + ")", err
	case *Ascription:
		x, err := formatExpr(n.Expr)
		return "(" + x + " : " + formatType(n.TypeExpr) + ")", err
	case TypeExpr:
		return "type(" + formatType(n) + ")", nil
	}
	return "", syntax(e.Origin(), "cannot format expression %T", e)
}

// Keep context field calls distinct from capitalized type-call syntax.
func formatCallField(n *Field) (string, error) {
	var base string
	var err error
	if parent, ok := n.Base.(*Field); ok {
		base, err = formatCallField(parent)
	} else {
		base, err = formatExpr(n.Base)
	}
	return base + "." + fieldLabel(n.Name), err
}

func formatInfix(left Expr, op string, right Expr) (string, error) {
	a, err := formatExpr(left)
	if err != nil {
		return "", err
	}
	b, err := formatExpr(right)
	return "(" + a + " " + op + " " + b + ")", err
}

func formatList(es []Expr) ([]string, error) {
	out := make([]string, len(es))
	for i, e := range es {
		s, err := formatExpr(e)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

func formatParameter(p Parameter) string {
	s := "$" + p.Name
	if p.Type != nil {
		s += ": " + formatType(p.Type)
	}
	return s
}

func formatType(t TypeExpr) string {
	switch n := t.(type) {
	case *TypeName:
		return n.Name
	case *TypeApply:
		name := n.Name
		if name == "->" {
			name = "Function"
		}
		parts := make([]string, len(n.Args))
		for i, t := range n.Args {
			parts[i] = formatType(t)
		}
		return name + "<" + strings.Join(parts, ", ") + ">"
	case *RecordType:
		fields := make([]string, 0, len(n.Fields))
		for _, k := range sortedKeys(n.Fields) {
			fields = append(fields, fieldLabel(k)+": "+formatType(n.Fields[k]))
		}
		return "{" + strings.Join(fields, ", ") + "}"
	case *UnionType:
		parts := make([]string, len(n.Members))
		for i, t := range n.Members {
			parts[i] = formatType(t)
		}
		return "(" + strings.Join(parts, " | ") + ")"
	case *IntersectionType:
		parts := make([]string, len(n.Members))
		for i, t := range n.Members {
			parts[i] = formatType(t)
		}
		return "(" + strings.Join(parts, " & ") + ")"
	}
	panic("formatType called without validation")
}

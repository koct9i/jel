package expr

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/koct9i/jel/lang"
)

type tokenKind uint8

const (
	tSymbol tokenKind = iota
	tIdent
	tNumber
	tString
	tEOF
)

type token struct {
	kind       tokenKind
	text, pos  string
	start, end int
}

type lexer struct {
	src               string
	off, line, column int
}

func (l *lexer) advance() rune {
	r, size := utf8.DecodeRuneInString(l.src[l.off:])
	l.off += size
	if r == '\n' {
		l.line++
		l.column = 1
	} else {
		l.column++
	}
	return r
}

func (l *lexer) current() rune {
	if l.off == len(l.src) {
		return -1
	}
	r, _ := utf8.DecodeRuneInString(l.src[l.off:])
	return r
}

func (l *lexer) next() (token, error) {
	for {
		for unicode.IsSpace(l.current()) {
			l.advance()
		}
		rest := l.src[l.off:]
		if strings.HasPrefix(rest, "//") {
			for l.current() != -1 && l.current() != '\n' {
				l.advance()
			}
			continue
		}
		if strings.HasPrefix(rest, "/*") {
			pos := fmt.Sprintf("%d:%d", l.line, l.column)
			l.advance()
			l.advance()
			for !strings.HasPrefix(l.src[l.off:], "*/") {
				if l.current() == -1 {
					return token{}, syntax(pos, "unterminated comment")
				}
				l.advance()
			}
			l.advance()
			l.advance()
			continue
		}
		break
	}
	t := token{pos: fmt.Sprintf("%d:%d", l.line, l.column), start: l.off}
	r := l.current()
	switch {
	case r == -1:
		t.kind = tEOF
	case r == '_' || unicode.IsLetter(r):
		t.kind = tIdent
		for r := l.current(); r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r); r = l.current() {
			l.advance()
		}
	case r >= '0' && r <= '9':
		t.kind = tNumber
		for l.current() >= '0' && l.current() <= '9' {
			l.advance()
		}
		if l.current() == '.' && l.off+1 < len(l.src) && l.src[l.off+1] >= '0' && l.src[l.off+1] <= '9' {
			l.advance()
			for l.current() >= '0' && l.current() <= '9' {
				l.advance()
			}
		}
		if l.current() == 'e' || l.current() == 'E' {
			l.advance()
			if l.current() == '+' || l.current() == '-' {
				l.advance()
			}
			for l.current() >= '0' && l.current() <= '9' {
				l.advance()
			}
		}
		if !validNumber(l.src[t.start:l.off]) {
			return token{}, syntax(t.pos, "invalid decimal number")
		}
	case r == '"':
		t.kind = tString
		l.advance()
		closed := false
		for l.current() != -1 {
			r := l.advance()
			if r == '"' {
				closed = true
				break
			}
			if r == '\\' && l.current() != -1 {
				l.advance()
			}
		}
		var s string
		if !closed || json.Unmarshal([]byte(l.src[t.start:l.off]), &s) != nil {
			return token{}, syntax(t.pos, "invalid or unterminated JSON string")
		}
	default:
		for _, op := range []string{">=", "<=", "!=", ":=", "=>", "~>", "->"} {
			if strings.HasPrefix(l.src[l.off:], op) {
				l.advance()
				l.advance()
				t.text, t.end = op, l.off
				return t, nil
			}
		}
		if !strings.ContainsRune("$+-*/%=<>.()[]{}:,;|&", r) {
			return token{}, syntax(t.pos, "unexpected character %q", r)
		}
		l.advance()
	}
	t.text, t.end = l.src[t.start:l.off], l.off
	return t, nil
}

type parser struct {
	tokens []token
	i      int
	depth  int
}

// Parse reads Jel expression syntax, including paths, calls, pipelines, blocks,
// functions and type ascriptions. Strings use JSON quoting. Quoted path labels
// can be written as $."two words".
// Type values use type(T); capitalized names can be used directly as type callees.
func Parse(src string) (*Tree, error) {
	if !utf8.ValidString(src) {
		return nil, syntax("1:1", "source is not valid UTF-8")
	}
	l := lexer{src: src, line: 1, column: 1}
	p := new(parser)
	for {
		t, err := l.next()
		if err != nil {
			return nil, err
		}
		p.tokens = append(p.tokens, t)
		if t.kind == tEOF {
			break
		}
	}
	root, err := p.block(p.tok().pos)
	if err != nil {
		return nil, err
	}
	if p.tok().kind != tEOF {
		return nil, syntax(p.tok().pos, "unexpected %q", p.tok().text)
	}
	return NewTree(root)
}

func (p *parser) tok() token { return p.tokens[p.i] }
func (p *parser) is(s string) bool {
	t := p.tok()
	return (t.kind == tSymbol || t.kind == tIdent) && t.text == s
}
func (p *parser) take(s string) bool {
	if p.is(s) {
		p.i++
		return true
	}
	return false
}
func (p *parser) expect(s string) error {
	if !p.take(s) {
		return syntax(p.tok().pos, "expected %s, got %q", s, p.tok().text)
	}
	return nil
}

func (p *parser) expr(min int) (Expr, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, syntax(p.tok().pos, "expression nesting exceeds %d", maxDepth)
	}
	left, err := p.prefix()
	if err != nil {
		return nil, err
	}
	left, err = p.suffix(left)
	if err != nil {
		return nil, err
	}
	for {
		t := p.tok()
		prec := 0
		var operator lang.Op
		if t.kind == tSymbol || t.kind == tIdent {
			operator = sourceOperator(t.text)
			if operator != nil {
				prec = operator.Precedence()
			}
		}
		if prec == 0 || prec < min {
			return left, nil
		}
		p.i++
		if t.text == ":" {
			typ, err := p.typ(0)
			if err != nil {
				return nil, err
			}
			left = at(t.pos, &Ascription{Expr: left, TypeExpr: typ})
			continue
		}
		var right Expr
		if t.text == "~>" {
			right, err = p.pipelineTarget(prec + 1)
		} else {
			right, err = p.expr(prec + 1)
		}
		if err != nil {
			return nil, err
		}
		switch t.text {
		case "~>":
			if !pipelineStage(right) {
				return nil, syntax(right.Origin(), "pipeline stage must be a call, intrinsic name, or type value")
			}
			left = at(t.pos, &Pipeline{Input: left, Stages: []Expr{right}})
		case "and", "or":
			left = at(t.pos, &Logical{Op: operator, Pair: Pair[Expr]{left, right}})
		default:
			left = at(t.pos, &Binary{Op: operator, Pair: Pair[Expr]{left, right}})
		}
	}
}

func (p *parser) prefix() (Expr, error) {
	t := p.tok()
	if t.kind == tEOF {
		return nil, syntax(t.pos, "expected expression")
	}
	p.i++
	switch t.kind {
	case tNumber:
		return numberExpr(t.text, t.pos), nil
	case tString:
		return at(t.pos, &String{Text: unquote(t.text)}), nil
	case tIdent:
		switch t.text {
		case "type":
			if !p.take("(") {
				return at(t.pos, &Field{Base: at(t.pos, &Ref{}), Name: t.text}), nil
			}
			typ, err := p.typ(0)
			if err != nil {
				return nil, err
			}
			return typ, p.expect(")")
		case "Ic":
			if err := p.expect("("); err != nil {
				return nil, err
			}
			args, err := p.exprList(")")
			if err != nil {
				return nil, err
			}
			if len(args) == 0 {
				return nil, syntax(t.pos, "Ic requires an intrinsic name")
			}
			name, ok := args[0].(*String)
			if !ok || name.Text == "" {
				return nil, syntax(t.pos, "Ic requires a nonempty literal intrinsic name")
			}
			call := at(t.pos, &IntrinsicCall{Name: name.Text, Args: args[1:]})
			if len(call.Args) > 0 {
				if result, typed := call.Args[0].(TypeExpr); typed {
					call.Result, call.Args = result, call.Args[1:]
				}
			}
			return call, nil
		case "true", "false":
			return at(t.pos, &Boolean{Value: t.text == "true"}), nil
		case "null":
			return at(t.pos, &Null{}), nil
		case "none":
			return at(t.pos, &None{}), nil
		case "unit":
			return at(t.pos, &Unit{}), nil
		case "map":
			return p.mapExpr(t.pos)
		case "function":
			return p.function(t.pos)
		case "not":
			e, err := p.expr(8)
			return at(t.pos, &Unary{Op: lang.OpNot, Operand: e}), err
		case "_":
			return nil, syntax(t.pos, "blank requires a complete argument slot")
		case "and", "or":
			return nil, syntax(t.pos, "expected expression")
		default:
			saved := p.i - 1
			p.i = saved
			if typ, err := p.typ(0); err == nil && p.is("(") && typeCallSyntax(typ) {
				return typ, nil
			}
			p.i = saved + 1
			return at(t.pos, &Field{Base: at(t.pos, &Ref{}), Name: t.text}), nil
		}
	case tSymbol:
		switch t.text {
		case "$":
			name := ""
			if p.tok().kind == tIdent && t.end == p.tok().start {
				name = p.tok().text
				p.i++
			}
			return at(t.pos, &Ref{Name: name}), nil
		case "-":
			if p.tok().kind == tNumber && t.end == p.tok().start {
				n := p.tok()
				p.i++
				return numberExpr("-"+n.text, t.pos), nil
			}
			e, err := p.expr(8)
			return at(t.pos, &Unary{Op: lang.OpSub, Operand: e}), err
		case "(":
			if operator := sourceOperator(p.tok().text); lang.StrictOperator(operator) && p.tokens[p.i+1].text == ")" {
				op := p.tok()
				p.i += 2
				return at(op.pos, &OperatorRef{Op: operator}), nil
			}
			if p.take(")") {
				return at(t.pos, &Unit{}), nil
			}
			e, err := p.block(t.pos)
			if err != nil {
				return nil, err
			}
			if p.take(",") {
				items := []Expr{e}
				for !p.take(")") {
					item, err := p.expr(0)
					if err != nil {
						return nil, err
					}
					items = append(items, item)
					if p.take(")") {
						break
					}
					if err := p.expect(","); err != nil {
						return nil, err
					}
				}
				return at(t.pos, &TupleExpr{Items: items}), nil
			}
			return e, p.expect(")")
		case "[":
			es, err := p.exprList("]")
			return at(t.pos, &ArrayExpr{Items: es}), err
		case "{":
			return p.record(t.pos)
		}
	}
	return nil, syntax(t.pos, "expected expression, got %q", t.text)
}

// A bare type is unambiguous in a pipeline target position. Calls keep their
// ordinary expression grammar, including calls through contextual fields.
func (p *parser) pipelineTarget(min int) (Expr, error) {
	saved := p.i
	tryType := p.is("{") || p.is("(")
	if p.tok().kind == tIdent && p.tokens[p.i+1].text != "(" {
		switch p.tok().text {
		case "true", "false", "null", "none", "unit", "function", "map", "not", "and", "or", "Ic":
		default:
			tryType = true
		}
	}
	if tryType {
		if typ, err := p.typ(0); err == nil {
			switch p.tok().text {
			case "", "~>", ")", "]", "}", ",", ";":
				return typ, nil
			}
		}
		p.i = saved
	}
	return p.expr(min)
}

func (p *parser) suffix(base Expr) (Expr, error) {
	for {
		t := p.tok()
		switch {
		case p.take("."):
			if p.take("(") {
				body, err := p.expr(0)
				if err != nil {
					return nil, err
				}
				if err := p.expect(")"); err != nil {
					return nil, err
				}
				base = at(t.pos, &Projection{Base: base, Body: body})
			} else if p.take("{") {
				body, err := p.record(t.pos)
				if err != nil {
					return nil, err
				}
				base = at(t.pos, &Projection{Base: base, Body: body})
			} else {
				name, err := p.label()
				if err != nil {
					return nil, err
				}
				base = at(t.pos, &Field{Base: base, Name: name})
			}
		case p.take("["):
			pred, err := p.expr(0)
			if err != nil {
				return nil, err
			}
			if err := p.expect("]"); err != nil {
				return nil, err
			}
			base = at(t.pos, &Filter{Base: base, Predicate: pred})
		case p.take("("):
			args, err := p.exprList(")")
			if err != nil {
				return nil, err
			}
			base = at(t.pos, &Call{Callee: base, Args: args})
		default:
			return base, nil
		}
	}
}

func (p *parser) exprList(end string) ([]Expr, error) {
	out := make([]Expr, 0)
	if p.take(end) {
		return out, nil
	}
	for {
		var e Expr
		if end == ")" && p.is("_") && (p.tokens[p.i+1].text == "," || p.tokens[p.i+1].text == ")") {
			e = at(p.tok().pos, &Blank{})
			p.i++
		} else {
			var err error
			e, err = p.expr(0)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, e)
		if p.take(end) {
			return out, nil
		}
		if err := p.expect(","); err != nil {
			return nil, err
		}
	}
}

func unquote(s string) string {
	var out string
	_ = json.Unmarshal([]byte(s), &out) // The lexer has already validated it.
	return out
}

func (p *parser) label() (string, error) {
	t := p.tok()
	if t.kind == tIdent {
		p.i++
		return t.text, nil
	}
	if t.kind == tString {
		p.i++
		return unquote(t.text), nil
	}
	return "", syntax(t.pos, "expected field name")
}

func (p *parser) record(pos string) (Expr, error) {
	out := at(pos, &RecordExpr{Fields: make(map[string]Expr)})
	if p.take("}") {
		return out, nil
	}
	for {
		loc := p.tok().pos
		name, err := p.label()
		if err != nil {
			return nil, err
		}
		if _, exists := out.Fields[name]; exists {
			return nil, syntax(loc, "duplicate Record field %q", name)
		}
		if err := p.expect(":"); err != nil {
			return nil, err
		}
		e, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		out.Fields[name] = e
		if p.take("}") {
			return out, nil
		}
		if err := p.expect(","); err != nil {
			return nil, err
		}
	}
}

func (p *parser) mapExpr(pos string) (Expr, error) {
	if err := p.expect("{"); err != nil {
		return nil, err
	}
	out := at(pos, &MapExpr{Entries: make([]Pair[Expr], 0)})
	if p.take("}") {
		return out, nil
	}
	for {
		key, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect("=>"); err != nil {
			return nil, err
		}
		value, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, Pair[Expr]{key, value})
		if p.take("}") {
			return out, nil
		}
		if err := p.expect(","); err != nil {
			return nil, err
		}
	}
}

func (p *parser) parameter() (Parameter, error) {
	dollar := p.tok()
	if err := p.expect("$"); err != nil {
		return Parameter{}, err
	}
	t := p.tok()
	if t.kind != tIdent || dollar.end != t.start {
		return Parameter{}, syntax(t.pos, "expected declaration name")
	}
	p.i++
	param := Parameter{Name: t.text}
	if p.take(":") {
		typ, err := p.typ(0)
		if err != nil {
			return Parameter{}, err
		}
		param.Type = typ
	}
	return param, nil
}

func (p *parser) function(pos string) (Expr, error) {
	if err := p.expect("("); err != nil {
		return nil, err
	}
	out := at(pos, &Function{Params: make([]Parameter, 0)})
	if !p.take(")") {
		for {
			param, err := p.parameter()
			if err != nil {
				return nil, err
			}
			out.Params = append(out.Params, param)
			if p.take(")") {
				break
			}
			if err := p.expect(","); err != nil {
				return nil, err
			}
		}
	}
	if err := p.expect("{"); err != nil {
		return nil, err
	}
	body, err := p.block(p.tok().pos)
	if err != nil {
		return nil, err
	}
	if err := p.expect("}"); err != nil {
		return nil, err
	}
	out.Body = body
	return out, nil
}

func (p *parser) block(pos string) (Expr, error) {
	bindings := make([]Binding, 0)
	for p.is("$") {
		saved := p.i
		decl, err := p.parameter()
		if err != nil || !p.take(":=") {
			p.i = saved
			break
		}
		value, err := p.expr(0)
		if err != nil {
			return nil, err
		}
		bindings = append(bindings, Binding{Parameter: decl, Value: value})
		if err := p.expect(";"); err != nil {
			return nil, err
		}
	}
	result, err := p.expr(0)
	if err != nil {
		return nil, err
	}
	if len(bindings) == 0 {
		return result, nil
	}
	return at(pos, &Block{Bindings: bindings, Result: result}), nil
}

func (p *parser) typ(min int) (TypeExpr, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, syntax(p.tok().pos, "type nesting exceeds %d", maxDepth)
	}
	left, err := p.typeAtom()
	if err != nil {
		return nil, err
	}
	lastOp := ""
	for {
		prec := 0
		if p.is("|") {
			prec = 1
		} else if p.is("&") {
			prec = 2
		}
		if prec == 0 || prec < min {
			return left, nil
		}
		op, pos := p.tok().text, p.tok().pos
		p.i++
		right, err := p.typ(prec + 1)
		if err != nil {
			return nil, err
		}
		if op == "|" {
			if lastOp == op {
				left.(*UnionType).Members = append(left.(*UnionType).Members, right)
			} else {
				left = typeAt(pos, &UnionType{Members: []TypeExpr{left, right}})
			}
		} else {
			if lastOp == op {
				left.(*IntersectionType).Members = append(left.(*IntersectionType).Members, right)
			} else {
				left = typeAt(pos, &IntersectionType{Members: []TypeExpr{left, right}})
			}
		}
		lastOp = op
	}
}

func (p *parser) typeAtom() (TypeExpr, error) {
	start := p.tok()
	if p.take("(") {
		t, err := p.typ(0)
		if err != nil {
			return nil, err
		}
		if p.is(",") {
			args := []TypeExpr{t}
			for p.take(",") {
				arg, err := p.typ(0)
				if err != nil {
					return nil, err
				}
				args = append(args, arg)
			}
			t = typeAt(start.pos, &TypeApply{Name: "Tuple", Args: args})
		}
		return t, p.expect(")")
	}
	if p.take("{") {
		fields := make(map[string]TypeExpr)
		if p.take("}") {
			return typeAt(start.pos, &RecordType{Fields: fields}), nil
		}
		for {
			loc := p.tok().pos
			name, err := p.label()
			if err != nil {
				return nil, err
			}
			if _, exists := fields[name]; exists {
				return nil, syntax(loc, "duplicate type field %q", name)
			}
			if err := p.expect(":"); err != nil {
				return nil, err
			}
			t, err := p.typ(0)
			if err != nil {
				return nil, err
			}
			fields[name] = t
			if p.take("}") {
				return typeAt(start.pos, &RecordType{Fields: fields}), nil
			}
			if err := p.expect(","); err != nil {
				return nil, err
			}
		}
	}
	if start.kind != tIdent {
		return nil, syntax(start.pos, "expected type name")
	}
	p.i++
	name := start.text
	for p.take(".") {
		if p.tok().kind != tIdent {
			return nil, syntax(p.tok().pos, "expected qualified type name")
		}
		name += "." + p.tok().text
		p.i++
	}
	if !p.take("<") {
		return typeAt(start.pos, &TypeName{Name: name}), nil
	}
	args := make([]TypeExpr, 0)
	for {
		t, err := p.typ(0)
		if err != nil {
			return nil, err
		}
		args = append(args, t)
		if p.take(">") {
			break
		}
		if err := p.expect(","); err != nil {
			return nil, err
		}
	}
	if name == "Function" {
		name = "->"
	}
	if err := typeArity(name, len(args), len(args) != 1, start.pos); err != nil {
		return nil, err
	}
	return typeAt(start.pos, &TypeApply{Name: name, Args: args}), nil
}

// Package ast implements Jel's public syntax tree, text and JSON readers, and
// canonical writers. Syntax is independent of name resolution and type checking.
//
// DecodeJSON implements the version 0.1 JSON AST grammar in jel-ast.md. Numbers
// retain their decimal spelling and precision. Parse and Format cover the text
// syntax described by the drafts; Format reports forms without a text spelling.
//
// Tree.Compile implements the small, schema-driven execution model described in
// jel-ast-go.md. Its supported forms are documented on Compile. A Tree owns
// syntax, a Program owns a separately bound and checked copy, and each evaluation
// owns its bindings. Callers must not mutate a tree during a read or compilation.
package ast

import (
	"fmt"
	"strings"
	"unicode"
)

// Expr is a Jel expression. Its concrete node type describes syntax, not its
// inferred Jel type. Only this package can define expression implementations.
type Expr interface {
	Origin() string
	info() *Info
}

// Info contains annotations that are excluded from the JSON syntax tree.
// Its zero value is suitable for programmatically constructed nodes.
type Info struct {
	origin string
	typ    *Type
}

func (i *Info) Origin() string { return i.origin }
func (i *Info) info() *Info    { return i }

func at[N Expr](origin string, n N) N {
	n.info().origin = origin
	return n
}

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

type Integer struct {
	Info
	N int64
}

// Number is a JSON decimal number that is not represented by Integer. Text is
// kept verbatim, including exponent and scale; no float64 conversion is made.
type Number struct {
	Info
	Text string
}

type String struct {
	Info
	Text string
}

type Boolean struct {
	Info
	Value bool
}

type Null struct{ Info }
type None struct{ Info }
type Unit struct{ Info }

// Ref with an empty Name denotes the current context, $.
type Ref struct {
	Info
	Name string
	sym  *symbol
}

type Field struct {
	Info
	Base Expr
	Name string
	many bool
}

type Filter struct {
	Info
	Base, Predicate Expr
	item            *symbol
}

type Projection struct {
	Info
	Base, Body Expr
	item       *symbol
}

type Unary struct {
	Info
	Op      string
	Operand Expr
}

// Binary is eager. Logical is separate to preserve short-circuit semantics.
type Binary struct {
	Info
	Pair[Expr]
	Op   string
	impl binaryFunc
}

type Logical struct {
	Info
	Pair[Expr]
	Op string // @and or @or
}

type ArrayExpr struct {
	Info
	Items []Expr
}

// RecordExpr member order is not semantically significant.
type RecordExpr struct {
	Info
	Fields map[string]Expr
}

// MapExpr retains entry construction order, without promising traversal order
// for the resulting value. Key equality is a runtime concern.
type MapExpr struct {
	Info
	Entries []Pair[Expr]
}

type Call struct {
	Info
	Callee Expr
	Args   []Expr
}

type Pipeline struct {
	Info
	Input  Expr
	Stages []*Call
}

// Parameter is also the declaration syntax used by a block binding.
type Parameter struct {
	Name string
	Type TypeExpr // nil means unannotated
}

type Function struct {
	Info
	Params []Parameter
	Body   Expr
}

type Binding struct {
	Parameter
	Value Expr
}

type Block struct {
	Info
	Bindings []Binding
	Result   Expr
}

type Ascription struct {
	Info
	Expr Expr
	Type TypeExpr
}

type TypeValue struct {
	Info
	Type TypeExpr
}

// TypeExpr is syntax in a type position. Type names are resolved separately.
type TypeExpr interface{ typeExpr() }

type TypeName struct{ Name string }
type TypeApply struct {
	Name string
	Args []TypeExpr
}
type RecordType struct{ Fields map[string]TypeExpr }
type UnionType struct{ Members []TypeExpr }
type IntersectionType struct{ Members []TypeExpr }

func (*TypeName) typeExpr()         {}
func (*TypeApply) typeExpr()        {}
func (*RecordType) typeExpr()       {}
func (*UnionType) typeExpr()        {}
func (*IntersectionType) typeExpr() {}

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

// SyntaxError identifies a source line/column or a JSON Pointer fragment.
type SyntaxError struct {
	Origin  string
	Message string
}

func (e *SyntaxError) Error() string {
	if e.Origin == "" {
		return e.Message
	}
	return e.Origin + ": " + e.Message
}

func syntax(pos, format string, args ...any) error {
	return &SyntaxError{Origin: pos, Message: fmt.Sprintf(format, args...)}
}

func ident(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !(i > 0 && unicode.IsDigit(r)) {
			return false
		}
	}
	return s != ""
}

func typeName(s string) bool {
	for _, part := range strings.Split(s, ".") {
		if !ident(part) {
			return false
		}
	}
	return true
}

// Reserved reports whether a single-key expression object requires dispatch
// as an operation, or escaping as @record when it represents a Record.
func Reserved(key string) bool {
	if strings.HasPrefix(key, "$") || strings.HasPrefix(key, "@") {
		return true
	}
	if key == "" {
		return false
	}
	for _, r := range key {
		if !strings.ContainsRune("!%&()*+-./:;<=>?[]^{|}~", r) {
			return false
		}
	}
	return true
}

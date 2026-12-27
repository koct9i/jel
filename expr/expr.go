// Package expr implements Jel's public syntax tree, text and JSON readers, and
// canonical writers. Syntax is independent of name resolution and type checking.
//
// DecodeJSON implements the JSON AST with operator references and blanks. Numbers
// retain their decimal spelling and precision. Parse and Format cover the text
// syntax described by the drafts; Format reports forms without a text spelling.
//
// Tree.Compile implements the small, schema-driven execution model described in
// jel-ast-go.md. Its supported forms are documented on Compile. A Tree owns
// syntax, a Program owns a separately bound and checked copy, and each evaluation
// owns its bindings. Callers must not mutate a tree during a read or compilation.
package expr

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

// Expr is a Jel expression. Its concrete node type describes syntax, not its
// inferred Jel type. Only this package can define expression implementations.
type Expr interface {
	Origin() string
	// Original links a compiled occurrence to its input syntax, when available.
	Original() Expr
	// Metrics estimates the total cost of this executable subtree.
	Metrics() exec.Metrics
	// Kernel returns an inspection copy for a bound operation, otherwise nil.
	Kernel() *exec.Kernel
	info() *Info
	setOrigin(string)
	// Type returns the current runtime type of the expression.
	Type() Type
	setType(Type)
}

// Info contains annotations that are excluded from the JSON syntax tree.
// Its zero value has no type annotation.
type Info struct {
	origin   string
	typ      Type
	original Expr
	metrics  exec.Metrics
	kernel   *exec.Kernel
}

func (i *Info) info() *Info             { return i }
func (i *Info) Original() Expr          { return i.original }
func (i *Info) Metrics() exec.Metrics   { return i.metrics }
func (i *Info) Kernel() *exec.Kernel    { return i.kernel.Clone() }
func (i *Info) Origin() string          { return i.origin }
func (i *Info) setOrigin(origin string) { i.origin = origin }
func (i *Info) Type() Type              { return i.typ }
func (i *Info) setType(t Type)          { i.typ = t }

func at[N Expr](origin string, n N) N {
	n.setOrigin(origin)
	n.setType(types.UnresolvedType)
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

// Number preserves the original JSON spelling, including exponent and scale.
// Compilation stores the rounded Float on the program's private copy.
type Number struct {
	Info
	Text  string
	value float64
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
	Op string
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

// OperatorRef names a strict binary operation independently of its operands.
type OperatorRef struct {
	Info
	Op string
}

// Blank is only legal as a complete Call argument.
type Blank struct{ Info }

func strictOperator(op string) bool { return precedence(op) >= 5 }

type Call struct {
	Info
	guard  *callGuard
	Callee Expr
	Args   []Expr
	views  []*exec.Kernel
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
	symbols []*symbol
	Params  []Parameter
	Body    Expr
}

type Binding struct {
	Parameter
	Value Expr
}

type Block struct {
	Info
	symbols  []*symbol
	views    []*exec.Kernel
	Bindings []Binding
	Result   Expr
}

type Ascription struct {
	Info
	Expr     Expr
	TypeExpr TypeExpr
	view     *exec.Kernel
}

// TypeExpr is an expression whose value is a runtime type descriptor.
// Type reports types.TypeType. Resolved reports the descriptor denoted by
// the syntax, or types.UnresolvedType until resolution.
type TypeExpr interface {
	Expr
	Resolved() Type
	setResolved(Type)
}

type typeInfo struct {
	Info
	resolved Type
}

func (i *typeInfo) Resolved() Type {
	if i.resolved == nil {
		return types.UnresolvedType
	}
	return i.resolved
}
func (i *typeInfo) setResolved(t Type) { i.resolved = t }

func typeAt[N TypeExpr](origin string, n N) N {
	n.setOrigin(origin)
	n.setType(types.TypeType)
	n.setResolved(types.UnresolvedType)
	return n
}

type TypeName struct {
	typeInfo
	Name string
}
type TypeApply struct {
	typeInfo
	Name string
	Args []TypeExpr
}
type RecordType struct {
	typeInfo
	Fields map[string]TypeExpr
}
type UnionType struct {
	typeInfo
	Members []TypeExpr
}
type IntersectionType struct {
	typeInfo
	Members []TypeExpr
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

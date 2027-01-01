package expr

import "github.com/koct9i/jel/lang"

type Integer struct {
	Info
	N int64
}

// Number preserves the original JSON spelling, including exponent and scale.
// Compilation resolves its runtime representation separately.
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

type ArrayExpr struct {
	Info
	Items []Expr
}

// TupleExpr is a nonempty ordered product, distinct from an Array.
type TupleExpr struct {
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

// Ref with an empty Name denotes the current context, $.
type Ref struct {
	Info
	Name string
	// Builtin denotes a bare name and bypasses lexical and context bindings.
	Builtin bool
}

type Unary struct {
	Info
	Op      lang.Op
	Operand Expr
}

// Binary is eager. Logical is separate to preserve short-circuit semantics.
type Binary struct {
	Info
	Pair[Expr]
	Op lang.Op
}

type Logical struct {
	Info
	Pair[Expr]
	Op lang.Op // @and or @or
}

type Field struct {
	Info
	Base Expr
	Name string
}

type Filter struct {
	Info
	Base, Predicate Expr
}

type Projection struct {
	Info
	Base, Body Expr
}

// Parameter is also the declaration syntax used by a block binding.
type Parameter struct {
	Name    string
	Type    TypeExpr // nil means unannotated
	Context bool     // also bind the current context, $
}

// Guard checks raw bindings without reading stored scalars, then evaluates
// exactly one branch. A native capture is an Int or a partial with one Int capture.
type Guard struct {
	Info
	Checks     []*Ref
	Then, Else Expr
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

// OperatorRef names a strict binary operation independently of its operands.
type OperatorRef struct {
	Info
	Op lang.Op
}

// Blank is only legal as a complete Call argument.
type Blank struct{ Info }

type Call struct {
	Info
	Callee Expr
	Args   []Expr
}

// IntrinsicCall invokes a named builtin kernel. Name is the literal first Ic
// operand. An optional second type value selects the result; only Args are
// passed to the kernel, matched by their static types.
type IntrinsicCall struct {
	Info
	Name   string
	Result TypeExpr
	Args   []Expr
}

type Pipeline struct {
	Info
	Input  Expr
	Stages []Expr // calls, intrinsic names, or type values
}

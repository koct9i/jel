package expr

import "github.com/koct9i/jel/lang"

type Int struct {
	Info
	N int64
}

// Number preserves the original JSON spelling, including exponent and scale.
// Compilation resolves its runtime representation separately.
type Number struct {
	Info
	Text string
}

type Str struct {
	Info
	Text string
}

type Bool struct {
	Info
	Value bool
}

type Null struct{ Info }
type None struct{ Info }

type ListExpr struct {
	Info
	Items []Expr
}

// TupleExpr is an ordered product, distinct from a List. It may be empty.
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
	Op lang.Op // and or or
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

// Guard applies a named Bool predicate to raw bindings without reading stored
// scalars, then evaluates exactly one branch. The predicate owns its semantics.
type Guard struct {
	Info
	Predicate  string
	Checks     []*Ref
	Then, Else Expr
}

type Func struct {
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

// Call applies Callee to Args. A compile-time Str selects an intrinsic;
// a Type value performs a checked cast (or reflection for type); other callable
// values use ordinary application. Intrinsic Args may begin with a result type
// selector, which is used for matching and is not passed to the kernel.
type Call struct {
	Info
	Callee Expr
	Args   []Expr
}

// Intrinsic returns the operands of a literal-name intrinsic application.
// The optional leading type expression selects the result; args contains only
// the values passed to the kernel. Other callees return ok == false.
func (n *Call) Intrinsic() (name string, result TypeExpr, args []Expr, ok bool) {
	callee, ok := n.Callee.(*Str)
	if !ok || callee == nil {
		return "", nil, nil, false
	}
	args = n.Args
	if len(args) > 0 {
		if typ, typed := args[0].(TypeExpr); typed {
			result, args = typ, args[1:]
		}
	}
	return callee.Text, result, args, true
}

type Pipeline struct {
	Info
	Input  Expr
	Stages []Expr // calls, intrinsic names, or type values
}

// Package expr implements Jel's public syntax tree, text and JSON readers, and
// canonical writers. Syntax is independent of name resolution and type checking.
//
// DecodeJSON implements the JSON AST with operator references and blanks. Numbers
// retain their decimal spelling and precision. Parse and Format cover the text
// syntax described by the drafts; Format reports forms without a text spelling.
//
// The plan package binds, checks and compiles these structures. Callers must
// not mutate a tree while another layer reads or compiles it.
package expr

import (
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Expr is a Jel expression. Its concrete node type describes syntax, not its
// inferred Jel type. Only this package can define expression implementations.
type Expr interface {
	lang.Expr
	// Original links a compiled occurrence to its input syntax, when available.
	Original() Expr
	exprNode()
	SetOrigin(string)
	SetType(Type)
	SetOriginal(Expr)
	SetCode(*lang.Code)
	SetMetrics(lang.Metrics)
}

// Info contains annotations that are excluded from the JSON syntax tree.
// Setters update a tree owned by the caller. Supplied code and runtime types
// must remain immutable. Its zero value has no type annotation.
type Info struct {
	origin   string
	typ      Type
	original Expr
	metrics  lang.Metrics
	code     *lang.Code
}

func (*Info) exprNode()                         {}
func (i *Info) Original() Expr                  { return i.original }
func (i *Info) Metrics() lang.Metrics           { return i.metrics }
func (i *Info) Code() *lang.Code                { return i.code.Clone() }
func (i *Info) Origin() string                  { return i.origin }
func (i *Info) SetOrigin(origin string)         { i.origin = origin }
func (i *Info) Type() Type                      { return i.typ }
func (i *Info) SetType(t Type)                  { i.typ = t }
func (i *Info) SetOriginal(original Expr)       { i.original = original }
func (i *Info) SetCode(code *lang.Code)         { i.code = code }
func (i *Info) SetMetrics(metrics lang.Metrics) { i.metrics = metrics }

func at[N Expr](origin string, n N) N {
	n.SetOrigin(origin)
	n.SetType(types.UnresolvedType)
	return n
}

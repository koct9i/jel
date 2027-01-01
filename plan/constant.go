package plan

import (
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// constantValue recognizes immutable literals and lexical constants. It never
// evaluates applications or constructors.
func (c *compilation) constantValue(e expr.Expr) (any, bool) {
	if expanded := c.state(e).expanded; expanded != nil {
		return c.constantValue(expanded)
	}
	switch n := e.(type) {
	case *expr.Int:
		return n.N, true
	case *expr.Number:
		return c.state(n).number, true
	case *expr.Str:
		return n.Text, true
	case *expr.Bool:
		return n.Value, true
	case *expr.Null:
		return nil, true
	case *expr.None:
		return types.NoneValue{}, true
	case *expr.OperatorRef:
		return lang.OperatorValue{Op: n.Op}, true
	case expr.TypeExpr:
		return n.Resolved(), true
	case *expr.Ref:
		if sym := c.state(n).sym; sym != nil && sym.constant {
			return sym.value, true
		}
	case *expr.Ascription:
		if c.state(n).view == nil {
			return c.constantValue(n.Expr)
		}
	}
	return nil, false
}

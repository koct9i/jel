package plan

import "github.com/koct9i/jel/expr"

// constantValue recognizes immutable String and Type values used by type calls
// and intrinsic selection. It never evaluates applications or constructors.
func (c *compilation) constantValue(e expr.Expr) (any, bool) {
	if expanded := c.state(e).expanded; expanded != nil {
		return c.constantValue(expanded)
	}
	switch n := e.(type) {
	case *expr.String:
		return n.Text, true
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

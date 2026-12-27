package expr

import (
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestExprType(t *testing.T) {
	var e Expr = at("1:1", &Integer{N: 1})
	var shared lang.Expr = e
	if shared.Origin() != "1:1" || shared.Type() != types.UnresolvedType {
		t.Fatalf("initial type = %v", e.Type())
	}
	for _, typ := range []Type{types.IntType, types.Nominal("ID", types.IntType), types.InvalidType} {
		e.SetType(typ)
		if e.Type() != typ || shared.Type() != typ {
			t.Fatalf("got %v, want the supplied descriptor %v", e.Type(), typ)
		}
	}
}

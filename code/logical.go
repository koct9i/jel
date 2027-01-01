package code

import (
	"fmt"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/scalar"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// A logical executor accepts a value or a func() (any, error) as its right
// operand. Only read that operand when the left side is inconclusive.
func lookupLogical(op lang.Op, left, right types.Type) (lang.FuncValue, error) {
	if !left.Equal(types.BoolType) || !right.Equal(types.BoolType) {
		return lang.FuncValue{}, fmt.Errorf("%s requires bool operands, got %s and %s", operatorLabel(op), left, right)
	}
	stop := op == lang.OpOr
	return callimpl.New(types.Signature([]types.Type{left, right}, types.BoolType), func(run *lang.Run, args []any) (any, error) {
		return scalar.Logical(run.Context, args[0], args[1], stop)
	}), nil
}

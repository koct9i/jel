package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// A logical executor accepts a value or a func() (any, error) as its right
// operand. Only read that operand when the left side is inconclusive.
func lookupLogical(op Op, left, right types.Type) (*Executor, error) {
	if !left.Equal(types.BoolType) || !right.Equal(types.BoolType) {
		return nil, fmt.Errorf("%s requires bool operands, got %s and %s", operatorLabel(op), left, right)
	}
	stop := op == lang.OpOr
	return &Executor{result: types.BoolType, arity: 2, run: func(ctx context.Context, args []any) (any, error) {
		b, err := readBool(ctx, args[0])
		if err != nil || b == stop {
			return b, err
		}
		right := args[1]
		if eval, ok := right.(func() (any, error)); ok && eval != nil {
			right, err = eval()
			if err != nil {
				return nil, err
			}
		}
		return readBool(ctx, right)
	}}, nil
}

func readBool(ctx context.Context, v any) (bool, error) {
	x, err := Read(ctx, v)
	if err != nil {
		return false, err
	}
	b, ok := x.(bool)
	if !ok {
		return false, fmt.Errorf("expected bool, got %T", x)
	}
	return b, nil
}

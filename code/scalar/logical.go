package scalar

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/lang"
)

// Logical reads the deferred right operand only when the left is inconclusive.
func Logical(ctx context.Context, left, right any, stop bool) (any, error) {
	b, err := readBool(ctx, left)
	if err != nil {
		return nil, err
	}
	if b == stop {
		return b, nil
	}
	if eval, ok := right.(func() (any, error)); ok && eval != nil {
		right, err = eval()
		if err != nil {
			return nil, err
		}
	}
	b, err = readBool(ctx, right)
	if err != nil {
		return nil, err
	}
	return b, nil
}
func readBool(ctx context.Context, v any) (bool, error) {
	x, err := lang.Read(ctx, v)
	if err != nil {
		return false, err
	}
	b, ok := x.(bool)
	if !ok {
		return false, fmt.Errorf("expected bool, got %T", x)
	}
	return b, nil
}

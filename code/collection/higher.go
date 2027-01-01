package collection

import (
	"fmt"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// MapEach invokes a checked callback for each list element.
func MapEach(result types.Type, invoke callimpl.Invoke) lang.CallFunc {
	return func(run *lang.Run, _ any, args []any) (any, error) {
		return MapList(run.Context, args[0], result, func(x any) (any, error) {
			return invoke(run, args[1], x)
		})
	}
}

// MapRight reuses a right partial's capture across the list traversal.
func MapRight(result types.Type, invoke, direct callimpl.Invoke) lang.CallFunc {
	return func(run *lang.Run, _ any, args []any) (any, error) {
		partial, ok := args[1].(lang.PartialValue)
		if !ok || len(partial.Captures) != 1 {
			return nil, fmt.Errorf("expected a right partial")
		}
		right := partial.Captures[0]
		return MapList(run.Context, args[0], result, func(x any) (any, error) {
			if direct == nil {
				return invoke(run, partial, x)
			}
			return direct(run, partial.Target, x, right)
		})
	}
}

// Reduce folds a list with its checked binary callback, preserving read order.
func Reduce(invoke callimpl.Invoke) lang.CallFunc {
	return func(run *lang.Run, _ any, args []any) (any, error) {
		next, stop := ListReader(run.Context, args[0])
		defer stop()
		var acc any
		for i := 0; ; i++ {
			if err := run.Context.Err(); err != nil {
				return nil, err
			}
			item, err, ok := next()
			if err != nil {
				return nil, err
			}
			if !ok {
				if i == 0 {
					return nil, fmt.Errorf("cannot reduce an empty list without an initial value")
				}
				return acc, nil
			}
			x, err := lang.Read(run.Context, item)
			if err != nil {
				return nil, err
			}
			if i == 0 {
				acc = x
				continue
			}
			acc, err = invoke(run, args[1], acc, x)
			if err != nil {
				return nil, fmt.Errorf("list index %d: %w", i, err)
			}
		}
	}
}

// ApplyMap passes a map and key to the checked lookup implementation.
func ApplyMap(invoke callimpl.Invoke) lang.CallFunc {
	return func(run *lang.Run, _ any, args []any) (any, error) {
		return invoke(run, args[0], args[1])
	}
}

// Require returns a present map entry or reports the missing key.
func Require(invoke callimpl.Invoke) lang.CallFunc {
	return func(run *lang.Run, _ any, args []any) (any, error) {
		option, err := invoke(run, args[0], args[1])
		if err != nil {
			return nil, err
		}
		value, present := option.(interface{ OptionValue() (any, bool) }).OptionValue()
		if !present {
			return nil, fmt.Errorf("missing map key %v", args[1])
		}
		return value, nil
	}
}

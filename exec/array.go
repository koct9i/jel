package exec

import (
	"context"
	"fmt"
	"iter"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/types"
)

// Array operators lift one layer only.
func arrayOperand(t types.Type) (types.Type, bool) {
	if t.Kind() == types.KindArray {
		return t.Element(), true
	}
	return t, false
}

func mapArray(ctx context.Context, src any, result types.Type, apply func(any) (any, error)) (any, error) {
	i := 0
	return transform(ctx, src, result, func(item any) (any, bool, error) {
		v, err := Read(ctx, item)
		if err == nil {
			v, err = apply(v)
		}
		if err != nil {
			return nil, false, fmt.Errorf("Array index %d: %w", i, err)
		}
		i++
		return v, true, nil
	})
}

func zipArrays(ctx context.Context, left, right any, result types.Type, fn func(any, any) (any, error)) (any, error) {
	// Check known lengths before invoking any generators.
	l, err := arrayLen(ctx, left)
	if err != nil {
		return nil, err
	}
	r, err := arrayLen(ctx, right)
	if err != nil {
		return nil, err
	}
	if l >= 0 && r >= 0 && l != r {
		return nil, fmt.Errorf("array lengths differ (%d and %d)", l, r)
	}

	// Traverse a stored operand as the primary source so mixed operations
	// retain their result schema. Keep the original argument order.
	apply := fn
	_, plainLeft := types.AsArray(left)
	_, plainRight := types.AsArray(right)
	if plainLeft && !plainRight {
		left, right = right, left
		apply = func(a, b any) (any, error) { return fn(b, a) }
	}
	next, stop := arrayReader(ctx, right)
	defer stop()
	mismatch := fmt.Errorf("array lengths differ")
	out, err := mapArray(ctx, left, result, func(a any) (any, error) {
		b, err, ok := next()
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, mismatch
		}
		b, err = Read(ctx, b)
		if err != nil {
			return nil, err
		}
		return apply(a, b)
	})
	if err != nil {
		return nil, err
	}
	if _, err, ok := next(); err != nil {
		return nil, err
	} else if ok {
		return nil, mismatch
	}
	return out, nil
}

// A traversal-only source has unknown length until both iterators finish.
func arrayLen(ctx context.Context, v any) (int, error) {
	if items, ok := types.AsArray(v); ok {
		return len(items), nil
	}
	if sized, ok := v.(store.Sized); ok {
		return sized.Len(ctx)
	}
	return -1, nil
}

// Pull one element at a time so a failed operation stops both generators.
func arrayReader(ctx context.Context, src any) (next func() (any, error, bool), stop func()) {
	if items, ok := types.AsArray(src); ok {
		return func() (any, error, bool) {
			if len(items) == 0 {
				return nil, nil, false
			}
			v := items[0]
			items = items[1:]
			return v, nil, true
		}, func() {}
	}
	c, ok := types.AsCollection(src)
	if !ok {
		return func() (any, error, bool) {
			return nil, fmt.Errorf("expected Array, got %T", src), true
		}, func() {}
	}
	pull, stop := iter.Pull2(c.Entries(ctx))
	return func() (any, error, bool) {
		e, err, ok := pull()
		return e.Value, err, ok
	}, stop
}

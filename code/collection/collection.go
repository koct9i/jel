// Package collection implements List and Map traversal, projection and alignment kernels.
package collection

import (
	"context"
	"fmt"
	"iter"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

// List operators lift one layer only.
func ListOperand(t types.Type) (types.Type, bool) {
	if t.Kind() == types.KindList {
		return t.Element(), true
	}
	return t, false
}

func MapList(ctx context.Context, src any, result types.Type, apply func(any) (any, error)) (any, error) {
	i := 0
	return Transform(ctx, src, result, func(item any) (any, bool, error) {
		v, err := lang.Read(ctx, item)
		if err == nil {
			v, err = apply(v)
		}
		if err != nil {
			return nil, false, fmt.Errorf("list index %d: %w", i, err)
		}
		i++
		return v, true, nil
	})
}

func ZipLists(ctx context.Context, left, right any, result types.Type, fn func(any, any) (any, error)) (any, error) {
	// Check known lengths before invoking any generators.
	l, err := listLen(ctx, left)
	if err != nil {
		return nil, err
	}
	r, err := listLen(ctx, right)
	if err != nil {
		return nil, err
	}
	if l >= 0 && r >= 0 && l != r {
		return nil, fmt.Errorf("list lengths differ (%d and %d)", l, r)
	}

	// Traverse a stored operand as the primary source so mixed operations
	// retain their result schema. Keep the original argument order.
	apply := fn
	_, plainLeft := types.AsList(left)
	_, plainRight := types.AsList(right)
	if plainLeft && !plainRight {
		left, right = right, left
		apply = func(a, b any) (any, error) { return fn(b, a) }
	}
	next, stop := ListReader(ctx, right)
	defer stop()
	mismatch := fmt.Errorf("list lengths differ")
	out, err := MapList(ctx, left, result, func(a any) (any, error) {
		b, err, ok := next()
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, mismatch
		}
		b, err = lang.Read(ctx, b)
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
func listLen(ctx context.Context, v any) (int, error) {
	if items, ok := types.AsList(v); ok {
		return len(items), nil
	}
	if sized, ok := v.(store.Sized); ok {
		return sized.Len(ctx)
	}
	return -1, nil
}

// Pull one element at a time so a failed operation stops both generators.
func ListReader(ctx context.Context, src any) (next func() (any, error, bool), stop func()) {
	if items, ok := types.AsList(src); ok {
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
			return nil, fmt.Errorf("expected list, got %T", src), true
		}, func() {}
	}
	pull, stop := iter.Pull2(c.Entries(ctx))
	return func() (any, error, bool) {
		e, err, ok := pull()
		return e.Value, err, ok
	}, stop
}

func ProjectedType(base, item types.Type) types.Type {
	if base.Kind() == types.KindMap {
		return types.MapOf(base.Key(), item)
	}
	return types.ListOf(item)
}

// Transform consumes the source once. Plain Go slices retain the original
// host result representation. Typed collections retain their schema.
func Transform(ctx context.Context, base any, result types.Type, fn func(any) (any, bool, error)) (any, error) {
	if items, ok := types.AsList(base); ok {
		out := make(types.List, 0, len(items))
		for _, item := range items {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			v, keep, err := fn(item)
			if err != nil {
				return nil, err
			}
			if keep {
				out = append(out, v)
			}
		}
		return out, nil
	}
	src, ok := types.AsCollection(base)
	if !ok {
		return nil, fmt.Errorf("expected collection, got %T", base)
	}
	var items []any
	var entries []store.Entry[any, any]
	for entry, err := range src.Entries(ctx) {
		if err != nil {
			return nil, err
		}
		v, keep, err := fn(entry.Value)
		if err != nil {
			return nil, err
		}
		if keep {
			if result.Kind() == types.KindMap {
				entries = append(entries, store.Entry[any, any]{Key: entry.Key, Value: v})
			} else {
				items = append(items, v)
			}
		}
	}
	if result.Kind() == types.KindMap {
		return memory.NewMap(result, entries)
	}
	return memory.NewList(result, items)
}

// Check the schema even on empty inputs. Rebuilding the output with keys
// from another nominal domain could otherwise silently relabel them.
func MapView(want types.Type, v any) (types.CollectionView, error) {
	view, ok := types.AsCollection(v)
	if !ok {
		return nil, fmt.Errorf("expected %s, got %T", want, v)
	}
	if err := want.Validate(view); err != nil {
		return nil, err
	}
	return view, nil
}

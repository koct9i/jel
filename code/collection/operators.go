package collection

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

// Field returns a field reader for an already checked Record schema.
func Field(name string) func(context.Context, any) (any, error) {
	return func(ctx context.Context, v any) (any, error) {
		record, ok := types.AsRecord(v)
		if !ok {
			return nil, fmt.Errorf("expected record, got %T", v)
		}
		value, found := record[name]
		if !found {
			return nil, fmt.Errorf("missing field %q", name)
		}
		return lang.Read(ctx, value)
	}
}

// ProjectField preserves the source collection's shape while reading a field.
func ProjectField(name string, result types.Type) func(context.Context, any) (any, error) {
	get := Field(name)
	return func(ctx context.Context, src any) (any, error) {
		return Transform(ctx, src, result, func(v any) (any, bool, error) { value, err := get(ctx, v); return value, true, err })
	}
}

// Contextual applies a projection or filter callback once per source item.
func Contextual(result types.Type, filter bool) func(context.Context, any, any) (any, error) {
	return func(ctx context.Context, src, body any) (any, error) {
		eval, ok := body.(func(any) (any, error))
		if !ok || eval == nil {
			return nil, fmt.Errorf("expected item callback, got %T", body)
		}
		return Transform(ctx, src, result, func(item any) (any, bool, error) {
			value, err := eval(item)
			if err != nil {
				return nil, false, err
			}
			if !filter {
				return value, true, nil
			}
			keep, ok := value.(bool)
			if !ok {
				return nil, false, fmt.Errorf("predicate returned %T", value)
			}
			return item, keep, nil
		})
	}
}

// LiftList broadcasts a binary kernel over one positional collection layer.
func LiftList(result types.Type, left, right bool, apply func(*lang.Run, any, any) (any, error)) func(*lang.Run, any, any) (any, error) {
	return func(run *lang.Run, x, y any) (any, error) {
		switch {
		case left && right:
			return ZipLists(run.Context, x, y, result, func(a, b any) (any, error) { return apply(run, a, b) })
		case left:
			return MapList(run.Context, x, result, func(a any) (any, error) { return apply(run, a, y) })
		default:
			return MapList(run.Context, y, result, func(b any) (any, error) { return apply(run, x, b) })
		}
	}
}

// LiftMap preserves keys and validates exact support when both operands are Maps.
func LiftMap(l, r, result types.Type, left, right bool, apply func(*lang.Run, any, any) (any, error)) func(*lang.Run, any, any) (any, error) {
	return func(run *lang.Run, x, y any) (any, error) {
		switch {
		case left && right:
			a, err := MapView(l, x)
			if err != nil {
				return nil, err
			}
			b, err := MapView(r, y)
			if err != nil {
				return nil, err
			}
			return memory.ZipExact(run.Context, a, b, result, func(v, w any) (any, error) { return apply(run, v, w) })
		case left:
			src, err := MapView(l, x)
			if err != nil {
				return nil, err
			}
			return Transform(run.Context, src, result, func(item any) (any, bool, error) { v, err := apply(run, item, y); return v, true, err })
		default:
			src, err := MapView(r, y)
			if err != nil {
				return nil, err
			}
			return Transform(run.Context, src, result, func(item any) (any, bool, error) { v, err := apply(run, x, item); return v, true, err })
		}
	}
}

// Lookup binds optional Map application to a checked key schema.
func Lookup(schema types.Type) lang.CallFunc {
	return func(run *lang.Run, callee any, args []any) (any, error) {
		view, err := MapView(schema, callee)
		if err != nil {
			return nil, err
		}
		src, ok := view.(store.Lookup[any, any])
		if !ok {
			return nil, fmt.Errorf("%s does not support lookup", schema)
		}
		return src.Lookup(run.Context, args[0])
	}
}

// ZipWith aligns two Maps before invoking the checked callback for each pair.
func ZipWith(left, right, result types.Type, invoke func(*lang.Run, any, ...any) (any, error)) lang.CallFunc {
	return func(run *lang.Run, _ any, values []any) (any, error) {
		if values[2] != "exact" {
			return nil, fmt.Errorf("only exact alignment is supported")
		}
		x, err := MapView(left, values[0])
		if err != nil {
			return nil, err
		}
		y, err := MapView(right, values[1])
		if err != nil {
			return nil, err
		}
		return memory.ZipExact(run.Context, x, y, result, func(l, r any) (any, error) { return invoke(run, values[3], l, r) })
	}
}

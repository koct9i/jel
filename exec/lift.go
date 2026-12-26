package exec

import (
	"fmt"

	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

// Resolve exactly one collection layer. A complete native or rule match can
// still treat a structured value as one operand of the child operation.
func (c *Checker) liftKernel(op Op, left, right types.Type) (*Kernel, error) {
	mapLeft, mapRight := left.Kind() == types.KindMap, right.Kind() == types.KindMap
	a, b := left, right
	if mapLeft || mapRight {
		if mapLeft && mapRight && !left.Key().Equal(right.Key()) {
			return nil, fmt.Errorf("incompatible Map key types %s and %s", left.Key(), right.Key())
		}
		if mapLeft {
			a = left.Value()
		}
		if mapRight {
			b = right.Value()
		}
	} else {
		var la, ra bool
		a, la = arrayOperand(left)
		b, ra = arrayOperand(right)
		if !la && !ra {
			return nil, nil
		}
		// Empty Array literals infer their element type from the other side.
		if la && a.Equal(types.NeverType) {
			a = b
		}
		if ra && b.Equal(types.NeverType) {
			b = a
		}
	}
	inner := Checker{registry: c.registry, lift: false}
	child, err := inner.match(op, a, b)
	if err != nil || child == nil {
		return nil, err
	}
	k := &Kernel{Op: op, Child: child, Overload: Overload{Left: left, Right: right}}
	if mapLeft || mapRight {
		k.bindMap(mapLeft, mapRight)
	} else {
		k.bindArray(left.Kind() == types.KindArray, right.Kind() == types.KindArray)
	}
	if err := k.Result.Check(); err != nil {
		return nil, err
	}
	return k, nil
}

func (k *Kernel) bindArray(left, right bool) {
	child := k.Child
	result := types.ArrayOf(child.Result)
	k.Result = result
	switch {
	case left && right:
		k.Form = "array.zipExact"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			return zipArrays(run.Context, x, y, result, func(a, b any) (any, error) {
				return child.Overload.Eval(run, a, b)
			})
		}
	case left:
		k.Form = "array.left"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			return mapArray(run.Context, x, result, func(a any) (any, error) { return child.Overload.Eval(run, a, y) })
		}
	default:
		k.Form = "array.right"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			return mapArray(run.Context, y, result, func(b any) (any, error) { return child.Overload.Eval(run, x, b) })
		}
	}
}

func (k *Kernel) bindMap(left, right bool) {
	child := k.Child
	l, r := k.Left, k.Right
	base := l
	if !left {
		base = r
	}
	result := types.MapOf(base.Key(), child.Result)
	k.Result = result
	switch {
	case left && right:
		k.Form = "map.zipExact"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			a, err := mapView(l, x)
			if err != nil {
				return nil, err
			}
			b, err := mapView(r, y)
			if err != nil {
				return nil, err
			}
			return memory.ZipExact(run.Context, a, b, result, func(v, w any) (any, error) {
				return child.Eval(run, v, w)
			})
		}
	case left:
		k.Form = "map.left"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			src, err := mapView(l, x)
			if err != nil {
				return nil, err
			}
			return transform(run.Context, src, result, func(item any) (any, bool, error) {
				v, err := child.Eval(run, item, y)
				return v, true, err
			})
		}
	default:
		k.Form = "map.right"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			src, err := mapView(r, y)
			if err != nil {
				return nil, err
			}
			return transform(run.Context, src, result, func(item any) (any, bool, error) {
				v, err := child.Eval(run, x, item)
				return v, true, err
			})
		}
	}
}

// Check the schema even on empty inputs. Rebuilding the output with keys
// from another nominal domain could otherwise silently relabel them.
func mapView(want types.Type, v any) (types.CollectionView, error) {
	view, ok := types.AsCollection(v)
	if !ok {
		return nil, fmt.Errorf("expected %s, got %T", want, v)
	}
	if err := want.Validate(view); err != nil {
		return nil, err
	}
	return view, nil
}

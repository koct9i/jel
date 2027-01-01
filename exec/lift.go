package exec

import (
	"fmt"

	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

// Resolve exactly one collection layer. A complete native or rule match can
// still treat a structured value as one operand of the child operation.
func (c *Checker) liftCode(op Op, left, right types.Type) (*Code, error) {
	mapLeft, mapRight := left.Kind() == types.KindMap, right.Kind() == types.KindMap
	a, b := left, right
	if mapLeft || mapRight {
		if mapLeft && mapRight && !left.Key().Equal(right.Key()) {
			return nil, fmt.Errorf("incompatible map key types %s and %s", left.Key(), right.Key())
		}
		if mapLeft {
			a = left.Value()
		}
		if mapRight {
			b = right.Value()
		}
	} else {
		var la, ra bool
		a, la = listOperand(left)
		b, ra = listOperand(right)
		if !la && !ra {
			return nil, nil
		}
		// Empty List literals infer their element type from the other side.
		if la && a.Equal(types.NeverType) {
			a = b
		}
		if ra && b.Equal(types.NeverType) {
			b = a
		}
	}
	inner := *c
	inner.lift = false
	child, err := inner.Resolve(op, a, b)
	if err != nil || child == nil {
		return nil, err
	}
	k := &Code{Op: op, Child: child,
		Metrics:  Metrics{Work: 2, Allocations: 1, Traversals: 1},
		Overload: Overload{Left: left, Right: right}}
	c.facts[k] = codeFacts{lifted: true}
	if mapLeft || mapRight {
		bindMap(k, mapLeft, mapRight)
	} else {
		bindList(k, left.Kind() == types.KindList, right.Kind() == types.KindList)
	}
	if err := k.Result.Check(); err != nil {
		return nil, err
	}
	c.builders[k] = func(children []*Code) (*Code, error) {
		out := *k
		out.Child = children[0]
		if mapLeft || mapRight {
			bindMap(&out, mapLeft, mapRight)
		} else {
			bindList(&out, left.Kind() == types.KindList, right.Kind() == types.KindList)
		}
		return &out, nil
	}
	return k, nil
}

func bindList(k *Code, left, right bool) {
	child, operator := k.Child, k.Op
	result := types.ListOf(child.Result)
	k.Result = result
	switch {
	case left && right:
		k.Form = "list.zipExact"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			return zipLists(run.Context, x, y, result, func(a, b any) (any, error) {
				return child.Invoke(run, OperatorValue{Op: operator}, a, b)
			})
		}
	case left:
		k.Form = "list.left"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			return mapList(run.Context, x, result, func(a any) (any, error) { return child.Invoke(run, OperatorValue{Op: operator}, a, y) })
		}
	default:
		k.Form = "list.right"
		k.Overload.Eval = func(run *Run, x, y any) (any, error) {
			return mapList(run.Context, y, result, func(b any) (any, error) { return child.Invoke(run, OperatorValue{Op: operator}, x, b) })
		}
	}
}

func bindMap(k *Code, left, right bool) {
	child, operator := k.Child, k.Op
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
				return child.Invoke(run, OperatorValue{Op: operator}, v, w)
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
				v, err := child.Invoke(run, OperatorValue{Op: operator}, item, y)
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
				v, err := child.Invoke(run, OperatorValue{Op: operator}, x, item)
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

// canFuseListComparison requires a pure, total comparison so that it
// cannot hide a later read or arithmetic failure.
func (c *Checker) canFuseListComparison(inner, outer *Code) bool {
	if !c.facts[inner].lifted || !c.facts[outer].lifted || inner.Form != "list.left" || outer.Form != "list.left" ||
		!inner.Result.Equal(outer.Left) {
		return false
	}
	a, b := inner.Child, outer.Child
	if a == nil || b == nil || b.Result != types.BoolType || b.Laws.Pure != Proven || b.Laws.MayFail != Disproven ||
		a.Laws.Pure != Proven || !a.Result.Scalar() {
		return false
	}
	return true
}

// FuseListComparison combines two left broadcasts. The caller checks
// fusion availability and ensures the final operand can be moved early.
func FuseListComparison(inner, outer *Code) CallFunc {
	a, b := inner.Child, outer.Child
	return func(run *Run, _ Value, args []Value) (Value, error) {
		right, err := Read(run.Context, args[1])
		if err != nil {
			return nil, err
		}
		return mapList(run.Context, args[0], outer.Result, func(x any) (any, error) {
			v, err := a.Invoke(run, OperatorValue{Op: a.Op}, x, right)
			if err != nil {
				return nil, err
			}
			return b.Invoke(run, OperatorValue{Op: b.Op}, v, args[2])
		})
	}
}

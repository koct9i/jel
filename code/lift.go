package code

import (
	"fmt"

	"github.com/koct9i/jel/code/collection"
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
		a, la = collection.ListOperand(left)
		b, ra = collection.ListOperand(right)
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
	case left:
		k.Form = "list.left"
	default:
		k.Form = "list.right"
	}
	k.Overload.Eval = collection.LiftList(result, left, right, func(run *Run, a, b any) (any, error) { return child.Invoke(run, OperatorValue{Op: operator}, a, b) })
}

func bindMap(k *Code, left, right bool) {
	child, operator := k.Child, k.Op
	base := k.Left
	if !left {
		base = k.Right
	}
	result := types.MapOf(base.Key(), child.Result)
	k.Result = result
	switch {
	case left && right:
		k.Form = "map.zipExact"
	case left:
		k.Form = "map.left"
	default:
		k.Form = "map.right"
	}
	k.Overload.Eval = collection.LiftMap(k.Left, k.Right, result, left, right, func(run *Run, a, b any) (any, error) { return child.Invoke(run, OperatorValue{Op: operator}, a, b) })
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

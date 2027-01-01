package code

import (
	"fmt"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/collection"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Resolve exactly one collection layer. A complete native or rule match can
// still treat a structured value as one operand of the child operation.
func (c *Checker) liftCode(op lang.Op, left, right types.Type) (*Binding, error) {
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
	}
	inner := *c
	inner.lift = false
	child, err := inner.Resolve(op, a, b)
	if err != nil || child == nil {
		return nil, err
	}
	k := &Binding{Op: op, Children: []*Binding{child},
		Metrics: lang.Metrics{Work: 2, Allocations: 1, Traversals: 1},
		Args:    []types.Type{left, right}}
	c.facts[k] = codeFacts{lifted: true}
	if mapLeft || mapRight {
		bindMap(k, mapLeft, mapRight)
	} else {
		bindList(k, left.Kind() == types.KindList, right.Kind() == types.KindList)
	}
	if err := k.Result.Check(); err != nil {
		return nil, err
	}

	return k, nil
}

func bindList(k *Binding, left, right bool) {
	child, operator := k.Child(), k.Op
	invoke := callimpl.Invocation(child.Func())
	result := types.ListOf(child.Result)
	k.Result = result
	switch {
	case left && right:
		k.Form, k.Name, k.Factory = "list.zipExact", "jel.code.list.zipExact.v1", true
	case left:
		k.Form, k.Name, k.Factory = "list.left", "jel.code.list.left.v1", true
	default:
		k.Form, k.Name, k.Factory = "list.right", "jel.code.list.right.v1", true
	}
	read := callimpl.BinaryRun(collection.LiftList(result, left, right, func(run *lang.Run, a, b any) (any, error) { return invoke(run, lang.OperatorValue{Op: operator}, a, b) }))
	k.Apply = func(run *lang.Run, _ lang.Value, values []lang.Value) (lang.Value, error) { return read(run, values) }
}

func bindMap(k *Binding, left, right bool) {
	child, operator := k.Child(), k.Op
	invoke := callimpl.Invocation(child.Func())
	base := k.Args[0]
	if !left {
		base = k.Args[1]
	}
	result := types.MapOf(base.Key(), child.Result)
	k.Result = result
	switch {
	case left && right:
		k.Form, k.Name, k.Factory = "map.zipExact", "jel.code.map.zipExact.v1", true
	case left:
		k.Form, k.Name, k.Factory = "map.left", "jel.code.map.left.v1", true
	default:
		k.Form, k.Name, k.Factory = "map.right", "jel.code.map.right.v1", true
	}
	read := callimpl.BinaryRun(collection.LiftMap(k.Args[0], k.Args[1], result, left, right, func(run *lang.Run, a, b any) (any, error) { return invoke(run, lang.OperatorValue{Op: operator}, a, b) }))
	k.Apply = func(run *lang.Run, _ lang.Value, values []lang.Value) (lang.Value, error) { return read(run, values) }
}

// canFuseListComparison requires a pure, total comparison so that it
// cannot hide a later read or arithmetic failure.
func (c *Checker) canFuseListComparison(inner, outer *Binding) bool {
	if !c.facts[inner].lifted || !c.facts[outer].lifted || inner.Name != "jel.code.list.left.v1" || outer.Name != "jel.code.list.left.v1" ||
		!inner.Result.Equal(outer.Args[0]) {
		return false
	}
	a, b := inner.Child(), outer.Child()
	if a == nil || b == nil || b.Result != types.BoolType || b.Laws.Pure != Proven || b.Laws.MayFail != Disproven ||
		a.Laws.Pure != Proven || !a.Result.Scalar() {
		return false
	}
	return true
}

package code

import (
	"fmt"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/collection"
	valueimpl "github.com/koct9i/jel/code/value"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Operator adapts a native Go function to one exact overload.
type Operator[A, B, R any] func(A, B) R

func (fn Operator[A, B, R]) Bind(a types.Native[A], b types.Native[B], result types.Native[R]) Overload {
	return Binary(a, b, result, fn)
}

func checkParams(want, got []types.Type, partial bool) error {
	if len(want) != len(got) {
		return fmt.Errorf("expected %d arguments, got %d", len(want), len(got))
	}
	for i, t := range got {
		if partial && t == types.BlankType {
			continue
		}
		if !t.AssignableTo(want[i]) {
			return fmt.Errorf("argument %d requires %s, got %s", i+1, want[i], t)
		}
	}
	return nil
}

func expand(p *types.PartialType, args []types.Type) ([]types.Type, []Input, error) {
	full := p.Slots()
	route := make([]Input, len(full))
	next, captured := 0, 0
	for i, t := range full {
		if t == types.BlankType {
			if next == len(args) {
				return nil, nil, fmt.Errorf("missing argument for slot %d", i+1)
			}
			full[i] = args[next]
			route[i] = Input{Index: next}
			next++
		} else {
			route[i] = Input{Captured: true, Index: captured}
			captured++
		}
	}
	if next != len(args) {
		return nil, nil, fmt.Errorf("expected %d arguments, got %d", next, len(args))
	}
	return full, route, nil
}

// Partial checks known positions at construction. Missing input types are
// resolved independently at each use of the value.
func (c *Checker) Partial(target types.Type, slots ...types.Type) (*types.PartialType, error) {
	p := types.PartialOf(target, slots...)
	if err := p.Check(); err != nil {
		return nil, err
	}
	if err := c.checkSlots(target, slots); err != nil {
		return nil, err
	}
	return p, nil
}

func (c *Checker) checkSlots(target types.Type, slots []types.Type) error {
	switch t := target.(type) {
	case *types.PartialType:
		full, _, err := expand(t, slots)
		if err != nil {
			return err
		}
		return c.checkSlots(t.Target(), full)
	case *types.FuncType:
		return checkParams(t.Parameters(), slots, true)
	case *types.MapType:
		return checkParams([]types.Type{t.Key()}, slots, true)
	case *types.OptType:
		if len(slots) > 1 {
			return fmt.Errorf("Opt accepts at most one default argument")
		}
		if len(slots) == 1 {
			return checkParams([]types.Type{t.Element()}, slots, true)
		}
		return nil
	case *types.OperatorType:
		if t.Builtin() && t.Arity() == 1 && len(slots) == 1 {
			return nil
		}
		if len(slots) == 2 {
			op := c.registry.ops[t]
			if len(op.Rules) != 0 {
				return nil
			}
			for _, o := range op.Overloads {
				if acceptsSlot(slots[0], o.Left, op.Lift) && acceptsSlot(slots[1], o.Right, op.Lift) {
					return nil
				}
			}
		}
		for _, rule := range c.registry.candidates(target, len(slots)) {
			b := lang.Bindings{}
			if !rule.Callable.Match(target, b) {
				continue
			}
			ok := true
			for i, slot := range slots {
				if slot != types.BlankType && !rule.Args[i].Match(slot, b) {
					ok = false
					break
				}
			}
			if ok && c.possibleCallbacks(rule.Requires, b) {
				return nil
			}
		}
	}
	return fmt.Errorf("no compatible partial for %s with %d slots %v", target, len(slots), slots)
}

// Even when an element type is unknown, a captured callback must be
// callable at the arity required by the rule.
func (c *Checker) possibleCallbacks(reqs []CallConstraint, b lang.Bindings) bool {
	for _, req := range reqs {
		target, known := req.Callable.Substitute(b)
		if !known {
			continue
		}
		n := len(req.Args)
		switch f := target.(type) {
		case *types.FuncType:
			if len(f.Parameters()) != n {
				return false
			}
		case *types.MapType:
			if n != 1 {
				return false
			}
		case *types.PartialType:
			count := 0
			for _, slot := range f.Slots() {
				if slot == types.BlankType {
					count++
				}
			}
			if count != n {
				return false
			}
		case *types.OperatorType:
			arity := f.Arity()
			if !f.Builtin() {
				arity = 2
			}
			if arity != n && len(c.registry.candidates(f, n)) == 0 {
				return false
			}
		default:
			if len(c.registry.candidates(target, n)) == 0 {
				return false
			}
		}
	}
	return true
}

func acceptsSlot(t, want types.Type, lift LiftPolicy) bool {
	if t == types.BlankType || t.Equal(want) {
		return true
	}
	if lift == LiftExact {
		if elem, ok := lang.ItemType(t); ok {
			return elem.Equal(want)
		}
	}
	return false
}

func (c *Checker) bindPartial(p *types.PartialType, args []types.Type) (*Binding, error) {
	full, route, err := expand(p, args)
	if err != nil {
		return nil, err
	}
	child, err := c.Resolve(p.Target(), full...)
	if err != nil {
		return nil, err
	}
	// Compose nested plans. Capture indices run from the outermost value
	// inward, while argument indices always refer to this invocation.
	if _, nested := p.Target().(*types.PartialType); nested {
		composed := make([]Input, len(child.Route))
		for i, src := range child.Route {
			if src.Captured {
				src.Index += len(full) - len(args)
				composed[i] = src
			} else {
				composed[i] = route[src.Index]
			}
		}
		route, child = composed, child.Child()
	}
	k := &Binding{Op: child.Op, Form: "partial", Name: "jel.code.partial.v1", Factory: true, Children: []*Binding{child}, Route: route, Result: child.Result}
	k.Apply = callimpl.Partial(p, route, callimpl.Invocation(child.Func()))

	return k, nil
}

func bindFunc(f *types.FuncType, args []types.Type) (*Binding, error) {
	if err := checkParams(f.Parameters(), args, false); err != nil {
		return nil, err
	}
	return &Binding{Form: "func", Name: "jel.code.func.v1", Factory: true, Result: f.Result(), Apply: callimpl.Func}, nil
}

func bindLookup(m types.Type, args []types.Type) (*Binding, error) {
	if err := checkParams([]types.Type{m.Key()}, args, false); err != nil {
		return nil, err
	}
	return &Binding{Form: "map.lookup", Name: "jel.code.map.lookup.v1", Factory: true, Result: types.OptOf(m.Value()), Apply: collection.Lookup(m)}, nil
}

func bindOpt(opt *types.OptType, args []types.Type) (*Binding, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("Opt accepts at most one default argument")
	}
	if len(args) == 1 {
		if err := checkParams([]types.Type{opt.Element()}, args, false); err != nil {
			return nil, err
		}
	}
	return &Binding{Form: "opt.call", Name: "jel.code.opt.call.v1", Factory: true, Result: opt.Element(), Apply: valueimpl.CallOpt}, nil
}

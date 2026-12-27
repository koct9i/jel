package exec

import (
	"fmt"
	"slices"
)

// Provider may implement a bound binary operation with equivalent semantics.
// Declining leaves it local. An accepted implementation must preserve the
// complete kernel contract, including exact support checks and numeric rules.
type Provider interface {
	Plan(*Kernel) (BinaryFunc, bool)
}

// Clone copies the kernel metadata for inspection, including its children.
func (k *Kernel) Clone() *Kernel {
	if k == nil {
		return nil
	}
	copy := *k
	copy.Child = k.Child.Clone()
	copy.Args = slices.Clone(k.Args)
	copy.Route = slices.Clone(k.Route)
	copy.Children = make([]*Kernel, len(k.Children))
	for i, child := range k.Children {
		copy.Children[i] = child.Clone()
	}
	return &copy
}

// Kernel returns an inspection copy, or nil for non-binary executors.
func (e *Executor) Kernel() *Kernel { return e.kernel.Clone() }

// Plan returns an executor for this provider without changing the local
// executor. A failure during evaluation is never retried locally.
func (e *Executor) Plan(p Provider) (*Executor, error) {
	if e.kernel == nil {
		return e, nil
	}
	k, err := e.kernel.Plan(p, nil)
	if err != nil {
		return nil, err
	}
	planned := *e
	planned.kernel = k
	return &planned, nil
}

// CallProvider can prepare a general application. Implementations receive
// the current callable and its captures at invocation, never at planning.
type CallProvider interface {
	PlanCall(*Kernel) (CallFunc, bool)
}

// Plan offers this kernel to a general provider, then a binary provider
// when the native calling convention is available.
func (k *Kernel) Plan(provider Provider, calls CallProvider) (*Kernel, error) {
	if calls != nil {
		if fn, ok := calls.PlanCall(k.Clone()); ok {
			if fn == nil {
				return nil, fmt.Errorf("provider accepted %s without an implementation", k.Form)
			}
			planned := *k
			planned.Call = fn
			return &planned, nil
		}
	}
	if provider != nil && k.Call == nil {
		if fn, ok := provider.Plan(k.Clone()); ok {
			if fn == nil {
				return nil, fmt.Errorf("provider accepted %s without an implementation", k.Op)
			}
			planned := *k
			planned.Overload.Eval = fn
			return &planned, nil
		}
	}
	return k, nil
}

package exec

import "fmt"

// Provider may implement a bound binary operation with equivalent semantics.
// Declining leaves it local. An accepted implementation must preserve the
// complete kernel contract, including exact support checks and numeric rules.
type Provider interface {
	Plan(*Kernel) (BinaryFunc, bool)
}

func (k *Kernel) clone() *Kernel {
	if k == nil {
		return nil
	}
	copy := *k
	copy.Child = k.Child.clone()
	return &copy
}

// Kernel returns an inspection copy, or nil for non-binary executors.
func (e *Executor) Kernel() *Kernel { return e.kernel.clone() }

// Plan returns an executor for this provider without changing the local
// executor. A failure during evaluation is never retried locally.
func (e *Executor) Plan(p Provider) (*Executor, error) {
	if e.kernel == nil {
		return e, nil
	}
	fn, ok := p.Plan(e.Kernel())
	if !ok {
		return e, nil
	}
	if fn == nil {
		return nil, fmt.Errorf("provider accepted %s without an implementation", e.kernel.Op)
	}
	planned := *e
	planned.kernel = e.kernel.clone()
	planned.kernel.Overload.Eval = fn
	return &planned, nil
}

package exec

import (
	"cmp"
	"fmt"
	"math/bits"
	"slices"
)

// Metrics estimates the work of one execution in relative units. Counts
// include complete collection traversals and temporary or result allocations.
type Metrics struct {
	Work, Allocations, Traversals uint64
}

func sum(x, y uint64) uint64 {
	n, carry := bits.Add64(x, y, 0)
	if carry != 0 {
		return ^uint64(0)
	}
	return n
}

func (m Metrics) Plus(n Metrics) Metrics {
	return Metrics{sum(m.Work, n.Work), sum(m.Allocations, n.Allocations), sum(m.Traversals, n.Traversals)}
}

// Compare prefers fewer passes over data, then fewer allocations, then less work.
func (m Metrics) Compare(n Metrics) int {
	return cmp.Or(cmp.Compare(m.Traversals, n.Traversals), cmp.Compare(m.Allocations, n.Allocations), cmp.Compare(m.Work, n.Work))
}

// Implementation is a costed alternative to a checked call rule. Its argument
// patterns further restrict the signature. Build reuses the resolved children.
type Implementation struct {
	Form    string
	Args    []Pattern
	Metrics Metrics
	Build   func(*Kernel) CallFunc
}

// Candidates returns equivalent implementations for the same checked
// signature, starting with the semantic rule in declaration order.
func (c *Checker) Candidates(k *Kernel) []*Kernel {
	if variants, ok := c.variants[k]; ok {
		return slices.Clone(variants)
	}
	return []*Kernel{k}
}

// Baseline returns the checked rule before physical specialization.
func (c *Checker) Baseline(k *Kernel) *Kernel {
	if variants, ok := c.variants[k]; ok {
		return variants[0]
	}
	return k
}

func (c *Checker) implementations(base *Kernel, impls []Implementation) (*Kernel, error) {
	if len(impls) == 0 {
		return base, nil
	}
	all := []*Kernel{base}
	for _, impl := range impls {
		if !matchArgs(impl.Args, base.Args, Bindings{}) {
			continue
		}
		if impl.Form == base.Form {
			return nil, fmt.Errorf("duplicate kernel form %q", impl.Form)
		}
		k := *base
		k.Form, k.Metrics, k.Call = impl.Form, impl.Metrics, impl.Build(base.Clone())
		if k.Call == nil {
			return nil, fmt.Errorf("missing implementation for %q", impl.Form)
		}
		all = append(all, &k)
	}
	if len(all) == 1 {
		return base, nil
	}
	// Standalone exec callers get the lowest declared local cost. The
	// expression planner can choose again under occurrence-specific costs.
	best := base
	for _, k := range all {
		c.variants[k] = all
		if k.Metrics.Compare(best.Metrics) < 0 {
			best = k
		}
	}
	return best, nil
}

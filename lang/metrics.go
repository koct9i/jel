package lang

import (
	"math/bits"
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

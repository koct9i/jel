package plan

import (
	"cmp"
	"math"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Source records the weakest evidence used in a derived estimate.
type Source uint8

const (
	Unknown Source = iota
	Heuristic
	Observed
	Provider
	Exact
)

// Estimate distinguishes a known zero from a missing measurement.
type Estimate struct {
	Value  float64
	Source Source
}

func exact(n float64) Estimate { return Estimate{n, Exact} }
func (x Estimate) Known() bool {
	return x.Source != Unknown && x.Value >= 0 && !math.IsInf(x.Value, 0)
}
func (x Estimate) plus(y Estimate) Estimate {
	if !x.Known() || !y.Known() {
		return Estimate{}
	}
	return Estimate{x.Value + y.Value, min(x.Source, y.Source)}
}
func (x Estimate) times(y Estimate) Estimate {
	if x == exact(0) || y == exact(0) {
		return exact(0)
	}
	if !x.Known() || !y.Known() {
		return Estimate{}
	}
	return Estimate{x.Value * y.Value, min(x.Source, y.Source)}
}

type Stats struct {
	Items, ItemBytes, TrueRatio Estimate
}

// Snapshot supplies estimates for one compilation. Inputs uses
// external names without '$' and the empty name for the current input.
type Snapshot struct {
	Inputs       map[string]Stats
	ExpectedRuns uint64
}

// Cost describes one run. SetupNS is paid once for the life of the program.
// Metrics supplies the structural comparison when no timing model is available.
type Cost struct {
	lang.Metrics
	Calls, ElementOps                                Estimate
	ReadBytes, WrittenBytes, AllocBytes, RemoteBytes Estimate
	SetupNS, RunNS                                   Estimate
}

func (c Cost) Plus(d Cost) Cost {
	return Cost{
		Metrics: c.Metrics.Plus(d.Metrics),
		Calls:   c.Calls.plus(d.Calls), ElementOps: c.ElementOps.plus(d.ElementOps),
		ReadBytes: c.ReadBytes.plus(d.ReadBytes), WrittenBytes: c.WrittenBytes.plus(d.WrittenBytes),
		AllocBytes: c.AllocBytes.plus(d.AllocBytes), RemoteBytes: c.RemoteBytes.plus(d.RemoteBytes),
		SetupNS: c.SetupNS.plus(d.SetupNS), RunNS: c.RunNS.plus(d.RunNS),
	}
}

func (c Cost) TimePerRun(runs uint64) Estimate {
	return c.RunNS.plus(c.SetupNS.times(exact(1 / float64(max(1, runs)))))
}

// Candidate describes an offer before adding the cost of its inputs.
// Expr is the checked occurrence. Form names the proposed implementation.
type Candidate[E Expression] struct {
	Expr        E
	Form        string
	Stats       Stats
	Invocations Estimate
	Local       Cost
}

// Decision describes one comparison against the current best plan.
type Decision struct {
	Origin, Form, Incumbent string
	Stats                   Stats
	ExpectedRuns            uint64
	Local, Total, Previous  Cost
	Selected                bool
	Reason                  string
}

func (d *Decision) compare() {
	a, b := d.Total.TimePerRun(d.ExpectedRuns), d.Previous.TimePerRun(d.ExpectedRuns)
	switch {
	case a.Known() && b.Known():
		d.Selected = a.Value < b.Value
		d.Reason = "amortized time"
	case a.Known() || b.Known():
		d.Selected = false
		d.Reason = "incomplete timing estimates"
	default:
		d.Selected = CompareMetrics(d.Total.Metrics, d.Previous.Metrics) < 0
		d.Reason = "traversals, allocations, work"
	}
}

func itemSize(t types.Type) Estimate {
	item, ok := lang.ItemType(t)
	if ok {
		switch item.Kind() {
		case types.KindFloat, types.KindInt, types.KindDuration:
			return exact(8)
		case types.KindBool:
			return exact(1)
		}
	}
	return Estimate{}
}

// One invocation of a vector implementation consumes its source once. Traffic
// describes logical payload and excludes Go container overhead.
func localCost(result types.Type, implementation *lang.Implementation, metrics lang.Metrics, elementOps uint64, stats, source Stats, count Estimate) Cost {
	z := exact(0)
	cost := Cost{Metrics: metrics, Calls: z, ElementOps: z, ReadBytes: z, WrittenBytes: z, AllocBytes: z, RemoteBytes: z, SetupNS: z, RunNS: z}
	if implementation == nil {
		return cost
	}
	cost.Calls, cost.RunNS = count, Estimate{}
	if metrics.Traversals > 0 {
		n := source.Items.times(count)
		cost.ElementOps = n.times(exact(float64(max(1, elementOps))))
		cost.ReadBytes = n.times(source.ItemBytes)
		if _, many := lang.ItemType(result); many {
			cost.WrittenBytes = stats.Items.times(stats.ItemBytes).times(count)
			cost.AllocBytes = cost.WrittenBytes
		}
	}
	return cost
}

// CompareMetrics ranks structural estimates by traversals, allocations,
// then work. Timing models can override this policy through Planner.Estimate.
func CompareMetrics(m, n lang.Metrics) int {
	return cmp.Or(cmp.Compare(m.Traversals, n.Traversals), cmp.Compare(m.Allocations, n.Allocations), cmp.Compare(m.Work, n.Work))
}

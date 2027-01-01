package code_test

import (
	"math"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/types"
)

func TestMetrics(t *testing.T) {
	large := code.Metrics{Work: math.MaxUint64, Allocations: math.MaxUint64}
	if got := large.Plus(code.Metrics{Work: 2, Allocations: 1}); got != large {
		t.Fatal(got)
	}
}

func TestCodeCandidates(t *testing.T) {
	rule := testRule("base", code.Any(), code.Any())
	x := code.Var("X")
	impl := code.Implementation{Form: "same", Args: code.Args(x, x), Build: func(base *code.Code) code.CallFunc {
		if base.Form != "base" || !base.Args[0].Equal(base.Args[1]) {
			t.Fatal(base)
		}
		return base.Call
	}}
	rule.Implementations = []code.Implementation{impl, impl}
	if _, err := code.NewRegistry(nil, rule); err == nil {
		t.Fatal("duplicate implementation accepted")
	}
	rule.Implementations = rule.Implementations[:1]
	checker := must(code.NewRegistry(nil, rule)).Checker()
	rule.Implementations[0].Args[1] = code.Any()
	rule.Implementations[0].Build = nil
	i := types.IntType
	k := must(checker.Resolve(testOp, i, i))
	all := checker.Candidates(k)
	if len(all) != 2 || all[0] != k || k.Form != "base" || all[1].Form != "same" || all[0].Result != k.Result || checker.Baseline(k) != all[0] {
		t.Fatal(all)
	}
	all[1] = nil
	if checker.Candidates(all[0])[0] != k || must(checker.Resolve(testOp, i, i)) != k {
		t.Fatal("candidate cache was modified")
	}
	if other := must(checker.Resolve(testOp, i, types.FloatType)); other.Form != "base" || len(checker.Candidates(other)) != 1 {
		t.Fatal(other)
	}
}

package exec_test

import (
	"math"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

func TestMetrics(t *testing.T) {
	large := exec.Metrics{Work: math.MaxUint64, Allocations: math.MaxUint64}
	if got := large.Plus(exec.Metrics{Work: 2, Allocations: 1}); got != large {
		t.Fatal(got)
	}
}

func TestCodeCandidates(t *testing.T) {
	rule := testRule("base", exec.Any(), exec.Any())
	x := exec.Var("X")
	impl := exec.Implementation{Form: "same", Args: exec.Args(x, x), Build: func(base *exec.Code) exec.CallFunc {
		if base.Form != "base" || !base.Args[0].Equal(base.Args[1]) {
			t.Fatal(base)
		}
		return base.Call
	}}
	rule.Implementations = []exec.Implementation{impl, impl}
	if _, err := exec.NewRegistry(nil, rule); err == nil {
		t.Fatal("duplicate implementation accepted")
	}
	rule.Implementations = rule.Implementations[:1]
	checker := must(exec.NewRegistry(nil, rule)).Checker()
	rule.Implementations[0].Args[1] = exec.Any()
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

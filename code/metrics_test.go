package code_test

import (
	"math"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestMetrics(t *testing.T) {
	large := lang.Metrics{Work: math.MaxUint64, Allocations: math.MaxUint64}
	if got := large.Plus(lang.Metrics{Work: 2, Allocations: 1}); got != large {
		t.Fatal(got)
	}
}

func TestCodeCandidates(t *testing.T) {
	rule := testRule("base", lang.Any(), lang.Any())
	x := lang.Var("X")
	impl := code.Implementation{Name: "test.variant.same", Form: "same", Args: lang.Args(x, x), Build: func(base *code.Binding) lang.CallFunc {
		if base.Form != "base" || !base.Args[0].Equal(base.Args[1]) {
			t.Fatal(base)
		}
		return base.Apply
	}}
	rule.Implementations = []code.Implementation{impl, impl}
	if _, err := code.NewRegistry(nil, rule); err == nil {
		t.Fatal("duplicate implementation accepted")
	}
	rule.Implementations = rule.Implementations[:1]
	checker := must(code.NewRegistry(nil, rule)).Checker()
	rule.Implementations[0].Args[1] = lang.Any()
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

func TestCandidateIntrinsicNamesAreUnique(t *testing.T) {
	for _, baseline := range []bool{false, true} {
		rule := testRule("base", lang.Any(), lang.Any())
		variant := code.Implementation{Name: "test.variant", Form: "first", Args: lang.Args(lang.Any(), lang.Any()),
			Build: func(base *code.Binding) lang.CallFunc { return base.Apply }}
		if baseline {
			variant.Name = "test.rule.base"
			rule.Implementations = []code.Implementation{variant}
		} else {
			other := variant
			other.Form = "second"
			rule.Implementations = []code.Implementation{variant, other}
		}
		checker := must(code.NewRegistry(nil, rule)).Checker()
		if _, err := checker.Resolve(testOp, types.IntType, types.IntType); err == nil {
			t.Fatalf("accepted duplicate intrinsic names (baseline=%v)", baseline)
		}
	}
}

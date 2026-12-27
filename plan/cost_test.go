package plan_test

import (
	"math"
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
)

func TestStructuralCostPolicy(t *testing.T) {
	large := lang.Metrics{Work: math.MaxUint64, Allocations: math.MaxUint64}
	if plan.CompareMetrics(large, lang.Metrics{Traversals: 1}) >= 0 || plan.CompareMetrics(large, large) != 0 || plan.CompareMetrics(lang.Metrics{Work: 100}, lang.Metrics{Allocations: 1}) >= 0 {
		t.Fatal("unexpected structural cost order")
	}
}

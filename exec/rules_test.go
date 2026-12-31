package exec_test

import (
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

var testOp = types.OperatorOf("test")

func testRule(name string, args ...exec.Pattern) exec.CallRule {
	return exec.CallRule{Name: name, Tier: exec.TierStructural, Callable: exec.OperatorPattern(testOp), Args: args,
		Build: func(b exec.Bindings, children []*exec.Code) (*exec.Code, error) {
			return &exec.Code{Form: name, Overload: exec.Overload{Result: types.IntType}, Call: func(*exec.Run, any, []any) (any, error) { return int64(1), nil }}, nil
		}}
}

func TestCandidateIsolationAndPriorities(t *testing.T) {
	x := exec.Var("X")
	same := testRule("same", x, x)
	other := testRule("other", exec.Any(), x)
	target := testOp
	for _, rules := range [][]exec.CallRule{{same, other}, {other, same}} {
		reg := must(exec.NewRegistry(nil, rules...))
		c := reg.Checker()
		k := must(c.Resolve(target, types.IntType, types.FloatType))
		if k.Form != "other" {
			t.Fatal(k)
		}
		if _, err := c.Resolve(target, types.IntType, types.IntType); err == nil || !strings.Contains(err.Error(), "ambiguous rules other, same") {
			t.Fatal(err)
		}
	}
	i := exec.Exact(types.IntType)
	exact := testRule("exact", i, i)
	exact.Tier = exec.TierExact
	if _, err := exec.NewRegistry(nil, exact, exact); err == nil {
		t.Fatal("duplicate exact rule")
	}
	reg := must(exec.NewRegistry(nil, other, exact, same))
	if k := must(reg.Checker().Resolve(target, types.IntType, types.IntType)); k.Form != "exact" {
		t.Fatal(k)
	}
}

func TestConstraintOrderAndCycles(t *testing.T) {
	i, f := exec.Exact(types.IntType), exec.Exact(types.FloatType)
	x, y := exec.Var("X"), exec.Var("Y")
	rule := testRule("chain", i)
	rule.Requires = []exec.CallConstraint{
		{Callable: exec.OperatorPattern(lang.OpGt), Args: exec.Args(x, i), Result: y},
		{Callable: exec.OperatorPattern(lang.OpAdd), Args: exec.Args(i, f), Result: x},
	}
	target := testOp
	reg := must(exec.NewRegistry(exec.Builtins(), rule))
	k := must(reg.Checker().Resolve(target, types.IntType))
	if k.Children[0].Result != types.BoolType || k.Children[1].Result != types.FloatType {
		t.Fatal(k.Children)
	}
	rule.Requires = rule.Requires[:1]
	reg = must(exec.NewRegistry(exec.Builtins(), rule))
	if _, err := reg.Checker().Resolve(target, types.IntType); err == nil || !strings.Contains(err.Error(), "infer") {
		t.Fatal(err)
	}
	rule.Requires = []exec.CallConstraint{{Callable: exec.OperatorPattern(testOp), Args: exec.Args(i), Result: i}}
	reg = must(exec.NewRegistry(nil, rule))
	if _, err := reg.Checker().Resolve(target, types.IntType); err == nil || !strings.Contains(err.Error(), "recursive") {
		t.Fatal(err)
	}
}

func TestCacheIdentity(t *testing.T) {
	c := exec.Registry{}.Checker()
	i := types.IntType
	a := must(c.Resolve(lang.OpAdd, i, i))
	b := must(c.Resolve(lang.OpMul, i, i))
	if a == b || a != must(c.Resolve(lang.OpAdd, i, i)) {
		t.Fatal("incorrect identity")
	}
	if _, err := c.ResolveAs(types.FloatType, lang.OpAdd, i, i); err == nil {
		t.Fatal("cached result escaped validation")
	}
	left := must(c.Partial(lang.OpDiv, types.BlankType, i))
	right := must(c.Partial(lang.OpDiv, i, types.BlankType))
	k := must(c.Resolve(left, i))
	other := must(c.Resolve(right, i))
	if k == other || k.Child != other.Child || k.Route[0].Captured || !other.Route[0].Captured {
		t.Fatal("routing")
	}
	if k != must(c.Resolve(types.PartialOf(lang.OpDiv, types.BlankType, i), i)) {
		t.Fatal("equivalent partial missed cache")
	}
	if k := must(c.Resolve(exec.OpMapEach, types.ArrayOf(types.FloatType), types.PartialOf(lang.OpMul, types.BlankType, i))); !k.Result.Equal(types.ArrayOf(types.FloatType)) {
		t.Fatal(k)
	}
}

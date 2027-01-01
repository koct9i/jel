package code_test

import (
	"strings"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

var testOp = types.OperatorOf("test")

func testRule(name string, args ...lang.Pattern) code.CallRule {
	return code.CallRule{Name: name, Tier: code.TierStructural, Callable: lang.OperatorPattern(testOp), Args: args,
		Build: func(b lang.Bindings, children []*code.Binding) (*code.Binding, error) {
			return &code.Binding{Name: "test.rule." + name, Factory: true, Form: name, Result: types.IntType, Apply: func(*lang.Run, any, []any) (any, error) { return int64(1), nil }}, nil
		}}
}

func TestCandidateIsolationAndPriorities(t *testing.T) {
	x := lang.Var("X")
	same := testRule("same", x, x)
	other := testRule("other", lang.Any(), x)
	target := testOp
	for _, rules := range [][]code.CallRule{{same, other}, {other, same}} {
		reg := must(code.NewRegistry(nil, rules...))
		c := reg.Checker()
		k := must(c.Resolve(target, types.IntType, types.FloatType))
		if k.Form != "other" {
			t.Fatal(k)
		}
		if _, err := c.Resolve(target, types.IntType, types.IntType); err == nil || !strings.Contains(err.Error(), "ambiguous rules other, same") {
			t.Fatal(err)
		}
	}
	i := lang.Exact(types.IntType)
	exact := testRule("exact", i, i)
	exact.Tier = code.TierExact
	if _, err := code.NewRegistry(nil, exact, exact); err == nil {
		t.Fatal("duplicate exact rule")
	}
	reg := must(code.NewRegistry(nil, other, exact, same))
	if k := must(reg.Checker().Resolve(target, types.IntType, types.IntType)); k.Form != "exact" {
		t.Fatal(k)
	}
}

func TestConstraintOrderAndCycles(t *testing.T) {
	i, f := lang.Exact(types.IntType), lang.Exact(types.FloatType)
	x, y := lang.Var("X"), lang.Var("Y")
	rule := testRule("chain", i)
	rule.Requires = []code.CallConstraint{
		{Callable: lang.OperatorPattern(lang.OpGt), Args: lang.Args(x, i), Result: y},
		{Callable: lang.OperatorPattern(lang.OpAdd), Args: lang.Args(i, f), Result: x},
	}
	target := testOp
	reg := must(code.NewRegistry(code.Builtins(), rule))
	k := must(reg.Checker().Resolve(target, types.IntType))
	if k.Children[0].Result != types.BoolType || k.Children[1].Result != types.FloatType {
		t.Fatal(k.Children)
	}
	rule.Requires = rule.Requires[:1]
	reg = must(code.NewRegistry(code.Builtins(), rule))
	if _, err := reg.Checker().Resolve(target, types.IntType); err == nil || !strings.Contains(err.Error(), "infer") {
		t.Fatal(err)
	}
	rule.Requires = []code.CallConstraint{{Callable: lang.OperatorPattern(testOp), Args: lang.Args(i), Result: i}}
	reg = must(code.NewRegistry(nil, rule))
	if _, err := reg.Checker().Resolve(target, types.IntType); err == nil || !strings.Contains(err.Error(), "recursive") {
		t.Fatal(err)
	}
}

func TestCacheIdentity(t *testing.T) {
	c := code.Registry{}.Checker()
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
	if k == other || k.Child() != other.Child() || k.Route[0].Captured || !other.Route[0].Captured {
		t.Fatal("routing")
	}
	if k != must(c.Resolve(types.PartialOf(lang.OpDiv, types.BlankType, i), i)) {
		t.Fatal("equivalent partial missed cache")
	}
	if k := must(c.Resolve(lang.OpMapEach, types.ListOf(types.FloatType), types.PartialOf(lang.OpMul, types.BlankType, i))); !k.Result.Equal(types.ListOf(types.FloatType)) {
		t.Fatal(k)
	}
}

package code

import (
	"fmt"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/collection"
	"github.com/koct9i/jel/types"
)

func builtinCallRules() []CallRule {
	return []CallRule{lookupRule(), requireRule(), zipRule(), mapRule(), reduceRule()}
}

func mapRule() CallRule {
	t, f, r := Var("T"), Var("F"), Var("R")
	vector := func(form string, op Op) Implementation {
		return Implementation{Form: form,
			Args:    Args(List(t), Partial(OperatorPattern(op), Blank(), Exact(types.IntType))),
			Metrics: Metrics{Work: 2, Allocations: 1, Traversals: 1},
			Build:   mapRight,
		}
	}
	return CallRule{
		Name: "MapEach", Tier: TierGeneric, Callable: OperatorPattern(OpMapEach), Args: Args(List(t), f),
		Requires: []CallConstraint{{f, Args(t), r}},
		Build: func(b Bindings, kids []*Code) (*Code, error) {
			callback := kids[0]
			result := types.ListOf(b["R"])
			return &Code{Form: "MapEach", Overload: Overload{Result: result},
				Metrics: Metrics{Work: 3, Allocations: 1, Traversals: 1},
				Call:    collection.MapEach(result, callback.Invoke)}, nil
		},
		Implementations: []Implementation{vector("ScaleList", OpMul), vector("ShiftList", OpAdd)},
	}
}

func mapRight(k *Code) CallFunc {
	callback := k.Children[0]
	var direct callimpl.Invoke
	if callback.Child != nil {
		direct = callback.Child.Invoke
	}
	return collection.MapRight(k.Result, callback.Invoke, direct)
}

// canScaleShift restricts fusion to the standard checked Float operations.
// A successful multiply returns a finite Float. Adding any Int to that Float
// cannot overflow, even at MaxFloat64, where half an ulp exceeds 2^63.
func (c *Checker) canScaleShift(scale, shift *Code) bool {
	valid := func(k *Code, op Op) bool {
		if k.Form != "MapEach" || k.Op != OpMapEach || len(k.Children) != 1 {
			return false
		}
		p := k.Children[0]
		child := p.Child
		return p.Form == "partial" && len(p.Route) == 2 && !p.Route[0].Captured && p.Route[1].Captured &&
			child != nil && c.facts[child].standard && child.Op == op &&
			child.Left == types.FloatType && child.Right == types.IntType && child.Result == types.FloatType
	}
	return valid(scale, OpMul) && valid(shift, OpAdd)
}

func reduceRule() CallRule {
	t, f := Var("T"), Var("F")
	integer := func(form string, op Op) Implementation {
		return Implementation{Form: form, Args: Args(List(Exact(types.IntType)), OperatorPattern(op)),
			Metrics: Metrics{Work: 2, Traversals: 1},
			Build:   func(k *Code) CallFunc { return reduction(k.Children[0], true) }}
	}
	return CallRule{
		Name: "Reduce", Tier: TierGeneric, Callable: OperatorPattern(OpReduce), Args: Args(List(t), f),
		Requires: []CallConstraint{{f, Args(t, t), t}},
		Build: func(_ Bindings, kids []*Code) (*Code, error) {
			child := kids[0]
			return &Code{Form: "Reduce", Overload: Overload{Result: child.Result}, Metrics: Metrics{Work: 3, Traversals: 1}, Call: reduction(child, false)}, nil
		},
		Implementations: []Implementation{integer("SumInt", OpAdd), integer("ProductInt", OpMul)},
	}
}

func reduction(child *Code, direct bool) CallFunc {
	invoke := child.Invoke
	if direct && child.Call == nil {
		invoke = func(run *Run, _ Value, args ...Value) (Value, error) { return child.Eval(run, args[0], args[1]) }
	}
	return collection.Reduce(invoke)
}

func (c *Checker) builtin(operator Op, args []types.Type) (*Code, error) {
	n := operator.Arity()
	if len(args) != n {
		return nil, fmt.Errorf("expected %d arguments, got %d", n, len(args))
	}
	switch operator {
	case OpMapEach, OpReduce:
		return nil, fmt.Errorf("expected list and compatible callback")
	case OpLookup:
		return nil, fmt.Errorf("lookup requires a map and compatible key")
	case OpRequire:
		return nil, fmt.Errorf("require requires a map and compatible key")
	case OpZipWith:
		return nil, fmt.Errorf("zipWith requires two Maps with compatible keys, a policy and a callback")
	case OpDescribe, OpSignature:
		return c.reflectCall(operator, args[0])
	default:
		return nil, fmt.Errorf("unsupported builtin %s", operator.Name())
	}
}

func lookupRule() CallRule {
	key, value := Var("K"), Var("V")
	m := Map(key, value)
	return CallRule{
		Name: "lookup", Tier: TierGeneric, Callable: OperatorPattern(OpLookup), Args: Args(m, key),
		Requires: []CallConstraint{{m, Args(key), Option(value)}},
		Build: func(_ Bindings, kids []*Code) (*Code, error) {
			child := kids[0]
			return &Code{Form: "lookup", Overload: Overload{Result: child.Result}, Call: collection.ApplyMap(child.Invoke)}, nil
		},
	}
}

func requireRule() CallRule {
	key, value := Var("K"), Var("V")
	m := Map(key, value)
	return CallRule{
		Name: "require", Tier: TierGeneric, Callable: OperatorPattern(OpRequire), Args: Args(m, key),
		Requires: []CallConstraint{{m, Args(key), Option(value)}},
		Build: func(b Bindings, kids []*Code) (*Code, error) {
			lookup := kids[0]
			return &Code{Form: "require", Overload: Overload{Result: b["V"]}, Call: collection.Require(lookup.Invoke)}, nil
		},
	}
}

func zipRule() CallRule {
	key, a, b := Var("K"), Var("A"), Var("B")
	f, result := Var("F"), Var("R")
	return CallRule{
		Name: "zipWith", Tier: TierGeneric, Callable: OperatorPattern(OpZipWith),
		Args:     Args(Map(key, a), Map(key, b), Exact(types.StrType), f),
		Requires: []CallConstraint{{f, Args(a, b), result}},
		Build: func(vars Bindings, kids []*Code) (*Code, error) {
			child := kids[0]
			left, right := types.MapOf(vars["K"], vars["A"]), types.MapOf(vars["K"], vars["B"])
			out := types.MapOf(vars["K"], vars["R"])
			return &Code{Form: "map.zipExact", Metrics: Metrics{Work: 3, Allocations: 3, Traversals: 2}, Overload: Overload{Result: out}, Call: collection.ZipWith(left, right, out, child.Invoke)}, nil
		},
	}
}

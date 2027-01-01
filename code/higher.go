package code

import (
	"fmt"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/collection"
	valueimpl "github.com/koct9i/jel/code/value"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func builtinCallRules() []CallRule {
	return []CallRule{lookupRule(), requireRule(), zipRule(), mapRule(), reduceRule()}
}

func mapRule() CallRule {
	t, f, r := lang.Var("T"), lang.Var("F"), lang.Var("R")
	vector := func(form string, op lang.Op) Implementation {
		return Implementation{Name: map[lang.Op]string{lang.OpMul: "jel.code.ScaleList.v1", lang.OpAdd: "jel.code.ShiftList.v1"}[op], Form: form,
			Args:    lang.Args(lang.List(t), lang.Partial(lang.OperatorPattern(op), lang.Blank(), lang.Exact(types.IntType))),
			Metrics: lang.Metrics{Work: 2, Allocations: 1, Traversals: 1},
			Build:   mapRight,
		}
	}
	return CallRule{
		Name: "MapEach", Tier: TierGeneric, Callable: lang.OperatorPattern(lang.OpMapEach), Args: lang.Args(lang.List(t), f),
		Requires: []CallConstraint{{f, lang.Args(t), r}},
		Build: func(b lang.Bindings, kids []*Binding) (*Binding, error) {
			callback := kids[0]
			result := types.ListOf(b["R"])
			return &Binding{Form: "MapEach", Name: "jel.code.MapEach.v1", Factory: true, Result: result,
				Metrics: lang.Metrics{Work: 3, Allocations: 1, Traversals: 1},
				Apply:   collection.MapEach(result, callimpl.Invocation(callback.Func()))}, nil
		},
		Implementations: []Implementation{vector("ScaleList", lang.OpMul), vector("ShiftList", lang.OpAdd)},
	}
}

func mapRight(k *Binding) lang.CallFunc {
	callback := k.Children[0]
	var direct callimpl.Invoke
	if callback.Child() != nil {
		direct = callimpl.Invocation(callback.Child().Func())
	}
	return collection.MapRight(k.Result, callimpl.Invocation(callback.Func()), direct)
}

// canScaleShift restricts fusion to the standard checked Float operations.
// A successful multiply returns a finite Float. Adding any Int to that Float
// cannot overflow, even at MaxFloat64, where half an ulp exceeds 2^63.
func (c *Checker) canScaleShift(scale, shift *Binding) bool {
	valid := func(k *Binding, op lang.Op) bool {
		if k.Name != "jel.code.MapEach.v1" || k.Op != lang.OpMapEach || len(k.Children) != 1 {
			return false
		}
		p := k.Children[0]
		child := p.Child()
		return p.Name == "jel.code.partial.v1" && len(p.Route) == 2 && !p.Route[0].Captured && p.Route[1].Captured &&
			child != nil && c.facts[child].standard && child.Op == op &&
			child.Args[0] == types.FloatType && child.Args[1] == types.IntType && child.Result == types.FloatType
	}
	return valid(scale, lang.OpMul) && valid(shift, lang.OpAdd)
}

func reduceRule() CallRule {
	t, f := lang.Var("T"), lang.Var("F")
	integer := func(form string, op lang.Op) Implementation {
		return Implementation{Name: map[lang.Op]string{lang.OpAdd: "jel.code.SumInt.v1", lang.OpMul: "jel.code.ProductInt.v1"}[op], Form: form, Args: lang.Args(lang.List(lang.Exact(types.IntType)), lang.OperatorPattern(op)),
			Metrics: lang.Metrics{Work: 2, Traversals: 1},
			Build:   func(k *Binding) lang.CallFunc { return reduction(k.Children[0], true) }}
	}
	return CallRule{
		Name: "Reduce", Tier: TierGeneric, Callable: lang.OperatorPattern(lang.OpReduce), Args: lang.Args(lang.List(t), f),
		Requires: []CallConstraint{{f, lang.Args(t, t), t}},
		Build: func(_ lang.Bindings, kids []*Binding) (*Binding, error) {
			child := kids[0]
			return &Binding{Form: "Reduce", Name: "jel.code.Reduce.v1", Factory: true, Result: child.Result, Metrics: lang.Metrics{Work: 3, Traversals: 1}, Apply: reduction(child, false)}, nil
		},
		Implementations: []Implementation{integer("SumInt", lang.OpAdd), integer("ProductInt", lang.OpMul)},
	}
}

func reduction(child *Binding, direct bool) lang.CallFunc {
	if direct {
		return collection.ReduceKernel(child.Func())
	}
	return collection.Reduce(callimpl.Invocation(child.Func()))
}

func (c *Checker) builtin(operator lang.Op, args []types.Type) (*Binding, error) {
	n := operator.Arity()
	if len(args) != n {
		return nil, fmt.Errorf("expected %d arguments, got %d", n, len(args))
	}
	switch operator {
	case lang.OpOpt:
		apply, err := valueimpl.Opt(args[0])
		if err != nil {
			return nil, err
		}
		return &Binding{Name: operator.Name(), Form: "opt", Result: types.OptOf(args[0]), Apply: apply}, nil
	case lang.OpMapEach, lang.OpReduce:
		return nil, fmt.Errorf("expected list and compatible callback")
	case lang.OpLookup:
		return nil, fmt.Errorf("lookup requires a map and compatible key")
	case lang.OpRequire:
		return nil, fmt.Errorf("require requires a map and compatible key")
	case lang.OpZipWith:
		return nil, fmt.Errorf("zipWith requires two Maps with compatible keys, a policy and a callback")
	case lang.OpDescribe, lang.OpSignature:
		return c.reflectCall(operator, args[0])
	default:
		return nil, fmt.Errorf("unsupported builtin %s", operator.Name())
	}
}

func lookupRule() CallRule {
	key, value := lang.Var("K"), lang.Var("V")
	m := lang.Map(key, value)
	return CallRule{
		Name: "lookup", Tier: TierGeneric, Callable: lang.OperatorPattern(lang.OpLookup), Args: lang.Args(m, key),
		Requires: []CallConstraint{{m, lang.Args(key), lang.Opt(value)}},
		Build: func(_ lang.Bindings, kids []*Binding) (*Binding, error) {
			child := kids[0]
			return &Binding{Form: "lookup", Name: "jel.code.lookup.v1", Factory: true, Result: child.Result, Apply: collection.ApplyMap(callimpl.Invocation(child.Func()))}, nil
		},
	}
}

func requireRule() CallRule {
	key, value := lang.Var("K"), lang.Var("V")
	m := lang.Map(key, value)
	return CallRule{
		Name: "require", Tier: TierGeneric, Callable: lang.OperatorPattern(lang.OpRequire), Args: lang.Args(m, key),
		Requires: []CallConstraint{{m, lang.Args(key), lang.Opt(value)}},
		Build: func(b lang.Bindings, kids []*Binding) (*Binding, error) {
			lookup := kids[0]
			return &Binding{Form: "require", Name: "jel.code.require.v1", Factory: true, Result: b["V"], Apply: collection.Require(callimpl.Invocation(lookup.Func()))}, nil
		},
	}
}

func zipRule() CallRule {
	key, a, b := lang.Var("K"), lang.Var("A"), lang.Var("B")
	f, result := lang.Var("F"), lang.Var("R")
	return CallRule{
		Name: "zipWith", Tier: TierGeneric, Callable: lang.OperatorPattern(lang.OpZipWith),
		Args:     lang.Args(lang.Map(key, a), lang.Map(key, b), lang.Exact(types.StrType), f),
		Requires: []CallConstraint{{f, lang.Args(a, b), result}},
		Build: func(vars lang.Bindings, kids []*Binding) (*Binding, error) {
			child := kids[0]
			left, right := types.MapOf(vars["K"], vars["A"]), types.MapOf(vars["K"], vars["B"])
			out := types.MapOf(vars["K"], vars["R"])
			return &Binding{Form: "map.zipExact", Name: "jel.code.map.zipExact.v1", Factory: true, Metrics: lang.Metrics{Work: 3, Allocations: 3, Traversals: 2}, Result: out, Apply: collection.ZipWith(left, right, out, callimpl.Invocation(child.Func()))}, nil
		},
	}
}

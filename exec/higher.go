package exec

import (
	"fmt"

	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func builtinArity(id Op) (int, bool) {
	switch id {
	case OpMapEach, OpReduce, OpLookup:
		return 2, true
	case OpTypeOf, OpDescribe, OpSignature:
		return 1, true
	case OpZipWith:
		return 4, true
	}
	return 0, false
}

func Builtin(name string) (OperatorValue, bool) {
	_, ok := builtinArity(name)
	return OperatorValue{name}, ok
}

func builtinCallRules() []CallRule {
	t, f, r := Var("T"), Var("F"), Var("R")
	i := Exact(types.IntType)
	scale := Partial(OperatorPattern(OpMul), Blank(), i)
	return []CallRule{
		lookupRule(), zipRule(),
		mapRule("ScaleArray", TierStructural, t, scale, r),
		mapRule("MapEach", TierGeneric, t, f, r),
		reduceRule("SumInt", TierExact, i, OperatorPattern(OpAdd)),
		reduceRule("ProductInt", TierExact, i, OperatorPattern(OpMul)),
		reduceRule("Reduce", TierGeneric, t, f),
	}
}

func mapRule(name string, tier Tier, t, f, r Pattern) CallRule {
	return CallRule{
		Name: name, Tier: tier, Callable: OperatorPattern(OpMapEach), Args: Args(Array(t), f),
		Requires: []CallConstraint{{f, Args(t), r}},
		Build: func(b Bindings, kids []*Kernel) (*Kernel, error) {
			callback := kids[0]
			result := types.ArrayOf(b["R"])
			return &Kernel{Form: name, Overload: Overload{Result: result}, Call: func(run *Run, _ Value, args []Value) (Value, error) {
				if name == "ScaleArray" {
					partial, ok := args[1].(PartialValue)
					if !ok || len(partial.Captures) != 1 {
						return nil, fmt.Errorf("expected scaling partial")
					}
					factor := partial.Captures[0]
					return mapArray(run.Context, args[0], result, func(x any) (any, error) {
						return callback.Child.Invoke(run, partial.Target, x, factor)
					})
				}
				return mapArray(run.Context, args[0], result, func(x any) (any, error) {
					return callback.Invoke(run, args[1], x)
				})
			}}, nil
		},
	}
}

func reduceRule(name string, tier Tier, t, f Pattern) CallRule {
	return CallRule{
		Name: name, Tier: tier, Callable: OperatorPattern(OpReduce), Args: Args(Array(t), f),
		Requires: []CallConstraint{{f, Args(t, t), t}},
		Build: func(_ Bindings, kids []*Kernel) (*Kernel, error) {
			child := kids[0]
			return &Kernel{Form: name, Overload: Overload{Result: child.Result}, Call: func(run *Run, _ Value, args []Value) (Value, error) {
				next, stop := arrayReader(run.Context, args[0])
				defer stop()
				var acc Value
				for i := 0; ; i++ {
					if err := run.Context.Err(); err != nil {
						return nil, err
					}
					item, err, ok := next()
					if err != nil {
						return nil, err
					}
					if !ok {
						if i == 0 {
							return nil, fmt.Errorf("cannot reduce an empty Array without an initial value")
						}
						return acc, nil
					}
					x, err := Read(run.Context, item)
					if err != nil {
						return nil, err
					}
					if i == 0 {
						acc = x
						continue
					}
					if tier == TierExact && child.Call == nil {
						acc, err = child.Eval(run, acc, x)
					} else {
						acc, err = child.Invoke(run, args[1], acc, x)
					}
					if err != nil {
						return nil, fmt.Errorf("Array index %d: %w", i, err)
					}
				}
			}}, nil
		},
	}
}

func (c *Checker) builtin(id Op, args []types.Type) (*Kernel, error) {
	n, _ := builtinArity(id)
	if len(args) != n {
		return nil, fmt.Errorf("expected %d arguments, got %d", n, len(args))
	}
	switch id {
	case OpMapEach, OpReduce:
		return nil, fmt.Errorf("expected Array and compatible callback")
	case OpLookup:
		return nil, fmt.Errorf("lookup requires a Map and compatible key")
	case OpZipWith:
		return nil, fmt.Errorf("zipWith requires two Maps with compatible keys, a policy and a callback")
	default:
		return c.reflectCall(id, args[0])
	}
}

func lookupRule() CallRule {
	key, value := Var("K"), Var("V")
	m := Map(key, value)
	return CallRule{
		Name: "lookup", Tier: TierGeneric, Callable: OperatorPattern(OpLookup), Args: Args(m, key),
		Requires: []CallConstraint{{m, Args(key), Option(value)}},
		Build: func(_ Bindings, kids []*Kernel) (*Kernel, error) {
			child := kids[0]
			return &Kernel{Form: "lookup", Overload: Overload{Result: child.Result}, Call: func(r *Run, _ Value, a []Value) (Value, error) {
				return child.Invoke(r, a[0], a[1])
			}}, nil
		},
	}
}

func zipRule() CallRule {
	key, a, b := Var("K"), Var("A"), Var("B")
	f, result := Var("F"), Var("R")
	return CallRule{
		Name: "zipWith", Tier: TierGeneric, Callable: OperatorPattern(OpZipWith),
		Args:     Args(Map(key, a), Map(key, b), Exact(types.StringType), f),
		Requires: []CallConstraint{{f, Args(a, b), result}},
		Build: func(vars Bindings, kids []*Kernel) (*Kernel, error) {
			child := kids[0]
			left, right := types.MapOf(vars["K"], vars["A"]), types.MapOf(vars["K"], vars["B"])
			out := types.MapOf(vars["K"], vars["R"])
			return &Kernel{Form: "map.zipExact", Overload: Overload{Result: out}, Call: func(run *Run, _ Value, values []Value) (Value, error) {
				if values[2] != "exact" {
					return nil, fmt.Errorf("only exact alignment is supported")
				}
				x, err := mapView(left, values[0])
				if err != nil {
					return nil, err
				}
				y, err := mapView(right, values[1])
				if err != nil {
					return nil, err
				}
				return memory.ZipExact(run.Context, x, y, out, func(l, r any) (any, error) {
					return child.Invoke(run, values[3], l, r)
				})
			}}, nil
		},
	}
}

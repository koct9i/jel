package exec

import (
	"fmt"

	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func builtinCallRules() []CallRule {
	return []CallRule{lookupRule(), requireRule(), zipRule(), mapRule(), reduceRule()}
}

func mapRule() CallRule {
	t, f, r := Var("T"), Var("F"), Var("R")
	vector := func(form string, op Op) Implementation {
		return Implementation{Form: form,
			Args:    Args(Array(t), Partial(OperatorPattern(op), Blank(), Exact(types.IntType))),
			Metrics: Metrics{Work: 2, Allocations: 1, Traversals: 1},
			Build:   mapRight,
		}
	}
	return CallRule{
		Name: "MapEach", Tier: TierGeneric, Callable: OperatorPattern(OpMapEach), Args: Args(Array(t), f),
		Requires: []CallConstraint{{f, Args(t), r}},
		Build: func(b Bindings, kids []*Code) (*Code, error) {
			callback := kids[0]
			result := types.ArrayOf(b["R"])
			return &Code{Form: "MapEach", Overload: Overload{Result: result},
				Metrics: Metrics{Work: 3, Allocations: 1, Traversals: 1},
				Call: func(run *Run, _ Value, args []Value) (Value, error) {
					return mapArray(run.Context, args[0], result, func(x any) (any, error) {
						return callback.Invoke(run, args[1], x)
					})
				}}, nil
		},
		Implementations: []Implementation{vector("ScaleArray", OpMul), vector("ShiftArray", OpAdd)},
	}
}

func mapRight(k *Code) CallFunc {
	callback := k.Children[0]
	op := callback.Child
	return func(run *Run, _ Value, args []Value) (Value, error) {
		partial, ok := args[1].(PartialValue)
		if !ok || len(partial.Captures) != 1 {
			return nil, fmt.Errorf("expected a right partial")
		}
		right := partial.Captures[0]
		return mapArray(run.Context, args[0], k.Result, func(x any) (any, error) {
			if op == nil {
				return callback.Invoke(run, partial, x)
			}
			return op.Invoke(run, partial.Target, x, right)
		})
	}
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

// ScaleShift applies two checked operations with their original rounding
// points. Its caller verifies both the signature and capture construction.
func ScaleShift(scale, shift *Code) CallFunc {
	mul, add := scale.Children[0].Child, shift.Children[0].Child
	return func(run *Run, _ Value, args []Value) (Value, error) {
		m, okM := args[1].(PartialValue)
		a, okA := args[2].(PartialValue)
		if !okM || !okA || len(m.Captures) != 1 || len(a.Captures) != 1 {
			return nil, fmt.Errorf("expected two right partials")
		}
		factor, offset := m.Captures[0], a.Captures[0]
		return mapArray(run.Context, args[0], shift.Result, func(x any) (any, error) {
			v, err := mul.Eval(run, x, factor)
			if err != nil {
				return nil, err
			}
			return add.Eval(run, v, offset)
		})
	}
}

func reduceRule() CallRule {
	t, f := Var("T"), Var("F")
	integer := func(form string, op Op) Implementation {
		return Implementation{Form: form, Args: Args(Array(Exact(types.IntType)), OperatorPattern(op)),
			Metrics: Metrics{Work: 2, Traversals: 1},
			Build:   func(k *Code) CallFunc { return reduction(k.Children[0], true) }}
	}
	return CallRule{
		Name: "Reduce", Tier: TierGeneric, Callable: OperatorPattern(OpReduce), Args: Args(Array(t), f),
		Requires: []CallConstraint{{f, Args(t, t), t}},
		Build: func(_ Bindings, kids []*Code) (*Code, error) {
			child := kids[0]
			return &Code{Form: "Reduce", Overload: Overload{Result: child.Result}, Metrics: Metrics{Work: 3, Traversals: 1}, Call: reduction(child, false)}, nil
		},
		Implementations: []Implementation{integer("SumInt", OpAdd), integer("ProductInt", OpMul)},
	}
}

func reduction(child *Code, direct bool) CallFunc {
	return func(run *Run, _ Value, args []Value) (Value, error) {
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
			if direct && child.Call == nil {
				acc, err = child.Eval(run, acc, x)
			} else {
				acc, err = child.Invoke(run, args[1], acc, x)
			}
			if err != nil {
				return nil, fmt.Errorf("Array index %d: %w", i, err)
			}
		}
	}
}

func (c *Checker) builtin(operator Op, args []types.Type) (*Code, error) {
	n := operator.Arity()
	if len(args) != n {
		return nil, fmt.Errorf("expected %d arguments, got %d", n, len(args))
	}
	switch operator {
	case OpMapEach, OpReduce:
		return nil, fmt.Errorf("expected Array and compatible callback")
	case OpLookup:
		return nil, fmt.Errorf("lookup requires a Map and compatible key")
	case OpRequire:
		return nil, fmt.Errorf("require requires a Map and compatible key")
	case OpZipWith:
		return nil, fmt.Errorf("zipWith requires two Maps with compatible keys, a policy and a callback")
	case OpTypeOf, OpDescribe, OpSignature:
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
			return &Code{Form: "lookup", Overload: Overload{Result: child.Result}, Call: func(r *Run, _ Value, a []Value) (Value, error) {
				return child.Invoke(r, a[0], a[1])
			}}, nil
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
			return &Code{Form: "require", Overload: Overload{Result: b["V"]}, Call: func(run *Run, _ Value, args []Value) (Value, error) {
				option, err := lookup.Invoke(run, args[0], args[1])
				if err != nil {
					return nil, err
				}
				value, present := option.(interface{ OptionValue() (any, bool) }).OptionValue()
				if !present {
					return nil, fmt.Errorf("missing Map key %v", args[1])
				}
				return value, nil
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
		Build: func(vars Bindings, kids []*Code) (*Code, error) {
			child := kids[0]
			left, right := types.MapOf(vars["K"], vars["A"]), types.MapOf(vars["K"], vars["B"])
			out := types.MapOf(vars["K"], vars["R"])
			return &Code{Form: "map.zipExact", Metrics: Metrics{Work: 3, Allocations: 3, Traversals: 2}, Overload: Overload{Result: out}, Call: func(run *Run, _ Value, values []Value) (Value, error) {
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

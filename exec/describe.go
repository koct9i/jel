package exec

import (
	"fmt"
	"slices"
	"strings"

	"github.com/koct9i/jel/types"
)

// Truth keeps an undeclared property distinct from a negative assertion.
type Truth uint8

const (
	Unknown Truth = iota
	Proven
	Disproven
)

type Laws struct {
	Commutative, Associative, Pure, MayFail Truth
	Identity                                Value
}

func lawValue(law Truth) Value {
	if law == Unknown {
		return nil
	}
	return law == Proven
}

func (c *Checker) reflectCall(id Op, t types.Type) (*Kernel, error) {
	result := types.TypeType
	var value Value
	switch id {
	case OpTypeOf:
		value = t
	case OpSignature:
		switch f := t.(type) {
		case *types.FunctionType:
			value = f
		case *types.OperatorType:
			op := c.registry.ops[f.ID()]
			if len(op.Overloads) != 1 || len(op.Rules) != 0 || op.Lift != LiftNone || len(c.registry.candidates(t, 2)) != 0 {
				return nil, fmt.Errorf("%s requires specialization", t)
			}
			o := op.Overloads[0]
			value = types.Signature([]types.Type{o.Left, o.Right}, o.Result)
		default:
			return nil, fmt.Errorf("%s requires specialization", t)
		}
	case OpDescribe:
		result = descriptionType
		registry := c.registry
		return &Kernel{Form: id, Overload: Overload{Result: result}, Call: func(_ *Run, _ Value, args []Value) (Value, error) {
			return registry.describe(t, args[0]), nil
		}}, nil
	}
	return &Kernel{Form: id, Overload: Overload{Result: result}, Call: func(*Run, Value, []Value) (Value, error) { return value, nil }}, nil
}

var descriptionType = types.RecordOf(map[string]types.Type{
	"type": types.TypeType, "operator": types.StringType, "overloads": types.ArrayOf(types.TypeType), "rules": types.ArrayOf(types.StringType),
	"signature": types.AnyType, "target": types.AnyType, "slots": types.ArrayOf(types.AnyType),
	"commutative": types.AnyType, "associative": types.AnyType, "pure": types.AnyType, "mayFail": types.AnyType, "identity": types.AnyType,
})

// Describe returns only public type and rule data. It never traverses captures.
func (r Registry) Describe(v interface{ Type() types.Type }) types.Record {
	if r.ops == nil {
		r = defaults
	}
	return r.describe(v.Type(), v)
}
func (r Registry) describe(t types.Type, v Value) types.Record {
	var sig, target Value
	var id Op
	var laws Laws
	slots, overloads, rules := types.Array{}, types.Array{}, types.Array{}
	switch f := t.(type) {
	case *types.OperatorType:
		id = f.ID()
	case *types.FunctionType:
		sig = f
		if fn, ok := v.(FunctionValue); ok && fn.selected != nil {
			id = fn.selected.Op
			laws = fn.selected.Laws
		}
	case *types.PartialType:
		target = f.Target()
		for _, slot := range f.Slots() {
			if slot == types.BlankType {
				slots = append(slots, "_")
			} else {
				slots = append(slots, slot)
			}
		}
	}
	name := ""
	if id != "" {
		name = types.OperatorOf(id).Name()
		op := r.ops[id]
		for _, o := range op.Overloads {
			overloads = append(overloads, types.Signature([]types.Type{o.Left, o.Right}, o.Result))
		}
		for i := range op.Rules {
			rules = append(rules, fmt.Sprintf("parameterized %d", i+1))
		}
		if op.Lift == LiftExact {
			rules = append(rules, "array.exact", "map.exact")
		}
		for key, list := range r.rules {
			if key.id == id {
				for _, rule := range list {
					rules = append(rules, rule.Name)
					for _, impl := range rule.Implementations {
						rules = append(rules, impl.Form)
					}
				}
			}
		}
		slices.SortFunc(rules, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	}
	return types.Record{"type": t, "operator": name, "signature": sig, "target": target, "slots": slots, "overloads": overloads, "rules": rules,
		"commutative": lawValue(laws.Commutative), "associative": lawValue(laws.Associative), "pure": lawValue(laws.Pure), "mayFail": lawValue(laws.MayFail), "identity": laws.Identity}
}

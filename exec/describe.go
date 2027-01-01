package exec

import (
	"fmt"
	"slices"
	"strings"

	"github.com/koct9i/jel/types"
)

func lawValue(law Truth) Value {
	if law == Unknown {
		return nil
	}
	return law == Proven
}

func (c *Checker) reflectCall(operator Op, t types.Type) (*Code, error) {
	result := types.TypeType
	var value Value
	switch operator {
	case OpSignature:
		switch f := t.(type) {
		case *types.FunctionType:
			value = f
		case *types.OperatorType:
			op := c.registry.ops[f]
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
		return &Code{Form: operator.Source(), Overload: Overload{Result: result}, Call: func(_ *Run, _ Value, args []Value) (Value, error) {
			return registry.describe(t, args[0]), nil
		}}, nil
	}
	return &Code{Form: operator.Source(), Overload: Overload{Result: result}, Call: func(*Run, Value, []Value) (Value, error) { return value, nil }}, nil
}

// TypeOf reflects the selected argument schema without inspecting collection
// contents. Its argument is evaluated by the caller before invocation.
func bindTypeOf(signature *types.FunctionType) (Intrinsic, bool, error) {
	params := signature.Parameters()
	if len(params) != 1 || !signature.Result().Equal(types.TypeType) {
		return Intrinsic{}, false, fmt.Errorf("TypeOf requires one argument and a type result")
	}
	return Intrinsic{Name: "TypeOf", Function: FunctionValue{
		Signature: signature,
		Apply: func(*Run, Value, []Value) (Value, error) {
			return params[0], nil
		},
	}}, true, nil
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
	var operator Op
	var laws Laws
	slots, overloads, rules := types.Array{}, types.Array{}, types.Array{}
	switch f := t.(type) {
	case *types.OperatorType:
		operator = f
	case *types.FunctionType:
		sig = f
		if fn, ok := v.(FunctionValue); ok {
			for op, definition := range r.ops {
				for _, overload := range definition.Overloads {
					if fn.IntrinsicName() == op.Name() && types.Signature([]types.Type{overload.Left, overload.Right}, overload.Result).Equal(f) {
						operator, laws = op, overload.Laws
					}
				}
			}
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
	if operator != nil {
		name = operator.Name()
		op := r.ops[operator]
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
			if key.op == operator {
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

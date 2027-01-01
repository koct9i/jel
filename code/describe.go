package code

import (
	"fmt"
	"slices"
	"strings"

	valueimpl "github.com/koct9i/jel/code/value"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func lawValue(law Truth) lang.Value {
	if law == Unknown {
		return nil
	}
	return law == Proven
}

func (c *Checker) reflectCall(operator lang.Op, t types.Type) (*Binding, error) {
	name := map[lang.Op]string{lang.OpDescribe: "jel.code.describe.v1", lang.OpSignature: "jel.code.signature.v1"}[operator]
	result := types.TypeType
	var value lang.Value
	switch operator {
	case lang.OpSignature:
		switch f := t.(type) {
		case *types.FuncType:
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
	case lang.OpDescribe:
		result = valueimpl.DescriptionType
		registry := c.registry
		return &Binding{Form: operator.Source(), Name: name, Factory: true, Result: result, Apply: func(_ *lang.Run, _ lang.Value, args []lang.Value) (lang.Value, error) {
			return registry.describe(t, args[0]), nil
		}}, nil
	}
	return &Binding{Form: operator.Source(), Name: name, Factory: true, Result: result, Apply: func(*lang.Run, lang.Value, []lang.Value) (lang.Value, error) { return value, nil }}, nil
}

// Describe returns only public type and rule data. It never traverses captures.
func (r Registry) Describe(v interface{ Type() types.Type }) types.Record {
	if r.ops == nil {
		r = defaults
	}
	return r.describe(v.Type(), v)
}
func (r Registry) describe(t types.Type, v lang.Value) types.Record {
	var sig, target lang.Value
	var operator lang.Op
	var laws Laws
	slots, overloads, rules := types.List{}, types.List{}, types.List{}
	switch f := t.(type) {
	case *types.OperatorType:
		operator = f
	case *types.FuncType:
		sig = f
		if fn, ok := v.(lang.FuncValue); ok {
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
			rules = append(rules, "list.exact", "map.exact")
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

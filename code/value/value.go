// Package value implements checked conversions, Opt calls, reflection and Tuple access.
package value

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// castPossible checks compatible representation-preserving changes.
// Optional wrapping is selected separately by conversionFor.
func castPossible(source, target types.Type) bool {
	if source.AssignableTo(target) || target.AssignableTo(source) {
		return true
	}
	if source.Kind() == types.KindUnion {
		return slices.ContainsFunc(source.Args(), func(item types.Type) bool { return castPossible(item, target) })
	}
	if target.Kind() == types.KindUnion {
		return slices.ContainsFunc(target.Args(), func(item types.Type) bool { return castPossible(source, item) })
	}
	if source.Kind() != target.Kind() {
		return false
	}
	switch source.Kind() {
	case types.KindList, types.KindBag, types.KindOpt:
		return castPossible(source.Element(), target.Element())
	case types.KindTuple:
		return slices.EqualFunc(source.Args(), target.Args(), castPossible)
	case types.KindRecord:
		left, right := source.Fields(), target.Fields()
		if len(left) != len(right) {
			return false
		}
		for name, from := range left {
			to, ok := right[name]
			if !ok || !castPossible(from, to) {
				return false
			}
		}
		return true
	case types.KindMap:
		return source.Key().Equal(target.Key()) && castPossible(source.Value(), target.Value())
	}
	return false
}

func bindCast(signature *types.FuncType) (lang.Intrinsic, bool, error) {
	params, target := signature.Parameters(), signature.Result()
	if len(params) != 1 {
		return lang.Intrinsic{}, false, fmt.Errorf("Cast requires one argument")
	}
	convert, err := conversionFor(params[0], target)
	if err != nil {
		return lang.Intrinsic{}, false, err
	}
	return lang.Intrinsic{Name: "Cast", Func: lang.FuncValue{Signature: signature, Apply: func(run *lang.Run, _ any, args []any) (any, error) {
		value, err := lang.Read(run.Context, args[0])
		if err != nil {
			return nil, err
		}
		result, err := convert(value)
		if err != nil {
			return nil, fmt.Errorf("cast to %s: %w", target, err)
		}
		return result, nil
	}}}, true, nil
}

func bindTupleAt(signature *types.FuncType) (lang.Intrinsic, bool, error) {
	params, result := signature.Parameters(), signature.Result()
	if len(params) != 2 || params[0].Kind() != types.KindTuple || !params[1].Equal(types.IntType) {
		return lang.Intrinsic{}, false, fmt.Errorf("TupleAt requires a tuple and an int")
	}
	items := params[0].Args()
	if !slices.ContainsFunc(items, result.Equal) {
		return lang.Intrinsic{}, false, fmt.Errorf("%s has no element of type %s", params[0], result)
	}
	return lang.Intrinsic{Name: "TupleAt", Func: lang.FuncValue{Signature: signature, Apply: func(run *lang.Run, _ any, args []any) (any, error) {
		tuple, ok := args[0].(types.Tuple)
		if !ok {
			return nil, fmt.Errorf("expected tuple, got %T", args[0])
		}
		index, ok := args[1].(int64)
		if !ok || index < 0 || index >= int64(len(items)) || index >= int64(len(tuple)) {
			return nil, fmt.Errorf("tuple index out of range")
		}
		if !items[index].Equal(result) {
			return nil, fmt.Errorf("tuple element %d has type %s, expected %s", index, items[index], result)
		}
		return lang.Read(run.Context, tuple[index])
	}}}, true, nil
}

// TypeOf reflects the selected argument schema without inspecting collection
// contents. Its argument is evaluated by the caller before invocation.
func bindTypeOf(signature *types.FuncType) (lang.Intrinsic, bool, error) {
	params := signature.Parameters()
	if len(params) != 1 || !signature.Result().Equal(types.TypeType) {
		return lang.Intrinsic{}, false, fmt.Errorf("TypeOf requires one argument and a type result")
	}
	return lang.Intrinsic{Name: "TypeOf", Func: lang.FuncValue{
		Signature: signature,
		Apply: func(*lang.Run, any, []any) (any, error) {
			return params[0], nil
		},
	}}, true, nil
}

var DescriptionType = types.RecordOf(map[string]types.Type{
	"type": types.TypeType, "operator": types.StrType, "overloads": types.ListOf(types.TypeType), "rules": types.ListOf(types.StrType),
	"signature": types.AnyType, "target": types.AnyType, "slots": types.ListOf(types.AnyType),
	"commutative": types.AnyType, "associative": types.AnyType, "pure": types.AnyType, "mayFail": types.AnyType, "identity": types.AnyType,
})

// BindIntrinsic resolves the complete signature of a value intrinsic.
func BindIntrinsic(name string, signature *types.FuncType) (lang.Intrinsic, bool, error) {
	switch name {
	case "Opt":
		params := signature.Parameters()
		if len(params) != 1 || !signature.Result().Equal(types.OptOf(params[0])) {
			return lang.Intrinsic{}, false, fmt.Errorf("Opt requires one argument and its optional result")
		}
		apply, err := Opt(params[0])
		return lang.Intrinsic{Name: name, Func: lang.FuncValue{Signature: signature, Apply: apply}}, true, err
	case "jel.guard.optPresent.v1":
		params := signature.Parameters()
		if len(params) != 1 || params[0].Kind() != types.KindOpt || !signature.Result().Equal(types.BoolType) {
			return lang.Intrinsic{}, false, fmt.Errorf("optional presence predicate requires one Opt and a Bool result")
		}
		return lang.Intrinsic{Name: name, Func: lang.FuncValue{Signature: signature, Apply: optPresent}}, true, nil
	case "Cast":
		return bindCast(signature)
	case "TypeOf":
		return bindTypeOf(signature)
	case "TupleAt":
		return bindTupleAt(signature)
	case "jel.guard.nativeInt.v1":
		if !signature.Result().Equal(types.BoolType) {
			return lang.Intrinsic{}, false, fmt.Errorf("native capture predicate requires a bool result")
		}
		return lang.Intrinsic{Name: name, Func: lang.FuncValue{Signature: signature, Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
			for _, value := range args {
				if partial, ok := value.(lang.PartialValue); ok {
					if len(partial.Captures) != 1 {
						return false, nil
					}
					value = partial.Captures[0]
				}
				if _, ok := value.(int64); !ok {
					return false, nil
				}
			}
			return true, nil
		}}}, true, nil
	}
	return lang.Intrinsic{}, false, nil
}

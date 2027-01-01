package value

import (
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/types"
)

type conversion func(any) (any, error)

// conversionFor selects a checked representation change without evaluating data.
func conversionFor(source, target types.Type) (conversion, error) {
	if opt, ok := target.(*types.OptType); ok && source.Kind() != types.KindNone &&
		(source.Equal(opt.Element()) || !source.AssignableTo(target)) && castPossible(source, opt.Element()) {
		// Existing optional values narrow in place. An optional matching the
		// nested payload type is wrapped to preserve the extra presence layer.
		if source.Kind() != types.KindOpt || source.AssignableTo(opt.Element()) || !castPossible(source, target) {
			dynamic := source.Kind() == types.KindAny || source.Kind() == types.KindUnion
			return func(value any) (any, error) {
				if dynamic && target.Validate(value) == nil {
					return value, nil
				}
				if err := opt.Element().Validate(value); err != nil {
					return nil, err
				}
				return store.Some(value), nil
			}, nil
		}
	}
	if !castPossible(source, target) {
		return nil, fmt.Errorf("cannot cast %s to %s", source, target)
	}
	return func(value any) (any, error) { return value, target.Validate(value) }, nil
}

// Opt constructs the same value as opt<Source>(argument).
func Opt(source types.Type) (lang.CallFunc, error) {
	convert, err := conversionFor(source, types.OptOf(source))
	if err != nil {
		return nil, err
	}
	return func(run *lang.Run, _ any, args []any) (any, error) {
		value, err := lang.Read(run.Context, args[0])
		if err != nil {
			return nil, err
		}
		return convert(value)
	}, nil
}

// CallOpt unwraps one presence layer, using an already evaluated default when
// supplied. Source calls lower lazy defaults to a guard around strict unwrapping.
func CallOpt(run *lang.Run, callee any, args []any) (any, error) {
	opt, ok := callee.(types.OptView)
	if !ok {
		return nil, fmt.Errorf("expected Opt, got %T", callee)
	}
	if value, present := opt.OptValue(); present {
		return lang.Read(run.Context, value)
	}
	if len(args) == 1 {
		return lang.Read(run.Context, args[0])
	}
	return nil, fmt.Errorf("cannot unwrap none without a default")
}

func optPresent(_ *lang.Run, _ any, args []any) (any, error) {
	opt, ok := args[0].(types.OptView)
	if !ok {
		return nil, fmt.Errorf("expected Opt, got %T", args[0])
	}
	_, present := opt.OptValue()
	return present, nil
}

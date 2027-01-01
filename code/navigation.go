package code

import (
	"fmt"

	"github.com/koct9i/jel/code/collection"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// LookupField binds a Record field, optionally projected over a collection.
func LookupField(base types.Type, name string) (lang.FuncValue, error) {
	if err := base.Check(); err != nil {
		return lang.FuncValue{}, err
	}
	item, many := lang.ItemType(base)
	if !many {
		item = base
	}
	field := item.Field(name)
	if !field.Valid() {
		return lang.FuncValue{}, fmt.Errorf("%s has no field %q", item, name)
	}
	get := collection.Field(name)
	if !many {
		return unary(base, field, get), nil
	}
	result := collection.ProjectedType(base, field)
	return unary(base, result, collection.ProjectField(name, result)), nil
}

// The second type describes the callback result in the item context.
func lookupTransform(op lang.Op, base, body types.Type) (lang.FuncValue, error) {
	if _, ok := lang.ItemType(base); !ok {
		return lang.FuncValue{}, fmt.Errorf("%s requires a list or map, got %s", operatorLabel(op), base)
	}
	if op == lang.OpFilter {
		if !body.Equal(types.BoolType) {
			return lang.FuncValue{}, fmt.Errorf("predicate must be bool, got %s", body)
		}
		return binary(base, body, base, collection.Contextual(base, true)), nil
	}
	result := collection.ProjectedType(base, body)
	return binary(base, body, result, collection.Contextual(result, false)), nil
}

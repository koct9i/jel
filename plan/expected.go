package plan

import (
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func construction(e expr.Expr) bool {
	switch e.(type) {
	case *expr.ListExpr, *expr.TupleExpr, *expr.RecordExpr, *expr.MapExpr:
		return true
	}
	return false
}

func callParameters(target types.Type) []types.Type {
	switch typ := target.(type) {
	case *types.FuncType:
		return typ.Parameters()
	case *types.MapType:
		return []types.Type{typ.Key()}
	case *types.PartialType:
		params, slots := callParameters(typ.Target()), typ.Slots()
		if len(params) != len(slots) {
			return nil
		}
		var inputs []types.Type
		for i, slot := range slots {
			if slot == types.BlankType {
				inputs = append(inputs, params[i])
			}
		}
		return inputs
	}
	return nil
}

func (c *compilation) parameterHints(e expr.Expr) []types.Type {
	switch n := e.(type) {
	case *expr.Func:
		var params []types.Type
		for _, sym := range c.state(n).symbols {
			params = append(params, sym.typ)
		}
		return params
	case *expr.Ref:
		if pending := c.state(n).sym.pending; pending != nil {
			return c.parameterHints(pending)
		}
	}
	return nil
}

// childTypes maps a constructor's schema to Children order. Matching is exact
// in shape; expected types do not add fields or change tuple arity.
func childTypes(e expr.Expr, want types.Type) ([]types.Type, bool, error) {
	var result []types.Type
	switch n := e.(type) {
	case *expr.ListExpr:
		if want.Kind() != types.KindList {
			return nil, false, nil
		}
		for range n.Items {
			result = append(result, want.Element())
		}
	case *expr.TupleExpr:
		if want.Kind() != types.KindTuple {
			return nil, false, nil
		}
		result = want.Args()
		if len(result) != len(n.Items) {
			return nil, true, fmt.Errorf("tuple expects %d items, got %d", len(result), len(n.Items))
		}
	case *expr.RecordExpr:
		if want.Kind() != types.KindRecord {
			return nil, false, nil
		}
		fields := want.Fields()
		for _, name := range sortedKeys(fields) {
			if _, exists := n.Fields[name]; !exists {
				return nil, true, fmt.Errorf("missing field %q", name)
			}
		}
		for _, name := range sortedKeys(n.Fields) {
			typ, exists := fields[name]
			if !exists {
				return nil, true, fmt.Errorf("unexpected field %q", name)
			}
			result = append(result, typ)
		}
	case *expr.MapExpr:
		if want.Kind() != types.KindMap {
			return nil, false, nil
		}
		for range n.Entries {
			result = append(result, want.Key(), want.Value())
		}
	default:
		return nil, false, nil
	}
	return result, true, nil
}

func childLabel(e expr.Expr, index int) string {
	switch n := e.(type) {
	case *expr.RecordExpr:
		return fmt.Sprintf("field %q", sortedKeys(n.Fields)[index])
	case *expr.MapExpr:
		part := "key"
		if index%2 != 0 {
			part = "value"
		}
		return fmt.Sprintf("map entry %d %s", index/2+1, part)
	default:
		return fmt.Sprintf("item %d", index+1)
	}
}

func (c *compilation) checkConstruction(e expr.Expr) (types.Type, error) {
	a := c.state(e)
	children := expr.Children(e)
	a.views = make([]*lang.Implementation, len(children))
	actual := make([]types.Type, len(children))
	var expected []types.Type
	if a.expected != nil {
		var err error
		expected, _, err = childTypes(e, a.expected)
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", e.Origin(), err)
		}
	}
	for i, child := range children {
		var err error
		if a.expected != nil {
			a.views[i], err = c.ascribe(child, expected[i])
		} else {
			actual[i], err = c.check(child)
		}
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %s: %w", e.Origin(), childLabel(e, i), err)
		}
	}
	if a.expected != nil {
		return a.expected, nil
	}
	return constructionType(e, actual)
}

// constructionType derives the schema recoverable from the children alone.
// Checking and lowering share this rule so executable syntax only needs type
// evidence when its checked schema cannot be reconstructed after loading.
func constructionType(e expr.Expr, actual []types.Type) (types.Type, error) {
	switch n := e.(type) {
	case *expr.ListExpr:
		element := types.AnyType
		for i, typ := range actual {
			if i == 0 {
				element = typ
			} else if !element.Equal(typ) {
				element = types.AnyType
			}
		}
		return types.ListOf(element), nil
	case *expr.TupleExpr:
		return types.TupleOf(actual...), nil
	case *expr.RecordExpr:
		fields := make(map[string]types.Type, len(n.Fields))
		for i, name := range sortedKeys(n.Fields) {
			fields[name] = actual[i]
		}
		return types.RecordOf(fields), nil
	case *expr.MapExpr:
		if len(actual) == 0 {
			return types.InvalidType, fmt.Errorf("%s: an empty map needs a type annotation", n.Origin())
		}
		key, value := actual[0], actual[1]
		for i := 2; i < len(actual); i += 2 {
			if !key.Equal(actual[i]) {
				return types.InvalidType, fmt.Errorf("%s: map keys have different types %s and %s", n.Origin(), key, actual[i])
			}
			if !value.Equal(actual[i+1]) {
				value = types.AnyType
			}
		}
		schema := types.MapOf(key, value)
		if err := schema.Check(); err != nil {
			return types.InvalidType, fmt.Errorf("%s: map schema: %w", n.Origin(), err)
		}
		return schema, nil
	}
	panic("unknown construction")
}

// explicitType preserves inferred contracts in executable JSON.
func (c *compilation) explicitType(e expr.Expr, want types.Type) (expr.Expr, error) {
	if existing, ok := e.(*expr.Ascription); ok && existing.TypeExpr.Resolved().Equal(want) {
		return e, nil
	}
	typ, err := c.typeSyntax(want, e.Origin())
	if err != nil {
		return nil, err
	}
	out := typed(&expr.Ascription{Expr: e, TypeExpr: typ}, want)
	out.SetOrigin(e.Origin())
	out.SetOriginal(e.Original())
	out.SetMetrics(e.Metrics())
	return out, nil
}

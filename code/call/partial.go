package call

import (
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Input routes a partial capture or invocation argument.
type Input struct {
	Captured bool
	Index    int
}

// Partial applies a precomputed argument route to the current target and captures.
func Partial(p *types.PartialType, route []Input, invoke Invoke) lang.CallFunc {
	return func(run *lang.Run, callee any, args []any) (any, error) {
		var captures []any
		for schema := p; schema != nil; schema, _ = schema.Target().(*types.PartialType) {
			v, ok := callee.(lang.PartialValue)
			if !ok || v.Schema == nil || !schema.Equal(v.Schema) {
				return nil, fmt.Errorf("invalid %s value", schema)
			}
			if schema == p && schema.Target().Kind() != types.KindPartial {
				captures = v.Captures
			} else {
				captures = append(captures, v.Captures...)
			}
			callee = v.Target
		}
		if len(captures)+len(args) != len(route) {
			return nil, fmt.Errorf("invalid capture count for %s", p)
		}
		values := make([]any, len(route))
		for i, src := range route {
			if src.Captured {
				values[i] = captures[src.Index]
			} else {
				values[i] = args[src.Index]
			}
		}
		return invoke(run, callee, values...)
	}
}

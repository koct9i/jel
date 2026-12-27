package expr

import (
	"fmt"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

// A failed covered operation must report its own position.
type locatedError struct{ err error }

func (e locatedError) Error() string { return e.err.Error() }
func (e locatedError) Unwrap() error { return e.err }

func atInner(m Match, fn exec.CallFunc) exec.CallFunc {
	pos := m.Covered[1].Origin()
	return func(run *exec.Run, callee Value, args []Value) (Value, error) {
		v, err := fn(run, callee, args)
		if err != nil {
			return nil, locatedError{fmt.Errorf("%s: %w", pos, err)}
		}
		return v, nil
	}
}

func builtinRewrites() []RewriteRule {
	right := func(op exec.Op) Pattern {
		return Pattern{Type: exec.Partial(exec.OperatorPattern(op), exec.Blank(), exec.Exact(types.IntType))}
	}
	floats := exec.Array(exec.Exact(types.FloatType))
	scale := Pattern{Op: exec.OpMapEach, Type: floats, Args: []Pattern{{Type: floats}, right(exec.OpMul)}}
	vector := exec.Metrics{Work: 3, Allocations: 1, Traversals: 1}
	return []RewriteRule{{
		Name: "ScaleShift", Metrics: vector,
		Pattern: Pattern{Op: exec.OpMapEach, Type: floats, Args: []Pattern{scale, right(exec.OpAdd)}},
		When: func(m Match) bool {
			return simplePartial(m.Inputs[1]) && simplePartial(m.Inputs[2]) &&
				exec.CanScaleShift(m.Covered[1].info().kernel, m.Covered[0].info().kernel)
		},
		guard: captureGuard,
		Build: func(m Match) (exec.CallFunc, error) {
			fn := exec.ScaleShift(m.Covered[1].Kernel(), m.Covered[0].Kernel())
			return atInner(m, fn), nil
		},
	}, {
		Name: "array.compare", Metrics: vector,
		Pattern: Pattern{Form: "array.left", Args: []Pattern{
			{Form: "array.left", Args: []Pattern{{}, {}}}, {},
		}},
		When: func(m Match) bool {
			switch m.Inputs[2].(type) {
			case *Integer, *Number, *Boolean, *String, *Null:
				return exec.CanFuseArrayComparison(m.Covered[1].info().kernel, m.Covered[0].info().kernel)
			}
			return false
		},
		Build: func(m Match) (exec.CallFunc, error) {
			fn := exec.FuseArrayComparison(m.Covered[1].Kernel(), m.Covered[0].Kernel())
			return atInner(m, fn), nil
		},
	}}
}

// Only move a callback whose construction cannot execute arbitrary code.
func simplePartial(e Expr) bool {
	switch n := e.(type) {
	case *Ref:
		return true
	case *Call:
		if _, ok := n.Callee.(*OperatorRef); !ok || len(n.Args) != 2 {
			return false
		}
		switch n.Args[1].(type) {
		case *Integer, *Ref:
			return true
		}
	}
	return false
}

// An Int reference may name a stored scalar. Check the representation
// without reading it. In that case keep both original passes so that the
// offset is fetched only after the entire first traversal succeeds.
type callGuard struct {
	safe     func(*frame) bool
	fallback Expr
}

func captureGuard(m Match, fused *Call) *callGuard {
	var symbols []*symbol
	for _, input := range m.Inputs[1:] {
		if call, ok := input.(*Call); ok {
			input = call.Args[1]
		}
		if ref, ok := input.(*Ref); ok {
			symbols = append(symbols, ref.sym)
		}
	}
	if len(symbols) == 0 {
		return nil
	}
	// Use the very same emitted inputs in both paths, including any
	// provider implementations prepared for those inputs after emission.
	scale := m.Covered[1].(*Call)
	first := rebuild(scale, []Expr{scale.Callee, fused.Args[0], fused.Args[1]})
	second := rebuild(m.Covered[0], []Expr{fused.Callee, first, fused.Args[2]})
	safe := func(f *frame) bool {
		for _, sym := range symbols {
			slot := f
			for slot != nil && slot.sym != sym {
				slot = slot.parent
			}
			if slot == nil {
				return false
			}
			value := slot.value
			if p, ok := value.(exec.PartialValue); ok {
				if len(p.Captures) != 1 {
					return false
				}
				value = p.Captures[0]
			}
			if _, ok := value.(int64); !ok {
				return false
			}
		}
		return true
	}
	return &callGuard{safe: safe, fallback: second}
}

// Package exec resolves Jel operations against runtime types. Executors are
// immutable and safe to share across concurrent evaluations.
package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Executor binds a result schema and implementation to a checked operation.
type Executor struct {
	code   *Code
	result types.Type
	arity  int
	run    func(context.Context, []any) (any, error)
}

func (e *Executor) Type() types.Type { return e.result }

// Eval applies the selected implementation to values of the declared types.
// Ordinary operands use the host representations accepted by types.Type.Validate.
// For @and and @or the right operand may be a deferred func() (any, error).
// For [] and .() supply a func(any) (any, error) as the second operand.
// Its argument is the current item and its result has the second lookup type.
func (e *Executor) Eval(ctx context.Context, args ...any) (any, error) {
	return e.EvalRun(&Run{Context: ctx}, args...)
}

// EvalRun executes within an existing evaluation, including nested callbacks.
func (e *Executor) EvalRun(run *Run, args ...any) (any, error) {
	if len(args) != e.arity {
		return nil, fmt.Errorf("expected %d operands, got %d", e.arity, len(args))
	}
	if e.code != nil {
		return e.code.Invoke(run, OperatorValue{Op: e.code.Op}, args...)
	}
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	v, err := e.run(run.Context, args)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func unary(result types.Type, fn func(context.Context, any) (any, error)) *Executor {
	return &Executor{result: result, arity: 1, run: func(ctx context.Context, args []any) (any, error) {
		x, err := Read(ctx, args[0])
		if err != nil {
			return nil, err
		}
		return fn(ctx, x)
	}}
}

func binary(result types.Type, fn func(context.Context, any, any) (any, error)) *Executor {
	return &Executor{result: result, arity: 2, run: func(ctx context.Context, args []any) (any, error) {
		left, err := Read(ctx, args[0])
		if err != nil {
			return nil, err
		}
		right, err := Read(ctx, args[1])
		if err != nil {
			return nil, err
		}
		return fn(ctx, left, right)
	}}
}

// Lookup selects an implementation by operator and operand schemas.
// Use @not, @and and @or for logical expressions. For [] and .() use
// the collection type and the type of the per-item expression. Resolve
// field selection separately with LookupField.
func Lookup(op Op, args ...types.Type) (*Executor, error) {
	return Registry{}.Lookup(op, args...)
}

// Lookup uses the registry for eager binary operations. Contextual, unary
// and short-circuit expressions keep their own evaluation contracts.
func (r Registry) Lookup(op Op, args ...types.Type) (*Executor, error) {
	if r.ops == nil {
		r = defaults
	}
	for _, t := range args {
		if err := t.Check(); err != nil {
			return nil, err
		}
	}
	switch len(args) {
	case 1:
		return lookupUnary(op, args[0])
	case 2:
		switch op {
		case lang.OpAnd, lang.OpOr:
			return lookupLogical(op, args[0], args[1])
		case lang.OpFilter, lang.OpProject:
			return lookupTransform(op, args[0], args[1])
		default:
			k, err := r.Resolve(op, args...)
			if err != nil {
				return nil, err
			}
			return &Executor{code: k, result: k.Result, arity: 2}, nil
		}
	default:
		return nil, fmt.Errorf("unsupported %s with %d operands", operatorLabel(op), len(args))
	}
}

func lookupUnary(op Op, operand types.Type) (*Executor, error) {
	item, array := arrayOperand(operand)
	// Preserve the default element types for -[] and not [].
	if array && item.Equal(types.NeverType) {
		switch op {
		case OpSub:
			item = types.IntType
		case lang.OpNot:
			item = types.BoolType
		}
	}
	apply, ok := unaryOps[unarySignature{op, item.Kind()}]
	if !ok {
		return nil, fmt.Errorf("unsupported %s %s", operatorLabel(op), operand)
	}
	if array {
		result := types.ArrayOf(item)
		return unary(result, func(ctx context.Context, src any) (any, error) {
			return mapArray(ctx, src, result, apply)
		}), nil
	}
	return unary(item, func(_ context.Context, x any) (any, error) {
		return apply(x)
	}), nil
}

// Code returns an inspection copy, or nil for non-binary executors.
func (e *Executor) Code() *Code { return e.code.Clone() }

// Plan returns an executor for this provider without changing the local
// executor. A failure during evaluation is never retried locally.
func (e *Executor) Plan(p Provider) (*Executor, error) {
	if e.code == nil {
		return e, nil
	}
	k, err := e.code.Plan(p, nil)
	if err != nil {
		return nil, err
	}
	planned := *e
	planned.code = k
	return &planned, nil
}

// Package call implements callable application, partial captures and kernel composition.
package call

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Invoke applies checked native code to a callable and its positional inputs.
type Invoke func(*lang.Run, any, ...any) (any, error)

// Invocation adapts a kernel whose callable is its explicit first parameter.
func Invocation(fn lang.FuncValue) Invoke {
	return func(run *lang.Run, target any, args ...any) (any, error) {
		return fn.Apply(run, fn, append([]any{target}, args...))
	}
}

// Kernel adapts an application to the explicit callable-first convention.
func Kernel(signature *types.FuncType, apply lang.CallFunc) lang.FuncValue {
	return New(signature, func(run *lang.Run, values []any) (any, error) {
		return apply(run, values[0], values[1:])
	})
}

// New packages a checked operation with its invocation boundary.
func New(signature *types.FuncType, apply func(*lang.Run, []any) (any, error)) lang.FuncValue {
	arity := len(signature.Parameters())
	return lang.FuncValue{Signature: signature, Apply: func(run *lang.Run, _ any, args []any) (any, error) {
		if len(args) != arity {
			return nil, fmt.Errorf("expected %d operands, got %d", arity, len(args))
		}
		if err := run.Context.Err(); err != nil {
			return nil, err
		}
		return apply(run, args)
	}}
}

// Unary reads its operand once before applying the operation.
func Unary(fn func(context.Context, any) (any, error)) func(*lang.Run, []any) (any, error) {
	return func(run *lang.Run, args []any) (any, error) {
		x, err := lang.Read(run.Context, args[0])
		if err != nil {
			return nil, err
		}
		return fn(run.Context, x)
	}
}

// Binary reads its operands from left to right before applying the operation.
func Binary(fn func(context.Context, any, any) (any, error)) func(*lang.Run, []any) (any, error) {
	return BinaryRun(func(run *lang.Run, left, right any) (any, error) {
		return fn(run.Context, left, right)
	})
}

// BinaryRun preserves the invocation's Run while reading eager operands.
func BinaryRun(fn func(*lang.Run, any, any) (any, error)) func(*lang.Run, []any) (any, error) {
	return func(run *lang.Run, args []any) (any, error) {
		left, err := lang.Read(run.Context, args[0])
		if err != nil {
			return nil, err
		}
		right, err := lang.Read(run.Context, args[1])
		if err != nil {
			return nil, err
		}
		return fn(run, left, right)
	}
}

// Func invokes a first-class function value.
func Func(run *lang.Run, callee any, args []any) (any, error) {
	fn, ok := callee.(lang.FuncValue)
	if !ok || fn.Apply == nil {
		return nil, fmt.Errorf("expected function, got %T", callee)
	}
	return fn.Apply(run, callee, args)
}

// Syntax adapts deferred expression bodies and removes the explicit null callable.
func Syntax(output *types.FuncType, form string, fn lang.FuncValue) lang.FuncValue {
	return lang.FuncValue{Signature: output, Apply: func(run *lang.Run, _ any, values []any) (any, error) {
		args := values[1:]
		if form == "and" || form == "or" {
			body := args[1].(lang.FuncValue)
			return fn.Apply(run, fn, []any{args[0], func() (any, error) { return body.Apply(run, body, nil) }})
		}
		if form == "[]" || form == ".()" {
			body := args[1].(lang.FuncValue)
			return fn.Apply(run, fn, []any{args[0], func(value any) (any, error) { return body.Apply(run, body, []any{value}) }})
		}
		return fn.Apply(run, fn, args)
	}}
}

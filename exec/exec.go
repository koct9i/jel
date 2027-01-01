// Package exec evaluates checked kernels and function values supplied by code.
package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Executor applies an immutable implementation to invocation-local arguments.
type Executor struct {
	fn     lang.FuncValue
	native *code.Code
	arity  int
}

// New creates an executor for an already checked first-class function.
func New(fn lang.FuncValue) (*Executor, error) {
	if fn.Signature == nil || fn.Apply == nil {
		return nil, fmt.Errorf("expected a prepared function")
	}
	if err := fn.Signature.Check(); err != nil {
		return nil, err
	}
	return newExecutor(fn, nil), nil
}

func newExecutor(fn lang.FuncValue, native *code.Code) *Executor {
	return &Executor{fn: fn, native: native, arity: len(fn.Signature.Parameters())}
}

func (e *Executor) Type() types.Type { return e.fn.Signature.Result() }
func (e *Executor) Code() *code.Code { return e.native.Clone() }

// Eval uses the supplied context for this invocation and its nested callbacks.
func (e *Executor) Eval(ctx context.Context, args ...any) (any, error) {
	return e.EvalRun(&lang.Run{Context: ctx}, args...)
}

// EvalRun shares the current invocation context with the function and callbacks.
func (e *Executor) EvalRun(run *lang.Run, args ...any) (any, error) {
	if len(args) != e.arity {
		return nil, fmt.Errorf("expected %d operands, got %d", e.arity, len(args))
	}
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	return e.fn.Apply(run, e.fn, args)
}

// Lookup resolves an operation using the builtin code registry.
func Lookup(op lang.Op, args ...types.Type) (*Executor, error) {
	return LookupWith(code.Registry{}, op, args...)
}

// LookupWith resolves an operation using a supplied immutable code registry.
func LookupWith(registry code.Registry, op lang.Op, args ...types.Type) (*Executor, error) {
	k, err := registry.Lookup(op, args...)
	if err != nil {
		return nil, err
	}
	return newExecutor(k.Func(), k.Code()), nil
}

// LookupField resolves a checked field access, including collection projection.
func LookupField(base types.Type, name string) (*Executor, error) {
	k, err := code.LookupField(base, name)
	if err != nil {
		return nil, err
	}
	return newExecutor(k.Func(), k.Code()), nil
}

// Package exec prepares and evaluates executable expressions and function values.
package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Executor applies an immutable implementation to invocation-local arguments.
type Executor struct {
	fn    lang.FuncValue
	arity int
}

// New creates an executor for an already checked first-class function.
func New(fn lang.FuncValue) (*Executor, error) {
	if fn.Signature == nil || fn.Apply == nil {
		return nil, fmt.Errorf("expected a prepared function")
	}
	if err := fn.Signature.Check(); err != nil {
		return nil, err
	}
	return &Executor{fn: fn, arity: len(fn.Signature.Parameters())}, nil
}

func (e *Executor) Type() types.Type { return e.fn.Signature.Result() }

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

// LookupWith binds a function through a supplied resolver before execution.
func LookupWith(registry interface {
	Lookup(lang.Op, ...types.Type) (lang.FuncValue, error)
}, op lang.Op, args ...types.Type) (*Executor, error) {
	fn, err := registry.Lookup(op, args...)
	if err != nil {
		return nil, err
	}
	return New(fn)
}

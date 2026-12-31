// Package lang defines Jel operations and shared expression and execution contracts.
package lang

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/types"
)

// Expr is the shared read-only view of source and executable expressions.
type Expr interface {
	Origin() string
	Type() types.Type
	Metrics() Metrics
}

type Value = any
type Run struct{ Context context.Context }
type CallFunc func(*Run, Value, []Value) (Value, error)
type OperatorValue struct{ Op Op }

func (v OperatorValue) Type() types.Type { return v.Op }

// FunctionValue is a runtime function. Its implementation carries no parallel
// code tree; portable selection and composition live in expressions.
type FunctionValue struct {
	Signature *types.FunctionType
	Apply     CallFunc
	name      string
	factory   bool
	origin    string
}

func (f FunctionValue) Type() types.Type                       { return f.Signature }
func (f FunctionValue) Named(name string) FunctionValue        { f.name = name; return f }
func (f FunctionValue) IntrinsicName() string                  { return f.name }
func (f FunctionValue) Factory() bool                          { return f.factory }
func (f FunctionValue) WithFactory(factory bool) FunctionValue { f.factory = factory; return f }
func (FunctionValue) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("cannot serialize a function")
}
func (f FunctionValue) At(origin string) FunctionValue {
	if f.origin != "" {
		return f
	}
	f.origin = origin
	apply := f.Apply
	f.Apply = func(run *Run, callee Value, args []Value) (Value, error) {
		v, err := apply(run, callee, args)
		if err != nil {
			return nil, LocatedError{fmt.Errorf("%s: %w", origin, err)}
		}
		return v, nil
	}
	return f
}

type LocatedError struct{ Err error }

func (e LocatedError) Error() string { return e.Err.Error() }
func (e LocatedError) Unwrap() error { return e.Err }

type PartialValue struct {
	Schema   *types.PartialType
	Target   Value
	Captures []Value
}

func (p PartialValue) Type() types.Type { return p.Schema }
func (PartialValue) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("cannot serialize a partial")
}

// Read fetches a stored scalar and passes other values through unchanged.
func Read(ctx context.Context, v any) (any, error) {
	if s, ok := types.AsScalar(v); ok {
		return s.Get(ctx)
	}
	return v, nil
}

// ItemType returns the schema of the current value in a filter or projection.
func ItemType(t types.Type) (types.Type, bool) {
	switch t.Kind() {
	case types.KindArray:
		return t.Element(), true
	case types.KindMap:
		return t.Value(), true
	}
	return types.InvalidType, false
}

// Implementation is a candidate expression and its local planning facts.
// Expr evaluates to a function accepting the callable followed by its arguments.
// No implementation functions or child code objects live in these facts.
type Implementation struct {
	Expr       Expr
	Form       string
	Metrics    Metrics
	ElementOps uint64
}

// Signature comes from the expression itself, keeping a single source of truth.
func (i *Implementation) Signature() *types.FunctionType {
	if i == nil || i.Expr == nil {
		return nil
	}
	sig, _ := i.Expr.Type().(*types.FunctionType)
	return sig
}
func (i *Implementation) Callable() types.Type {
	if sig := i.Signature(); sig != nil {
		if params := sig.Parameters(); len(params) > 0 {
			return params[0]
		}
	}
	return types.InvalidType
}
func (i *Implementation) Args() []types.Type {
	if sig := i.Signature(); sig != nil {
		if params := sig.Parameters(); len(params) > 0 {
			return params[1:]
		}
	}
	return nil
}
func (i *Implementation) Result() types.Type {
	if sig := i.Signature(); sig != nil {
		return sig.Result()
	}
	return types.InvalidType
}
func (i *Implementation) Check() error {
	sig := i.Signature()
	if sig == nil {
		return fmt.Errorf("implementation requires a function expression")
	}
	if err := sig.Check(); err != nil {
		return err
	}
	if len(sig.Parameters()) == 0 {
		return fmt.Errorf("implementation requires an explicit callable parameter")
	}
	return nil
}

// Provider can replace the function denoted by an executable expression.
// Declining keeps the local function; preparation never receives runtime input.
type Provider interface {
	Prepare(Expr, FunctionValue) (FunctionValue, bool, error)
}

type Registry interface{ NewChecker(types.Resolver) Checker }
type Resolver interface {
	Resolve(types.Type, ...types.Type) (*Implementation, error)
	ResolveAs(types.Type, types.Type, ...types.Type) (*Implementation, error)
	Partial(types.Type, ...types.Type) (*types.PartialType, error)
	Syntax(Op, ...types.Type) (*Implementation, error)
	Field(types.Type, string) (*Implementation, error)
}

// Implementations supplies expression alternatives without ranking them.
type Implementations interface {
	Candidates(*Implementation) ([]*Implementation, error)
	Fusion(string, string, ...*Implementation) *Implementation
}
type Checker interface {
	Resolver
	Implementations
}

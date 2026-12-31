// Package lang defines Jel operations and the shared contracts used by
// expressions, planners and execution engines. Runtime types remain in types.
package lang

import (
	"context"
	"fmt"
	"slices"

	"github.com/koct9i/jel/types"
)

// Expr is the shared read-only view of an expression. Concrete syntax,
// compilation annotations and evaluation belong to its implementation.
type Expr interface {
	Origin() string
	// Type returns the current runtime descriptor, which may be unresolved
	// before the expression has been checked.
	Type() types.Type
	// Metrics estimates the total cost of this expression's executable subtree.
	Metrics() Metrics
	// Code returns an inspection copy of the bound operation, or nil.
	Code() *Code
}

type Value = any

// Run holds evaluation-local state. Bound code never retains it or its inputs.
type Run struct {
	Context context.Context
}

type BinaryFunc func(*Run, Value, Value) (Value, error)

// Overload implements exactly one pair of Jel operand types.
type Overload struct {
	Left, Right, Result types.Type
	Eval                BinaryFunc
	Laws                Laws
}

// Code records the selected semantics and implementation. Lifted operations
// retain their element code in Child. Treat code and its children as immutable.
type Code struct {
	Op Op
	Overload
	Kernel     Kernel
	Parameters []Value
	Form       string
	Metrics    Metrics
	// ElementOps is the work per visited element. Zero uses the default of one.
	ElementOps uint64
	Child      *Code
	// General applications retain their ordered inputs and constraint results.
	Callable types.Type
	Args     []types.Type
	Children []*Code
	Route    []Input
	Call     CallFunc
}

// Eval reads each operand once before invoking the selected implementation.
func (k *Code) Eval(run *Run, x, y Value) (Value, error) {
	if k.Call != nil {
		if k.Callable.Kind() != types.KindOperator {
			return nil, fmt.Errorf("use Invoke with a %s value", k.Callable)
		}
		return k.Invoke(run, OperatorValue{ID: k.Op}, x, y)
	}
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	a, err := Read(run.Context, x)
	if err != nil {
		return nil, err
	}
	b, err := Read(run.Context, y)
	if err != nil {
		return nil, err
	}
	v, err := k.Overload.Eval(run, a, b)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// Clone copies the code metadata for inspection, including its children.
func (k *Code) Clone() *Code {
	if k == nil {
		return nil
	}
	copy := *k
	copy.Child = k.Child.Clone()
	copy.Args = slices.Clone(k.Args)
	copy.Route = slices.Clone(k.Route)
	copy.Parameters = slices.Clone(k.Parameters)
	copy.Children = make([]*Code, len(k.Children))
	for i, child := range k.Children {
		copy.Children[i] = child.Clone()
	}
	return &copy
}

type OperatorValue struct{ ID Op }

func (v OperatorValue) Type() types.Type { return OperatorType(v.ID) }

// A CallFunc receives the current callable value, including its environment.
type CallFunc func(*Run, Value, []Value) (Value, error)

type FunctionValue struct {
	Signature *types.FunctionType
	Apply     CallFunc
	selected  *Code
	target    Value
	full      bool
	origin    string
	name      string
	factory   bool
}

func (f FunctionValue) Type() types.Type { return f.Signature }

// Code returns a copy of the selected callable contract when available.
func (f FunctionValue) Code() *Code { return f.selected.Clone() }

// KernelCode reports code whose callable is the first positional argument.
// The returned inspection copy retains the exact child implementations.
func (f FunctionValue) KernelCode() (*Code, bool) { return f.selected.Clone(), f.full }

func (f FunctionValue) Named(name string) FunctionValue        { f.name = name; return f }
func (f FunctionValue) IntrinsicName() string                  { return f.name }
func (f FunctionValue) Factory() bool                          { return f.factory }
func (f FunctionValue) WithFactory(factory bool) FunctionValue { f.factory = factory; return f }

func (FunctionValue) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("cannot serialize a function")
}

// View binds a particular callable to a checked function signature.
func (k *Code) View(target Value, sig *types.FunctionType) FunctionValue {
	return (FunctionValue{Signature: sig, selected: k, target: target}).bind(k)
}

// FunctionType includes the current callable as an explicit first argument.
// Non-callable language forms use Unit in that position.
func (k *Code) FunctionType() *types.FunctionType {
	return types.Signature(append([]types.Type{k.Callable}, k.Args...), k.Result)
}

// Function exposes a checked implementation without capturing invocation data.
func (k *Code) Function() FunctionValue {
	return (FunctionValue{Signature: k.FunctionType(), selected: k, full: true}).bind(k)
}

func (f FunctionValue) bind(k *Code) FunctionValue {
	f.selected = k
	target, full, origin := f.target, f.full, f.origin
	f.Apply = func(run *Run, _ Value, args []Value) (Value, error) {
		callee := target
		if full {
			if len(args) == 0 {
				return nil, fmt.Errorf("kernel requires a callable argument")
			}
			callee, args = args[0], args[1:]
		}
		value, err := k.Invoke(run, callee, args...)
		if err != nil && origin != "" {
			return nil, LocatedError{fmt.Errorf("%s: %w", origin, err)}
		}
		return value, err
	}
	return f
}

// At preserves an implementation's source attribution after lowering.
func (f FunctionValue) At(origin string) FunctionValue {
	if f.origin != "" {
		return f
	}
	f.origin = origin
	if f.selected != nil {
		return f.bind(f.selected)
	}
	apply := f.Apply
	f.Apply = func(run *Run, callee Value, args []Value) (Value, error) {
		value, err := apply(run, callee, args)
		if err != nil {
			return nil, LocatedError{fmt.Errorf("%s: %w", origin, err)}
		}
		return value, nil
	}
	return f
}

// LocatedError prevents an enclosing application from replacing an explicitly
// retained inner operation's source attribution.
type LocatedError struct{ Err error }

func (e LocatedError) Error() string { return e.Err.Error() }
func (e LocatedError) Unwrap() error { return e.Err }

// Preparation shares provider bindings across immutable code contracts.
type Preparation struct {
	Provider Provider
	Calls    CallProvider
	codes    map[*Code]*Code
}

func (p *Preparation) Function(f FunctionValue) (FunctionValue, error) {
	if f.selected == nil || p.Provider == nil && p.Calls == nil {
		return f, nil
	}
	if p.codes == nil {
		p.codes = make(map[*Code]*Code)
	}
	if code := p.codes[f.selected]; code != nil {
		return f.bind(code), nil
	}
	code, err := f.selected.Plan(p.Provider, p.Calls)
	if err != nil {
		return FunctionValue{}, err
	}
	p.codes[f.selected], p.codes[code] = code, code
	return f.bind(code), nil
}

type PartialValue struct {
	Schema   *types.PartialType
	Target   Value
	Captures []Value
}

func (p PartialValue) Type() types.Type { return p.Schema }
func (PartialValue) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("cannot serialize a partial")
}

// Input routes one value to a child from either the captures or call arguments.
type Input struct {
	Captured bool
	Index    int
}

// Invoke applies a checked call without selecting overloads or retaining values.
func (k *Code) Invoke(run *Run, callee Value, args ...Value) (Value, error) {
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	if len(args) != len(k.Args) {
		return nil, fmt.Errorf("expected %d arguments, got %d", len(k.Args), len(args))
	}
	if k.Call != nil {
		return k.Call(run, callee, args)
	}
	return k.Eval(run, args[0], args[1])
}

// Truth keeps an undeclared property distinct from a negative assertion.
type Truth uint8

const (
	Unknown Truth = iota
	Proven
	Disproven
)

type Laws struct {
	Commutative, Associative, Pure, MayFail Truth
	Identity                                Value
}

// Provider may implement a bound binary operation with equivalent semantics.
// Declining leaves it local. An accepted implementation must preserve the
// complete code contract, including exact support checks and numeric rules.
type Provider interface {
	Plan(*Code) (BinaryFunc, bool)
}

// CallProvider can prepare a general application. Implementations receive
// the current callable and its captures at invocation, never at planning.
type CallProvider interface {
	PlanCall(*Code) (CallFunc, bool)
}

// Plan offers this code to a general provider, then a binary provider
// when the native calling convention is available.
func (k *Code) Plan(provider Provider, calls CallProvider) (*Code, error) {
	if calls != nil {
		if fn, ok := calls.PlanCall(k.Clone()); ok {
			if fn == nil {
				return nil, fmt.Errorf("provider accepted %s without an implementation", k.Form)
			}
			planned := *k
			planned.Call = fn
			return &planned, nil
		}
	}
	if provider != nil && k.Call == nil {
		if fn, ok := provider.Plan(k.Clone()); ok {
			if fn == nil {
				return nil, fmt.Errorf("provider accepted %s without an implementation", k.Op)
			}
			planned := *k
			planned.Overload.Eval = fn
			return &planned, nil
		}
	}
	return k, nil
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

// Executor evaluates a checked operation. Its calling convention can include
// deferred operands for short-circuit and contextual expressions.
type Executor interface {
	Type() types.Type
	EvalRun(*Run, ...Value) (Value, error)
}

// Registry creates independent resolution sessions for compilations.
type Registry interface{ NewChecker() Checker }

// Resolver checks callable signatures and supplies valid local code.
// It has no dependency on implementation selection or fusion support.
type Resolver interface {
	Bind(Op, types.Type, types.Type) (*Code, error)
	Resolve(types.Type, ...types.Type) (*Code, error)
	ResolveAs(types.Type, types.Type, ...types.Type) (*Code, error)
	Partial(types.Type, ...types.Type) (*types.PartialType, error)
	Lookup(Op, ...types.Type) (Executor, error)
	LookupField(types.Type, string) (Executor, error)
}

// CodeSource supplies equivalent implementations to a planner. Its
// candidates share the checked result and evaluation contract.
type CodeSource interface {
	Candidates(*Code) []*Code
	Fusion(string, ...*Code) *Fusion
}

// Checker is one compilation session that supports both contracts. Each
// consumer accepts only the interface it needs from that session.
type Checker interface {
	Resolver
	CodeSource
}

// Fusion names a constructor for an equivalent connected composition.
type Fusion struct{ Kernel Kernel }

// Check validates an exact native declaration before registry construction.
func (o Overload) Check() error {
	for _, t := range []types.Type{o.Left, o.Right, o.Result} {
		if err := t.Check(); err != nil {
			return err
		}
	}
	if o.Eval == nil {
		return fmt.Errorf("missing implementation")
	}
	return nil
}

package exec

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/types"
)

type BinaryFunc func(*Run, Value, Value) (Value, error)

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

// Overload implements exactly one pair of Jel operand types.
type Overload struct {
	Left, Right, Result types.Type
	Eval                BinaryFunc
	Laws                Laws
}

// Code is a native registry binding and extension-builder input. It remains
// local to exec; shared compiler results contain expressions instead. Lifted
// bindings retain their element binding in Child. Treat bindings as immutable.
type Code struct {
	Op Op
	Overload
	intrinsic  string
	factory    bool
	parameters []Value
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
		return k.Invoke(run, OperatorValue{Op: k.Op}, x, y)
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
	copy.parameters = slices.Clone(k.parameters)
	copy.Children = make([]*Code, len(k.Children))
	for i, child := range k.Children {
		copy.Children[i] = child.Clone()
	}
	return &copy
}

// View binds a particular callable to a checked function signature.
func (k *Code) View(target Value, sig *types.FunctionType) FunctionValue {
	return FunctionValue{Signature: sig, Apply: func(run *Run, _ Value, args []Value) (Value, error) { return k.Invoke(run, target, args...) }}.Named(k.intrinsic)
}

// FunctionType includes the current callable as an explicit first argument.
// Non-callable language forms use Unit in that position.
func (k *Code) FunctionType() *types.FunctionType {
	return types.Signature(append([]types.Type{k.Callable}, k.Args...), k.Result)
}

// Function exposes a checked implementation without capturing invocation data.
func (k *Code) Function() FunctionValue {
	return FunctionValue{Signature: k.FunctionType(), Apply: func(run *Run, _ Value, args []Value) (Value, error) {
		if len(args) == 0 {
			return nil, fmt.Errorf("kernel requires a callable argument")
		}
		return k.Invoke(run, args[0], args[1:]...)
	}}.Named(k.intrinsic)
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

// Input routes a native partial capture or invocation argument.
type Input struct {
	Captured bool
	Index    int
}

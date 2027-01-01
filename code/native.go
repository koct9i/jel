package code

import (
	"fmt"
	"slices"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

type BinaryFunc func(*lang.Run, lang.Value, lang.Value) (lang.Value, error)

// Truth keeps an undeclared property distinct from a negative assertion.
type Truth uint8

const (
	Unknown Truth = iota
	Proven
	Disproven
)

type Laws struct {
	Commutative, Associative, Pure, MayFail Truth
	Identity                                lang.Value
}

// Overload implements exactly one pair of Jel operand types.
type Overload struct {
	Left, Right, Result types.Type
	Eval                BinaryFunc
	Laws                Laws
}

// Binding is a registry-local resolution result. Its children and laws are
// checking facts; Func and View detach plain functions for execution.
type Binding struct {
	Op         lang.Op
	Callable   types.Type
	Args       []types.Type
	Result     types.Type
	Name       string
	Factory    bool
	Form       string
	Metrics    lang.Metrics
	ElementOps uint64
	Laws       Laws
	Children   []*Binding
	Route      []Input
	Apply      lang.CallFunc
	parameters []lang.Value
}

// Native adapts a binary native declaration to the uniform application API.
// The intrinsic name is always the operator name; form is an inspection label.
func Native(op lang.Op, form string, declaration Overload) *Binding {
	var apply lang.CallFunc
	if declaration.Eval != nil {
		eval := declaration.Eval
		read := callimpl.BinaryRun(func(run *lang.Run, left, right lang.Value) (lang.Value, error) { return eval(run, left, right) })
		apply = func(run *lang.Run, _ lang.Value, values []lang.Value) (lang.Value, error) { return read(run, values) }
	}
	return &Binding{Op: op, Callable: op, Args: []types.Type{declaration.Left, declaration.Right}, Result: declaration.Result,
		Name: op.Name(), Form: form, Laws: declaration.Laws, Apply: apply}
}

func (k *Binding) Child() *Binding {
	if len(k.Children) == 0 {
		return nil
	}
	return k.Children[0]
}
func (k *Binding) Clone() *Binding {
	if k == nil {
		return nil
	}
	copy := *k
	copy.Args = slices.Clone(k.Args)
	copy.Route = slices.Clone(k.Route)
	copy.parameters = slices.Clone(k.parameters)
	copy.Children = make([]*Binding, len(k.Children))
	for i, child := range k.Children {
		copy.Children[i] = child.Clone()
	}
	return &copy
}
func (k *Binding) View(target lang.Value, sig *types.FuncType) lang.FuncValue {
	apply := k.Apply
	if apply == nil {
		return lang.FuncValue{Signature: sig}.Named(k.Name)
	}
	return callimpl.New(sig, func(run *lang.Run, args []lang.Value) (lang.Value, error) { return apply(run, target, args) }).Named(k.Name)
}
func (k *Binding) Signature() *types.FuncType {
	return types.Signature(append([]types.Type{k.Callable}, k.Args...), k.Result)
}
func (k *Binding) Func() lang.FuncValue {
	if k.Apply == nil {
		return lang.FuncValue{Signature: k.Signature()}.Named(k.Name)
	}
	return callimpl.Kernel(k.Signature(), k.Apply).Named(k.Name)
}
func (k *Binding) Invoke(run *lang.Run, callee lang.Value, args ...lang.Value) (lang.Value, error) {
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	if len(args) != len(k.Args) {
		return nil, fmt.Errorf("expected %d arguments, got %d", len(k.Args), len(args))
	}
	if k.Apply == nil {
		return nil, fmt.Errorf("binding %q has no runtime implementation", k.Name)
	}
	return k.Apply(run, callee, args)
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
type Input = callimpl.Input

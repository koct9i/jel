package expr

import (
	"fmt"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

// Adapt operators with special evaluation conventions to the same kernel
// representation. The expression still controls when a callback runs.
func (o *Info) bindExecutor(impl *exec.Executor, op, form string, args ...Type) (Type, error) {
	metrics := exec.Metrics{Work: 1}
	if _, many := exec.ItemType(args[0]); many {
		metrics.Allocations, metrics.Traversals = 1, 1
	}
	o.kernel = &exec.Kernel{Op: op, Form: form, Callable: types.OperatorOf(op), Args: args,
		Overload: exec.Overload{Result: impl.Type()}, Metrics: metrics,
		Call: func(run *exec.Run, _ Value, args []Value) (Value, error) { return impl.EvalRun(run, args...) },
	}
	return impl.Type(), nil
}

func (o *Info) bind(c *Compiler, pos, op string, args ...Type) (Type, error) {
	impl, err := c.Operations.Lookup(op, args...)
	if err != nil {
		return InvalidType, fmt.Errorf("%s: %w", pos, err)
	}
	return o.bindExecutor(impl, op, op, args...)
}

func (o *Info) apply(run *exec.Run, pos string, args ...Value) (Value, error) {
	v, err := o.kernel.Invoke(run, exec.OperatorValue{ID: o.kernel.Op}, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", pos, err)
	}
	return v, nil
}

func (n *Binary) resolve(s scope) (Expr, error) {
	pair, err := n.Pair.Map(func(e Expr) (Expr, error) { return resolve(e, s) })
	return at(n.origin, &Binary{Op: n.Op, Pair: pair}), err
}

func (n *Binary) check(c *Compiler) (Type, error) {
	args, err := n.Pair.Map(c.check)
	if err != nil {
		return InvalidType, err
	}
	n.kernel, err = c.checker.Bind(n.Op, args.Left, args.Right)
	if err != nil {
		return InvalidType, fmt.Errorf("%s: %w", n.origin, err)
	}
	n.kernel = c.checker.Baseline(n.kernel)
	return n.kernel.Result, nil
}

func (n *Binary) eval(run *exec.Run, f *frame) (Value, error) {
	args, err := n.Pair.Map(func(e Expr) (Value, error) { return evaluate(run, e, f) })
	if err != nil {
		return nil, err
	}
	return n.apply(run, n.origin, args.Left, args.Right)
}

func (n *Logical) resolve(s scope) (Expr, error) {
	pair, err := n.Pair.Map(func(e Expr) (Expr, error) { return resolve(e, s) })
	return at(n.origin, &Logical{Op: n.Op, Pair: pair}), err
}

func (n *Logical) check(c *Compiler) (Type, error) {
	args, err := n.Pair.Map(c.check)
	if err != nil {
		return InvalidType, err
	}
	return n.bind(c, n.origin, n.Op, args.Left, args.Right)
}

func (n *Logical) eval(run *exec.Run, f *frame) (Value, error) {
	left, err := evaluate(run, n.Left, f)
	if err != nil {
		return nil, err
	}
	return n.apply(run, n.origin, left, func() (Value, error) {
		return evaluate(run, n.Right, f)
	})
}

func (n *Unary) resolve(s scope) (Expr, error) {
	x, err := resolve(n.Operand, s)
	return at(n.origin, &Unary{Op: n.Op, Operand: x}), err
}

func (n *Unary) check(c *Compiler) (Type, error) {
	t, err := c.check(n.Operand)
	if err != nil {
		return InvalidType, err
	}
	return n.bind(c, n.origin, n.Op, t)
}

func (n *Unary) eval(run *exec.Run, f *frame) (Value, error) {
	x, err := evaluate(run, n.Operand, f)
	if err != nil {
		return nil, err
	}
	return n.apply(run, n.origin, x)
}

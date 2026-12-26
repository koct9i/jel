package exec

import (
	"fmt"
	"maps"
	"slices"

	"github.com/koct9i/jel/types"
)

type LiftPolicy uint8

const (
	LiftNone LiftPolicy = iota
	LiftExact
)

// Rule either declines with (nil, nil), binds the complete operand types,
// or reports an error in its domain. Rules must be safe for concurrent use.
type Rule func(*Checker, Op, types.Type, types.Type) (*Kernel, error)

type Operation struct {
	Overloads []Overload
	Rules     []Rule
	Lift      LiftPolicy
}

// Registry is an immutable table of binary operations. Its zero value
// selects the built-ins.
type Registry struct {
	ops map[Op]Operation
}

// NewRegistry checks and snapshots a complete operation table.
func NewRegistry(operations map[Op]Operation) (Registry, error) {
	table := make(map[Op]Operation, len(operations))
	for _, op := range slices.Sorted(maps.Keys(operations)) {
		operation := operations[op]
		if op == "" || operation.Lift > LiftExact {
			return Registry{}, fmt.Errorf("invalid operation %q or lift policy", op)
		}
		for i, o := range operation.Overloads {
			if err := o.check(); err != nil {
				return Registry{}, fmt.Errorf("%s overload %d: %w", op, i, err)
			}
			for _, other := range operation.Overloads[:i] {
				if o.Left.Equal(other.Left) && o.Right.Equal(other.Right) {
					return Registry{}, fmt.Errorf("duplicate overload for %s %s %s", o.Left, op, o.Right)
				}
			}
		}
		for i, rule := range operation.Rules {
			if rule == nil {
				return Registry{}, fmt.Errorf("%s rule %d is nil", op, i)
			}
		}
		operation.Overloads = slices.Clone(operation.Overloads)
		operation.Rules = slices.Clone(operation.Rules)
		table[op] = operation
	}
	return Registry{table}, nil
}

func (o Overload) check() error {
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

// Builtins returns independent declarations for hosts to extend before
// constructing a registry.
func Builtins() map[Op]Operation {
	return builtinOperations()
}

var defaults = func() Registry {
	r, err := NewRegistry(Builtins())
	if err != nil {
		panic(err)
	}
	return r
}()

// Checker carries the registry and the remaining implicit lifting permission
// through parameterized rule resolution.
type Checker struct {
	registry Registry
	lift     bool
}

// Bind resolves a binary operation without reading any input values.
func (r Registry) Bind(op Op, left, right types.Type) (*Kernel, error) {
	if r.ops == nil {
		r = defaults
	}
	return (&Checker{r, true}).Bind(op, left, right)
}

// Bind resolves a sub-operation under the current lifting policy.
func (c *Checker) Bind(op Op, left, right types.Type) (*Kernel, error) {
	if err := left.Check(); err != nil {
		return nil, err
	}
	if err := right.Check(); err != nil {
		return nil, err
	}
	k, err := c.match(op, left, right)
	if err != nil {
		return nil, fmt.Errorf("%s %s %s: %w", left, op, right, err)
	}
	if k == nil {
		return nil, fmt.Errorf("unsupported %s %s %s", left, op, right)
	}
	return k, nil
}

func (c *Checker) match(op Op, left, right types.Type) (*Kernel, error) {
	operation := c.registry.ops[op]
	for _, overload := range operation.Overloads {
		if overload.Left.Equal(left) && overload.Right.Equal(right) {
			return &Kernel{Op: op, Overload: overload, Form: "native"}, nil
		}
	}
	var match *Kernel
	for _, rule := range operation.Rules {
		k, err := rule(c, op, left, right)
		if err != nil {
			return nil, err
		}
		if k == nil {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("ambiguous rules %q and %q", match.Form, k.Form)
		}
		if err := k.Overload.check(); err != nil {
			return nil, err
		}
		if k.Op != op || k.Form == "" || !k.Left.Equal(left) || !k.Right.Equal(right) {
			return nil, fmt.Errorf("rule returned an inconsistent kernel")
		}
		match = k
	}
	if match != nil || !c.lift || operation.Lift != LiftExact {
		return match, nil
	}
	return c.liftKernel(op, left, right)
}

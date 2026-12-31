package types

import (
	"fmt"
	"sync/atomic"
)

// Evaluation describes when an operator needs its operands.
type Evaluation uint8

const (
	Eager Evaluation = iota
	ShortCircuit
	Contextual
	// Annotation resolves the type operand during checking.
	Annotation
)

// OperatorDefinition configures an immutable OperatorType. Arity is the
// positional arity, with -1 for an unspecified or variable number of operands.
// Each constructed descriptor is a separate declaration. Aliases reuse it.
type OperatorDefinition struct {
	Name, Source      string
	Arity, Precedence int
	Evaluation        Evaluation
	Callable, Builtin bool
}

// OperatorType describes an operator family independently of its selected
// signature. Language packages supply definitions and maintain their indexes.
type OperatorType struct {
	assignment[*OperatorType]
	definition OperatorDefinition
	identity   uint64
}

var operatorIdentity atomic.Uint64

// NewOperator copies a definition into a new operator declaration.
func NewOperator(definition OperatorDefinition) *OperatorType {
	return construct(&OperatorType{definition: definition, identity: operatorIdentity.Add(1)}, KindOperator)
}

// OperatorOf declares a callable operator with the given name and unspecified
// arity. Reuse the returned descriptor wherever the same operator is needed.
func OperatorOf(name string) *OperatorType {
	return NewOperator(OperatorDefinition{Name: name, Arity: -1, Callable: true})
}

func (t *OperatorType) Name() string           { return t.definition.Name }
func (t *OperatorType) Source() string         { return t.definition.Source }
func (t *OperatorType) Arity() int             { return t.definition.Arity }
func (t *OperatorType) Precedence() int        { return t.definition.Precedence }
func (t *OperatorType) Evaluation() Evaluation { return t.definition.Evaluation }
func (t *OperatorType) Callable() bool         { return t.definition.Callable }
func (t *OperatorType) Builtin() bool          { return t.definition.Builtin }
func (t *OperatorType) String() string         { return "Operator<" + t.Name() + ">" }

func (t *OperatorType) check(int) error {
	if t.Name() == "" {
		return fmt.Errorf("missing operator name")
	}
	if t.Arity() < -1 {
		return fmt.Errorf("invalid operator arity %d", t.Arity())
	}
	if t.Precedence() < 0 {
		return fmt.Errorf("invalid operator precedence %d", t.Precedence())
	}
	if t.Evaluation() > Annotation {
		return fmt.Errorf("invalid operator evaluation %d", t.Evaluation())
	}
	if t.Builtin() && (!t.Callable() || t.Evaluation() != Eager || t.Source() == "") {
		return fmt.Errorf("builtin operator requires a source name and eager callable semantics")
	}
	return nil
}

func (t *OperatorType) Equal(other Type) bool {
	return t.descriptor.Equal(other) && t.self == other.(*OperatorType).self
}

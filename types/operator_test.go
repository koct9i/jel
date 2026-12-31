package types_test

import (
	"testing"

	"github.com/koct9i/jel/types"
)

func TestOperatorDefinitionOwnership(t *testing.T) {
	definition := types.OperatorDefinition{Name: "ApplicationAdd", Source: "add", Arity: 2, Precedence: 6, Callable: true, Builtin: true}
	operator := types.NewOperator(definition)
	definition.Name, definition.Source = "Changed", "changed"
	definition.Arity, definition.Precedence, definition.Evaluation = 0, 0, types.ShortCircuit
	definition.Callable, definition.Builtin = false, false
	if err := operator.Check(); err != nil {
		t.Fatal(err)
	}
	if operator.Name() != "ApplicationAdd" || operator.Source() != "add" || operator.Arity() != 2 || operator.Precedence() != 6 || operator.Evaluation() != types.Eager || !operator.Callable() || !operator.Builtin() {
		t.Fatal("constructor retained mutable definition", operator)
	}

	alias := operator
	if !operator.Equal(alias) || !alias.AssignableTo(operator) {
		t.Fatal("alias lost the declaration")
	}
	other := types.OperatorOf(operator.Name())
	if operator.Equal(other) || other.AssignableTo(operator) {
		t.Fatal("different declarations share identity")
	}
}

func TestOperatorDefinitionValidation(t *testing.T) {
	for _, definition := range []types.OperatorDefinition{
		{},
		{Name: "custom", Arity: -2},
		{Name: "custom", Precedence: -1},
		{Name: "custom", Evaluation: types.Evaluation(255)},
		{Name: "custom", Source: "custom", Builtin: true},
		{Name: "custom", Source: "custom", Builtin: true, Callable: true, Evaluation: types.ShortCircuit},
		{Name: "custom", Builtin: true, Callable: true},
	} {
		if operator := types.NewOperator(definition); operator.Valid() {
			t.Fatal("accepted inconsistent operator metadata", definition)
		}
	}
}

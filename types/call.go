package types

import (
	"fmt"
	"slices"
)

// OperatorType identifies a family independently of its selected signature.
type OperatorType struct {
	assignment[*OperatorType]
	id string
}

var operationNames = map[string]string{
	"+": "Add", "-": "Sub", "*": "Mul", "/": "Div", "%": "Mod",
	"=": "Eq", "!=": "Ne", "<": "Lt", "<=": "Le", ">": "Gt", ">=": "Ge",
	"map": "MapEach", "reduce": "Reduce", "lookup": "Lookup", "zipWith": "ZipWith",
	"typeOf": "TypeOf", "signature": "Signature", "describe": "Describe",
}

var operators = func() map[string]*OperatorType {
	out := make(map[string]*OperatorType)
	for id := range operationNames {
		out[id] = construct(&OperatorType{id: id}, KindOperator)
	}
	return out
}()

func OperatorOf(id string) *OperatorType {
	if t, ok := operators[id]; ok {
		return t
	}
	return construct(&OperatorType{id: id}, KindOperator)
}

func NamedOperator(name string) (Type, error) {
	for id, n := range operationNames {
		if name == n {
			return operators[id], nil
		}
	}
	return InvalidType, fmt.Errorf("unknown operator identity %q", name)
}

func (t *OperatorType) ID() string { return t.id }
func (t *OperatorType) Name() string {
	if name, ok := operationNames[t.id]; ok {
		return name
	}
	return t.id
}
func (t *OperatorType) String() string { return "Operator<" + t.Name() + ">" }
func (t *OperatorType) check(int) error {
	if t.id == "" {
		return fmt.Errorf("missing operator identity")
	}
	return nil
}
func (t *OperatorType) Equal(other Type) bool {
	return t.descriptor.Equal(other) && t.id == other.(*OperatorType).id
}

// BlankType denotes an unfilled partial slot. It is invalid as a schema.
type Blank struct{ assignment[*Blank] }

var BlankType Type = construct(&Blank{}, KindBlank)

func (*Blank) check(int) error { return fmt.Errorf("blank outside partial slot") }

// PartialType records the target followed by the slot types in source order.
type PartialType struct{ listType[*PartialType] }

func PartialOf(target Type, slots ...Type) *PartialType {
	t := construct(&PartialType{}, KindPartial)
	t.args = []Type{requireType(target)}
	for _, slot := range slots {
		t.args = append(t.args, requireType(slot))
	}
	return t
}

func (t *PartialType) Target() Type   { return t.args[0] }
func (t *PartialType) Slots() []Type  { return slices.Clone(t.args[1:]) }
func (t *PartialType) String() string { return "Partial<" + t.join(", ") + ">" }
func (t *PartialType) Equal(other Type) bool {
	return t.descriptor.Equal(other) && slices.EqualFunc(t.args, other.(*PartialType).args, Type.Equal)
}
func (t *PartialType) check(depth int) error {
	found := false
	for i, arg := range t.args {
		if i > 0 && arg == BlankType {
			found = true
			continue
		}
		if err := check(arg, depth+1); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("partial requires a blank")
	}
	return nil
}

func validateCallable(want Type, v any, path string) error {
	if c, ok := v.(interface{ Type() Type }); ok && c.Type().AssignableTo(want) {
		return nil
	}
	return mismatch(path, want, v)
}
func (t *OperatorType) validate(v any, path string) error { return validateCallable(t, v, path) }
func (t *PartialType) validate(v any, path string) error  { return validateCallable(t, v, path) }
func (t *FunctionType) validate(v any, path string) error { return validateCallable(t, v, path) }

// Signature groups multiple positional arguments into a Tuple.
func Signature(args []Type, result Type) *FunctionType {
	switch len(args) {
	case 0:
		return FunctionOf(UnitType, result)
	case 1:
		// A unary Tuple or Unit parameter needs its own argument slot.
		if args[0].Kind() == KindTuple || args[0].Kind() == KindUnit {
			return FunctionOf(TupleOf(args[0]), result)
		}
		return FunctionOf(args[0], result)
	default:
		return FunctionOf(TupleOf(args...), result)
	}
}

func (t *FunctionType) Parameters() []Type {
	arg := t.Argument()
	switch arg.Kind() {
	case KindUnit:
		return nil
	case KindTuple:
		return arg.Args()
	default:
		return []Type{arg}
	}
}

package types

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// elementType shares the structure of unary constructors while D distinguishes
// an Array from a Bag or Option with the same element.
type elementType[D Type] struct {
	assignment[D]
	element Type
}

func (t *elementType[D]) Element() Type {
	if t.kind == "" {
		return InvalidType
	}
	return t.element
}

func (t *elementType[D]) Args() []Type          { return []Type{t.Element()} }
func (t *elementType[D]) String() string        { return string(t.kind) + "<" + t.Element().String() + ">" }
func (t *elementType[D]) check(depth int) error { return checkArgs(t.kind, depth, t.element) }
func (t *elementType[D]) Equal(other Type) bool {
	return t.descriptor.Equal(other) && t.element.Equal(other.Element())
}

func (t *elementType[D]) assignTo(dst Type) bool {
	other, ok := dst.(D)
	return ok && assignable(t.element, other.Element())
}

type ArrayType struct{ elementType[*ArrayType] }
type BagType struct{ elementType[*BagType] }
type OptionType struct{ elementType[*OptionType] }

func ArrayOf(element Type) *ArrayType {
	t := construct(&ArrayType{}, KindArray)
	t.element = requireType(element)
	return t
}
func BagOf(element Type) *BagType {
	t := construct(&BagType{}, KindBag)
	t.element = requireType(element)
	return t
}
func OptionOf(element Type) *OptionType {
	t := construct(&OptionType{}, KindOption)
	t.element = requireType(element)
	return t
}

// pairType stores two ordered arguments. The concrete descriptor determines
// their roles and variance.
type pairType[D Type] struct {
	assignment[D]
	first, second Type
}

func (t *pairType[D]) pair() (Type, Type) {
	if t.kind == "" {
		return InvalidType, InvalidType
	}
	return t.first, t.second
}
func (t *pairType[D]) Args() []Type {
	first, second := t.pair()
	return []Type{first, second}
}
func (t *pairType[D]) String() string {
	first, second := t.pair()
	return string(t.kind) + "<" + first.String() + ", " + second.String() + ">"
}
func (t *pairType[D]) check(depth int) error { return checkArgs(t.kind, depth, t.first, t.second) }
func (t *pairType[D]) Equal(other Type) bool {
	if !t.descriptor.Equal(other) {
		return false
	}
	args := other.Args()
	return t.first.Equal(args[0]) && t.second.Equal(args[1])
}

type MapType struct{ pairType[*MapType] }

func MapOf(key, value Type) *MapType {
	t := construct(&MapType{}, KindMap)
	t.first, t.second = requireType(key), requireType(value)
	return t
}
func (t *MapType) Key() Type {
	key, _ := t.pair()
	return key
}
func (t *MapType) Value() Type {
	_, value := t.pair()
	return value
}
func (t *MapType) assignTo(dst Type) bool {
	other, ok := dst.(*MapType)
	return ok && t.Key().Equal(other.Key()) && assignable(t.Value(), other.Value())
}
func (t *MapType) check(depth int) error {
	if err := t.pairType.check(depth); err != nil {
		return err
	}
	if !t.Key().Keyable() {
		return fmt.Errorf("Map key type %s is not keyable", t.Key())
	}
	return nil
}

type signature[D interface {
	Type
	Argument() Type
	Result() Type
}] struct{ pairType[D] }

func (s *signature[D]) Argument() Type {
	argument, _ := s.pair()
	return argument
}
func (s *signature[D]) Result() Type {
	_, result := s.pair()
	return result
}

func (s *signature[D]) assignTo(dst Type) bool {
	other, ok := dst.(D)
	return ok && assignable(other.Argument(), s.Argument()) && assignable(s.Result(), other.Result())
}

type FunctionType struct{ signature[*FunctionType] }
type PartialFunctionType struct {
	signature[*PartialFunctionType]
}

func FunctionOf(argument, result Type) *FunctionType {
	t := construct(&FunctionType{}, KindFunction)
	t.first, t.second = requireType(argument), requireType(result)
	return t
}
func PartialFunctionOf(argument, result Type) *PartialFunctionType {
	t := construct(&PartialFunctionType{}, KindPartialFunction)
	t.first, t.second = requireType(argument), requireType(result)
	return t
}

type RecordType struct {
	assignment[*RecordType]
	fields map[string]Type
}

// RecordOf copies the schema for a closed structural Record.
func RecordOf(fields map[string]Type) *RecordType {
	schema := make(map[string]Type, len(fields))
	for name, field := range fields {
		schema[name] = requireType(field)
	}
	return construct(&RecordType{fields: schema}, KindRecord)
}

func (t *RecordType) Field(name string) Type {
	if field, ok := t.fields[name]; ok {
		return field
	}
	return InvalidType
}
func (t *RecordType) Fields() map[string]Type { return maps.Clone(t.fields) }
func (t *RecordType) Equal(other Type) bool {
	return t.descriptor.Equal(other) && maps.EqualFunc(t.fields, other.(*RecordType).fields, Type.Equal)
}
func (t *RecordType) assignTo(dst Type) bool {
	o, ok := dst.(*RecordType)
	return ok && maps.EqualFunc(t.fields, o.fields, assignable)
}
func (t *RecordType) String() string {
	parts := make([]string, 0, len(t.fields))
	for _, name := range slices.Sorted(maps.Keys(t.fields)) {
		label := name
		if !identifier(label) {
			label = strconv.Quote(label)
		}
		parts = append(parts, label+": "+t.fields[name].String())
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
func (t *RecordType) check(depth int) error {
	for _, name := range slices.Sorted(maps.Keys(t.fields)) {
		if err := check(t.fields[name], depth+1); err != nil {
			return fmt.Errorf("field %q: %w", name, err)
		}
	}
	return nil
}
func (t *RecordType) Keyable() bool {
	for _, field := range t.fields {
		if !field.Keyable() {
			return false
		}
	}
	return true
}

type NominalType struct {
	assignment[*NominalType]
	name           string
	representation Type
}

// Nominal creates a new declaration. Aliases must reuse its descriptor.
func Nominal(name string, representation Type) *NominalType {
	return construct(&NominalType{name: name, representation: requireType(representation)}, KindNominal)
}
func (t *NominalType) String() string { return t.name }
func (t *NominalType) Equal(other Type) bool {
	return t.descriptor.Equal(other) && t.self == other.(*NominalType).self
}
func (t *NominalType) Keyable() bool { return t.Representation().Keyable() }
func (t *NominalType) Representation() Type {
	if t.kind == "" {
		return InvalidType
	}
	return t.representation
}
func (t *NominalType) Args() []Type { return []Type{t.Representation()} }
func (t *NominalType) check(depth int) error {
	if !qualifiedName(t.name) {
		return fmt.Errorf("invalid nominal type name %q", t.name)
	}
	return checkArgs(t.kind, depth, t.representation)
}

type listType[D Type] struct {
	assignment[D]
	args []Type
}

func (t *listType[D]) Args() []Type          { return slices.Clone(t.args) }
func (t *listType[D]) check(depth int) error { return checkArgs(t.kind, depth, t.args...) }
func (t *listType[D]) join(sep string) string {
	parts := make([]string, len(t.args))
	for i, arg := range t.args {
		parts[i] = arg.String()
	}
	return strings.Join(parts, sep)
}

type TupleType struct{ listType[*TupleType] }

func TupleOf(elements ...Type) *TupleType {
	t := construct(&TupleType{}, KindTuple)
	t.args = make([]Type, len(elements))
	for i, elem := range elements {
		t.args[i] = requireType(elem)
	}
	return t
}
func (t *TupleType) String() string { return "Tuple<" + t.join(", ") + ">" }
func (t *TupleType) check(depth int) error {
	if len(t.args) == 0 {
		return fmt.Errorf("Tuple requires at least one type")
	}
	return t.listType.check(depth)
}
func (t *TupleType) Equal(other Type) bool {
	return t.descriptor.Equal(other) && slices.EqualFunc(t.args, other.(*TupleType).args, Type.Equal)
}
func (t *TupleType) assignTo(dst Type) bool {
	o, ok := dst.(*TupleType)
	return ok && slices.EqualFunc(t.args, o.args, assignable)
}
func (t *TupleType) Keyable() bool {
	for _, a := range t.args {
		if !a.Keyable() {
			return false
		}
	}
	return len(t.args) > 0
}

package types

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// Resolver is an immutable environment of type names. Its zero value contains
// the Jel built-ins. Type names are independent of expression variables.
type Resolver struct {
	names map[string]Type
}

var primitives = map[string]Type{
	"Any": AnyType, "Never": NeverType, "Null": NullType, "Unit": UnitType,
	"Bool": BoolType, "Int": IntType, "Float": FloatType, "Decimal": DecimalType,
	"Number": NumberType, "String": StringType, "Timestamp": TimestampType,
	"Duration": DurationType, "Type": TypeType,
}

func identifier(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !(i > 0 && unicode.IsDigit(r)) {
			return false
		}
	}
	return s != ""
}

func qualifiedName(name string) bool {
	for part := range strings.SplitSeq(name, ".") {
		if !identifier(part) {
			return false
		}
	}
	return true
}

// NewResolver copies and checks declarations. Binding a name to an existing
// descriptor makes a transparent alias. Use Nominal for a fresh identity.
// Qualified names use dots. Built-ins cannot be shadowed.
func NewResolver(names map[string]Type) (Resolver, error) {
	for _, typ := range names {
		requireType(typ)
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if !qualifiedName(name) {
			return Resolver{}, fmt.Errorf("invalid type name %q", name)
		}
		if _, builtin := primitives[name]; name == "Operator" || builtin || constructors[name].apply != nil {
			return Resolver{}, fmt.Errorf("cannot redefine built-in type %q", name)
		}
		if err := names[name].Check(); err != nil {
			return Resolver{}, fmt.Errorf("type %q: %w", name, err)
		}
	}
	return Resolver{names: maps.Clone(names)}, nil
}

// NameOf finds a deterministic name resolving to t in this environment.
// Equality preserves nominal declarations even when display names coincide.
func (r Resolver) NameOf(t Type) (string, bool) {
	for _, name := range slices.Sorted(maps.Keys(primitives)) {
		if primitives[name].Equal(t) {
			return name, true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.names)) {
		if r.names[name].Equal(t) {
			return name, true
		}
	}
	return "", false
}

// With extends a resolver without changing existing declarations.
func (r Resolver) With(names map[string]Type) (Resolver, error) {
	all := maps.Clone(r.names)
	if all == nil {
		all = make(map[string]Type)
	}
	for name, t := range names {
		if old, ok := all[name]; ok && !old.Equal(t) {
			return Resolver{}, fmt.Errorf("type name %q is already declared", name)
		}
		all[name] = t
	}
	return NewResolver(all)
}

// Resolve resolves a name or applies a constructor to resolved arguments.
// It returns InvalidType alongside an error on failure.
// Record fields have literal labels and are supplied separately via RecordOf.
func (r Resolver) Resolve(name string, args ...Type) (Type, error) {
	if name == "->" {
		name = "Function"
	}
	for _, arg := range args {
		requireType(arg)
	}
	t, found := primitives[name]
	if !found {
		t, found = r.names[name]
	}
	if found {
		if len(args) != 0 {
			return InvalidType, fmt.Errorf("type %s takes no arguments", name)
		}
		return t, nil
	}
	c, found := constructors[name]
	if !found {
		return InvalidType, fmt.Errorf("unknown type %q", name)
	}
	if err := CheckArity(name, len(args)); err != nil {
		return InvalidType, err
	}
	t = c.apply(args)
	if err := t.Check(); err != nil {
		return InvalidType, err
	}
	return t, nil
}

type constructor struct {
	min, max int // max == 0 means there is no upper bound
	apply    func([]Type) Type
}

// Adapt fixed-arity constructors without discarding their concrete return
// types at Go call sites. Resolve checks the arity before calling apply.
func unary[D Type](makeType func(Type) D) constructor {
	return constructor{1, 1, func(args []Type) Type { return makeType(args[0]) }}
}

func binary[D Type](makeType func(Type, Type) D) constructor {
	return constructor{2, 2, func(args []Type) Type { return makeType(args[0], args[1]) }}
}

var constructors = map[string]constructor{
	"Array":    unary(ArrayOf),
	"Bag":      unary(BagOf),
	"Option":   unary(OptionOf),
	"Map":      binary(MapOf),
	"Set":      unary(func(key Type) *MapType { return MapOf(key, UnitType) }),
	"Function": binary(FunctionOf),
	"Tuple":    {1, 0, func(a []Type) Type { return TupleOf(a...) }},
	"Partial":  {2, 0, func(a []Type) Type { return PartialOf(a[0], a[1:]...) }},
	"|":        {2, 0, func(a []Type) Type { return UnionOf(a...) }},
	"&":        {2, 0, func(a []Type) Type { return IntersectionOf(a...) }},
}

// CheckArity enforces the built-in constructor arities independently of
// lookup. Unknown names are left for the resolver.
func CheckArity(name string, n int) error {
	if name == "Operator" && n != 1 {
		return fmt.Errorf("Operator expects one identity")
	}
	if name == "->" {
		name = "Function"
	}
	c, found := constructors[name]
	if !found {
		return nil
	}
	if c.max == 0 && n < c.min {
		return fmt.Errorf("%s requires at least %d type arguments", name, c.min)
	}
	if c.max != 0 && (n < c.min || n > c.max) {
		return fmt.Errorf("%s expects %d type arguments, got %d", name, c.max, n)
	}
	return nil
}

package types

import "slices"

type memberSet[D Type] struct{ listType[D] }

func (t *memberSet[D]) String() string {
	return "(" + t.join(" "+string(t.kind)+" ") + ")"
}
func (t *memberSet[D]) Equal(other Type) bool {
	if !t.descriptor.Equal(other) {
		return false
	}
	args := other.Args()
	if len(t.args) != len(args) {
		return false
	}
	for _, a := range t.args {
		if !contains(args, a) {
			return false
		}
	}
	return true
}
func contains(args []Type, a Type) bool {
	return slices.ContainsFunc(args, a.Equal)
}

type UnionType struct{ memberSet[*UnionType] }
type IntersectionType struct{ memberSet[*IntersectionType] }

// UnionOf and IntersectionOf flatten like operations and discard duplicates.
// A singleton denotes its only member, so these constructors return Type.
func UnionOf(members ...Type) Type {
	args := combine(KindUnion, members)
	switch len(args) {
	case 0:
		return InvalidType
	case 1:
		return args[0]
	}
	t := construct(&UnionType{}, KindUnion)
	t.args = args
	return t
}

func IntersectionOf(members ...Type) Type {
	args := combine(KindIntersection, members)
	switch len(args) {
	case 0:
		return AnyType
	case 1:
		return args[0]
	}
	t := construct(&IntersectionType{}, KindIntersection)
	t.args = args
	return t
}

func combine(kind Kind, members []Type) []Type {
	var args []Type
	for _, m := range members {
		if m.Kind() == kind {
			args = append(args, m.Args()...)
		} else {
			args = append(args, m)
		}
	}
	unique := args[:0]
	for _, a := range args {
		if !contains(unique, a) {
			unique = append(unique, a)
		}
	}
	return unique
}

// A union guarantees only what every alternative guarantees.
func (u *UnionType) assignTo(dst Type) bool {
	for _, member := range u.args {
		if !assignable(member, dst) {
			return false
		}
	}
	return true
}

func (u *UnionType) assignFrom(src Type) bool {
	// A source union already checked every alternative against this union.
	if src.Kind() == KindUnion {
		return false
	}
	return slices.ContainsFunc(u.args, func(member Type) bool { return assignable(src, member) })
}

// An intersection satisfies each of its members and requires all of them.
func (x *IntersectionType) assignTo(dst Type) bool {
	// Let each destination requirement select its own source member.
	if dst.Kind() == KindIntersection {
		return false
	}
	return slices.ContainsFunc(x.args, func(member Type) bool { return assignable(member, dst) })
}

func (x *IntersectionType) assignFrom(src Type) bool {
	// A source union already checked every alternative against all requirements.
	if src.Kind() == KindUnion {
		return false
	}
	for _, member := range x.args {
		if !assignable(src, member) {
			return false
		}
	}
	return true
}

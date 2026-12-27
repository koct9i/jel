package expr

import "github.com/koct9i/jel/types"

type Ascription struct {
	Info
	Expr     Expr
	TypeExpr TypeExpr
}

// TypeExpr is an expression whose value is a runtime type descriptor.
// Type reports types.TypeType. Resolved reports the descriptor denoted by
// the syntax, or types.UnresolvedType until resolution.
type TypeExpr interface {
	Expr
	Resolved() Type
	SetResolved(Type)
}

type typeInfo struct {
	Info
	resolved Type
}

func (i *typeInfo) Resolved() Type {
	if i.resolved == nil {
		return types.UnresolvedType
	}
	return i.resolved
}
func (i *typeInfo) SetResolved(t Type) { i.resolved = t }

func typeAt[N TypeExpr](origin string, n N) N {
	n.SetOrigin(origin)
	n.SetType(types.TypeType)
	n.SetResolved(types.UnresolvedType)
	return n
}

type TypeName struct {
	typeInfo
	Name string
}
type TypeApply struct {
	typeInfo
	Name string
	Args []TypeExpr
}
type RecordType struct {
	typeInfo
	Fields map[string]TypeExpr
}
type UnionType struct {
	typeInfo
	Members []TypeExpr
}
type IntersectionType struct {
	typeInfo
	Members []TypeExpr
}

// Type aliases the runtime descriptor interface. AST nodes retain their own
// type syntax and store the descriptor on the resolved copy.
type Type = types.Type

var (
	InvalidType = types.InvalidType
	AnyType     = types.AnyType
	NeverType   = types.NeverType
	IntType     = types.IntType
	FloatType   = types.FloatType
	StringType  = types.StringType
	BoolType    = types.BoolType
	NullType    = types.NullType
)

func ArrayOf(element Type) Type            { return types.ArrayOf(element) }
func RecordOf(fields map[string]Type) Type { return types.RecordOf(fields) }

// Host representations shared with runtime descriptors.
type Value = any
type Record = types.Record
type Array = types.Array

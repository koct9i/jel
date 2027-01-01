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
	Resolved() types.Type
	SetResolved(types.Type)
}

type typeInfo struct {
	Info
	resolved types.Type
}

func (i *typeInfo) Resolved() types.Type {
	if i.resolved == nil {
		return types.UnresolvedType
	}
	return i.resolved
}
func (i *typeInfo) SetResolved(t types.Type) { i.resolved = t }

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

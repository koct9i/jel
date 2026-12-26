package types

// assignment validates both schemas once before comparing their components.
// Exact scalars and nominal types use equality. Other families override
// assignTo or assignFrom to implement widening or variance rules.
type assignment[D Type] struct{ descriptor[D] }

func (a *assignment[D]) AssignableTo(dst Type) bool {
	return dst.Valid() && a.Valid() && assignable(a.self, dst)
}

func (a *assignment[D]) assignTo(dst Type) bool { return a.self.Equal(dst) }
func (*assignment[D]) assignFrom(Type) bool     { return false }

// Either side can establish assignment between two checked descriptors.
func assignable(src, dst Type) bool {
	return src == dst || src.assignTo(dst) || dst.assignFrom(src)
}

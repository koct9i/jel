package plan

import (
	"fmt"

	"github.com/koct9i/jel/lang"
)

// Pattern matches a checked application. Op tests operator identity, Form
// tests the baseline form, and Callable and Type match the callee and result
// types using shared bindings. Omitted fields impose no constraint.
// A nested pattern with nil Args retains the whole subtree as an input.
// Non-nil Args cover an eager operation and its operands.
type Pattern struct {
	Op       lang.Op
	Form     string
	Callable lang.Pattern
	Type     lang.Pattern
	Args     []Pattern
}

// Match lists the covered operations in preorder, starting at the root.
// Inputs are the remaining subtrees in argument order. Treat both as read-only.
type Match[E Expression] struct {
	Covered  []E
	Inputs   []E
	Bindings lang.Bindings
}

// Rule supplies an equivalent implementation for a typed fragment.
// When can decline a match. Select runs only during emission. The rule must
// preserve evaluation order, values, errors and the checked result type.
type Rule[E Expression] struct {
	Name    string
	Pattern Pattern
	Metrics lang.Metrics
	// ElementOps estimates operations per visited element, defaulting to one.
	ElementOps uint64
	When       func(Match[E]) bool
	Select     func(Match[E]) (*lang.Implementation, error)
	// Emit optionally constructs a custom replacement using the planned inputs.
	Emit func(Match[E], *lang.Implementation, []E) E
}

// Application describes eager operands. Prefix expressions, such as a
// dynamic callee, run before Args. Only Static calls can disappear inside
// a larger match. Fused allows replacing the argument list at the root.
type Application[E Expression] struct {
	Args          []E
	Prefix        []E
	Static, Fused bool
}

const maxDepth = 512

func (p Pattern) check(depth int) error {
	if depth >= maxDepth {
		return fmt.Errorf("pattern exceeds nesting limit")
	}
	for _, typ := range []lang.Pattern{p.Callable, p.Type} {
		if typ.Defined() {
			if err := typ.Check(); err != nil {
				return err
			}
		}
	}
	for _, child := range p.Args {
		if err := child.check(depth + 1); err != nil {
			return err
		}
	}
	return nil
}

// match inspects the checked shape independently of lower-level choices.
func match[E Expression](p Pattern, tree Tree[E], e E, m *Match[E], root bool) bool {
	if p.Type.Defined() && !p.Type.Match(e.Type(), m.Bindings) {
		return false
	}
	node := tree.Describe(e)
	k := node.Implementation
	if p.Form != "" && (k == nil || k.Form != p.Form) {
		return false
	}
	if p.Op != nil && (k == nil || !p.Op.Equal(k.Callable())) {
		return false
	}
	if p.Callable.Defined() && (k == nil || !p.Callable.Match(k.Callable(), m.Bindings)) {
		return false
	}
	if !root && p.Args == nil {
		m.Inputs = append(m.Inputs, e)
		return true
	}
	app := node.Application
	if k == nil || app == nil || !root && !app.Static {
		return false
	}
	m.Covered = append(m.Covered, e)
	if p.Args == nil {
		m.Inputs = append(m.Inputs, app.Args...)
		return true
	}
	if len(p.Args) != len(app.Args) {
		return false
	}
	for i, child := range p.Args {
		if !match(child, tree, app.Args[i], m, false) {
			return false
		}
	}
	return !root || len(m.Covered) == 1 || app.Fused
}

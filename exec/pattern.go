package exec

import (
	"fmt"
	"slices"
	"strings"

	"github.com/koct9i/jel/types"
)

// Bindings associates pattern variables with types for one candidate.
type Bindings map[string]types.Type

type patternKind uint8

const (
	invalid patternKind = iota
	exact
	variable
	wildcard
	blank
	constructor
)

// Pattern is immutable. Variables are scoped to one candidate.
type Pattern struct {
	kind     patternKind
	typ      types.Type
	name     string
	head     types.Kind
	children []Pattern
}

func Exact(t types.Type) Pattern     { return Pattern{kind: exact, typ: t} }
func OperatorPattern(id Op) Pattern  { return Exact(types.OperatorOf(id)) }
func Var(name string) Pattern        { return Pattern{kind: variable, name: name} }
func Any() Pattern                   { return Pattern{kind: wildcard} }
func Blank() Pattern                 { return Pattern{kind: blank} }
func Args(args ...Pattern) []Pattern { return args }
func Array(t Pattern) Pattern        { return makePattern(types.KindArray, t) }
func Map(k, v Pattern) Pattern       { return makePattern(types.KindMap, k, v) }
func Function(a, r Pattern) Pattern  { return makePattern(types.KindFunction, a, r) }
func Tuple(items ...Pattern) Pattern { return makePattern(types.KindTuple, items...) }
func Option(t Pattern) Pattern       { return makePattern(types.KindOption, t) }
func Partial(target Pattern, slots ...Pattern) Pattern {
	return makePattern(types.KindPartial, append([]Pattern{target}, slots...)...)
}
func makePattern(head types.Kind, children ...Pattern) Pattern {
	return Pattern{kind: constructor, head: head, children: slices.Clone(children)}
}

func (p Pattern) String() string {
	switch p.kind {
	case exact:
		return p.typ.String()
	case variable:
		return p.name
	case wildcard:
		return "*"
	case blank:
		return "_"
	case constructor:
		items := make([]string, len(p.children))
		for i, c := range p.children {
			items[i] = c.String()
		}
		return string(p.head) + "<" + strings.Join(items, ", ") + ">"
	}
	return "<invalid>"
}

// Defined reports whether the pattern was specified.
func (p Pattern) Defined() bool { return p.kind != invalid }

func (p Pattern) Check() error {
	switch p.kind {
	case exact:
		return p.typ.Check()
	case variable:
		if p.name == "" {
			return fmt.Errorf("unnamed variable")
		}
	case invalid:
		return fmt.Errorf("missing pattern")
	case constructor:
		for _, child := range p.children {
			if err := child.Check(); err != nil {
				return err
			}
		}
	}
	return nil
}

// Head returns the constructor and, for an operator, its identity.
// An empty kind means the pattern has no fixed constructor.
func (p Pattern) Head() (types.Kind, string) {
	if p.kind == exact {
		if op, ok := p.typ.(*types.OperatorType); ok {
			return types.KindOperator, op.ID()
		}
		return p.typ.Kind(), ""
	}
	return p.head, ""
}

// Match extends a candidate's bindings. Discard the bindings on failure.
func (p Pattern) Match(t types.Type, b Bindings) bool {
	if t == types.BlankType {
		return p.kind == blank
	}
	switch p.kind {
	case exact:
		return p.typ.Equal(t)
	case wildcard:
		return t.Valid()
	case variable:
		if prior, ok := b[p.name]; ok {
			return prior.Equal(t)
		}
		if !t.Valid() {
			return false
		}
		b[p.name] = t
		return true
	case constructor:
		if p.head != t.Kind() {
			return false
		}
		args := t.Args()
		if len(args) != len(p.children) {
			return false
		}
		for i, c := range p.children {
			if !c.Match(args[i], b) {
				return false
			}
		}
		return true
	}
	return false
}

// Substitute builds a constraint input once all its variables are bound.
func (p Pattern) Substitute(b Bindings) (types.Type, bool) {
	switch p.kind {
	case exact:
		return p.typ, true
	case blank:
		return types.BlankType, true
	case variable:
		if t, ok := b[p.name]; ok {
			return t, true
		}
	case constructor:
		args := make([]types.Type, len(p.children))
		for i, c := range p.children {
			t, ok := c.Substitute(b)
			if !ok {
				return types.InvalidType, false
			}
			args[i] = t
		}
		if p.head == types.KindPartial {
			return types.PartialOf(args[0], args[1:]...), true
		}
		t, err := (types.Resolver{}).Resolve(string(p.head), args...)
		return t, err == nil
	}
	return types.InvalidType, false
}

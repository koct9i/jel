// Package plan compiles Jel syntax and selects executable expressions. Its generic
// planner uses lang.Expr through a tree adapter. The Jel compiler supplies the
// expr adapter, lexical binding, type checking and runnable program state.
package plan

import (
	"fmt"
	"maps"
	"slices"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Expression identifies a checked occurrence. Nodes must be comparable so
// choices can refer to their identity throughout one planning session.
type Expression interface {
	lang.Expr
	comparable
}

// Flow describes how a parent invokes its expression children.
type Flow uint8

const (
	Eager Flow = iota
	Closure
	Filter
	Projection
	And
	Or
)

// Node supplies the facts needed to plan one occurrence. Reference and
// Bindings use comparable lexical identities owned by the tree adapter.
// ResultChild is a one-based index for forwarding a child's statistics.
type Node[E Expression] struct {
	Children       []E
	Implementation *lang.Implementation
	Application    *Application[E]
	Flow           Flow
	Reference      any
	Bindings       []any
	Stats          Stats
	ResultChild    int
	Metrics        lang.Metrics
}

// Tree provides expression semantics and constructs immutable replacements.
// Rebuild receives children in Describe order. Replace receives the planned
// application prefix followed by the uncovered inputs in the Match.
// Simplify may return its input unchanged when no proven reduction applies.
type Tree[E Expression] interface {
	Describe(E) Node[E]
	Rebuild(E, []E, *lang.Implementation, lang.Metrics) E
	Replace(Match[E], *lang.Implementation, []E) E
	Simplify(E, []E) E
}

// Planner configures one compilation. Rewrite owns its caches and copies
// Bindings, so the configuration can be reused for independent compilations.
type Planner[E Expression] struct {
	Tree            Tree[E]
	Implementations lang.Implementations
	Rules           []Rule[E]
	Snapshot        Snapshot
	Bindings        map[any]Stats
	Estimate        func(Candidate[E]) Cost
	Trace           func(Decision)
}

type ruleKey struct {
	op    lang.Op
	arity int
}
type session[E Expression] struct {
	config   Planner[E]
	index    map[ruleKey][]int
	best     map[E]*choice[E]
	bindings map[any]Stats
}
type choice[E Expression] struct {
	expr           E
	implementation *lang.Implementation
	rule           *Rule[E]
	match          Match[E]
	inputs         []*choice[E]
	stats          Stats
	total          Cost
	form           string
}

// Rewrite simplifies a checked tree, prices overlapping matches, then emits
// only winning choices. Every input request descends to a strict subtree.
func (p Planner[E]) Rewrite(root E) (E, Cost, error) {
	s := session[E]{config: p, index: make(map[ruleKey][]int), best: make(map[E]*choice[E]), bindings: maps.Clone(p.Bindings)}
	if s.bindings == nil {
		s.bindings = make(map[any]Stats)
	}
	names := make(map[string]bool)
	for i, rule := range p.Rules {
		if rule.Name == "" || rule.Select == nil || names[rule.Name] {
			return root, Cost{}, fmt.Errorf("invalid or duplicate rewrite %q", rule.Name)
		}
		names[rule.Name] = true
		if err := rule.Pattern.check(0); err != nil {
			return root, Cost{}, fmt.Errorf("rewrite %s: %w", rule.Name, err)
		}
		key := ruleKey{arity: -1}
		if rule.Pattern.Op != nil {
			key.op = rule.Pattern.Op
		}
		if rule.Pattern.Args != nil {
			key.arity = len(rule.Pattern.Args)
		}
		s.index[key] = append(s.index[key], i)
	}
	winner, err := s.visit(s.simplify(root), exact(1))
	if err != nil {
		return root, Cost{}, err
	}
	out, err := s.emit(winner)
	return out, winner.total, err
}

func (s *session[E]) simplify(e E) E {
	children := slices.Clone(s.config.Tree.Describe(e).Children)
	for i, child := range children {
		children[i] = s.simplify(child)
	}
	return s.config.Tree.Simplify(e, children)
}

func (s *session[E]) rulesFor(k *lang.Implementation) []int {
	var indices []int
	for _, n := range []int{-1, len(k.Args())} {
		indices = append(indices, s.index[ruleKey{nil, n}]...)
		if op, ok := k.Callable().(*types.OperatorType); ok {
			indices = append(indices, s.index[ruleKey{op, n}]...)
		}
	}
	slices.Sort(indices)
	return indices
}

// visit compares every offer with the checked shape. A parent match can
// bypass a smaller winning offer and pays only for its uncovered inputs.
func (s *session[E]) visit(e E, count Estimate) (*choice[E], error) {
	node := s.config.Tree.Describe(e)
	inputs := make([]*choice[E], len(node.Children))
	for i, child := range node.Children {
		calls := count
		switch node.Flow {
		case Filter, Projection:
			if i == 1 {
				calls = count.times(inputs[0].stats.Items)
			}
		case And, Or:
			if i == 1 {
				ratio := inputs[0].stats.TrueRatio
				if node.Flow == Or && ratio.Known() {
					ratio.Value = 1 - ratio.Value
				}
				calls = count.times(ratio)
			}
		case Closure:
			calls = Estimate{}
		}
		input, err := s.visit(child, calls)
		if err != nil {
			return nil, err
		}
		inputs[i] = input
		if i < len(node.Bindings) {
			s.bindings[node.Bindings[i]] = inputs[i].stats
		}
	}
	stats, source := s.statistics(e.Type(), node, inputs)
	var best *choice[E]
	consider := func(q *choice[E], metrics lang.Metrics, elementOps uint64) {
		q.expr, q.stats = e, stats
		local := localCost(e.Type(), node.Implementation, metrics, elementOps, stats, source, count)
		if s.config.Estimate != nil {
			local = s.config.Estimate(Candidate[E]{e, q.form, stats, count, local})
		}
		q.total = local
		for _, input := range q.inputs {
			q.total = q.total.Plus(input.total)
		}
		d := Decision{Origin: e.Origin(), Form: q.form, Stats: stats, ExpectedRuns: max(1, s.config.Snapshot.ExpectedRuns), Local: local, Total: q.total, Selected: true, Reason: "baseline"}
		if best != nil {
			d.Incumbent, d.Previous = best.form, best.total
			d.compare()
		}
		if d.Selected {
			best = q
		}
		if s.config.Trace != nil && q.form != "" {
			s.config.Trace(d)
		}
	}
	if k := node.Implementation; k != nil {
		if s.config.Implementations == nil {
			return nil, fmt.Errorf("missing implementation source")
		}
		variants, err := s.config.Implementations.Candidates(k)
		if err != nil {
			return nil, err
		}
		if len(variants) == 0 {
			return nil, fmt.Errorf("no implementation candidates")
		}
		for _, variant := range variants {
			if err := variant.Check(); err != nil {
				return nil, err
			}
			if !variant.Signature().Equal(k.Signature()) {
				return nil, fmt.Errorf("implementation candidate changed the checked signature")
			}
			consider(&choice[E]{implementation: variant, form: variant.Form, inputs: inputs}, variant.Metrics, variant.ElementOps)
		}
		for _, i := range s.rulesFor(k) {
			rule := &s.config.Rules[i]
			m := Match[E]{Bindings: lang.Bindings{}}
			if !match(rule.Pattern, s.config.Tree, e, &m, true) || rule.When != nil && !rule.When(m) {
				continue
			}
			q := &choice[E]{rule: rule, match: m, form: rule.Name, inputs: inputs}
			if len(m.Covered) > 1 {
				q.inputs = nil
				for _, prefix := range node.Application.Prefix {
					q.inputs = append(q.inputs, s.best[prefix])
				}
				for _, input := range m.Inputs {
					q.inputs = append(q.inputs, s.best[input])
				}
			}
			consider(q, rule.Metrics, rule.ElementOps)
		}
	} else {
		consider(&choice[E]{inputs: inputs}, node.Metrics, 0)
	}
	s.best[e] = best
	return best, nil
}

func (s *session[E]) statistics(resultType types.Type, node Node[E], children []*choice[E]) (result, source Stats) {
	result = node.Stats
	if node.Reference != nil {
		result = s.bindings[node.Reference]
	}
	if i := node.ResultChild - 1; i >= 0 && i < len(children) {
		result = children[i].stats
	}
	if node.Flow == Filter {
		source = children[0].stats
		result.Items = source.Items.times(children[1].stats.TrueRatio)
	} else {
		prefix := 0
		if node.Application != nil {
			prefix = len(node.Application.Prefix)
		}
		for _, child := range children[prefix:] {
			if _, collection := lang.ItemType(child.expr.Type()); collection {
				source = child.stats
				break
			}
		}
		if k := node.Implementation; k != nil && k.Metrics.Traversals > 0 {
			if _, collection := lang.ItemType(resultType); collection {
				result.Items = source.Items
			}
		}
	}
	if !result.ItemBytes.Known() {
		result.ItemBytes = itemSize(resultType)
	}
	return
}

func (s *session[E]) emit(q *choice[E]) (E, error) {
	children := make([]E, len(q.inputs))
	for i, input := range q.inputs {
		child, err := s.emit(input)
		if err != nil {
			return q.expr, err
		}
		children[i] = child
	}
	if q.rule == nil {
		return s.config.Tree.Rebuild(q.expr, children, q.implementation, q.total.Metrics), nil
	}
	selected, err := q.rule.Select(q.match)
	if err == nil {
		err = selected.Check()
	}
	if err == nil && !selected.Result().Equal(q.expr.Type()) {
		err = fmt.Errorf("rewrite changed the checked result type")
	}
	if err != nil {
		return q.expr, fmt.Errorf("%s: rewrite %s: %w", q.expr.Origin(), q.rule.Name, err)
	}
	k := *selected
	k.Form, k.Metrics, k.ElementOps = q.rule.Name, q.rule.Metrics, q.rule.ElementOps
	var out E
	if len(q.match.Covered) == 1 {
		if q.rule.Emit == nil {
			return s.config.Tree.Rebuild(q.expr, children, &k, q.total.Metrics), nil
		}
		out = q.rule.Emit(q.match, &k, children)
	} else if q.rule.Emit != nil {
		out = q.rule.Emit(q.match, &k, children)
	} else {
		out = s.config.Tree.Replace(q.match, &k, children)
	}
	// Assign the total estimate after a custom replacement as well.
	node := s.config.Tree.Describe(out)
	return s.config.Tree.Rebuild(out, node.Children, &k, q.total.Metrics), nil
}

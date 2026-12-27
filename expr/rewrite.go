package expr

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/types"
)

// Pattern matches a checked application. Op tests operator identity, Form
// tests the baseline kernel, and Callable and Type match the callee and result
// types using shared bindings. Omitted fields impose no constraint.
// A nested pattern with nil Args retains the whole subtree as an input.
// Non-nil Args cover an eager operation and its operands.
type Pattern struct {
	Op       exec.Op
	Form     string
	Callable exec.Pattern
	Type     exec.Pattern
	Args     []Pattern
}

// Match lists the covered operations in preorder, starting at the root.
// Inputs are the remaining subtrees in argument order. Treat both as read-only.
type Match struct {
	Covered  []Expr
	Inputs   []Expr
	Bindings exec.Bindings
}

// RewriteRule supplies an equivalent implementation for a typed fragment.
// When can decline a match. Build runs only during emission and must preserve evaluation
// order, values, errors and the result type of the matched expression.
type RewriteRule struct {
	Name    string
	Pattern Pattern
	Metrics exec.Metrics
	When    func(Match) bool
	guard   func(Match, *Call) *callGuard
	Build   func(Match) (exec.CallFunc, error)
}

type ruleKey struct {
	op    exec.Op
	arity int
}

// The first planner supports the native layout. Each resolved occurrence
// has its own Info and exactly one lexical environment in the checked tree.
type planner struct {
	compiler *Compiler
	rules    []RewriteRule
	index    map[ruleKey][]int
	best     map[*Info]*choice
	bindings map[*symbol]Stats
}

type choice struct {
	expr   Expr
	kernel *exec.Kernel
	rule   *RewriteRule
	match  Match
	inputs []*choice
	stats  Stats
	total  Cost
	form   string
}

func (c *Compiler) rewrite(root Expr, s scope) (Expr, Cost, error) {
	p := planner{compiler: c, rules: slices.Concat(builtinRewrites(), c.Rewrites),
		index: make(map[ruleKey][]int), best: make(map[*Info]*choice), bindings: make(map[*symbol]Stats)}
	names := map[string]bool{}
	for i, rule := range p.rules {
		if rule.Name == "" || rule.Build == nil || names[rule.Name] {
			return nil, Cost{}, fmt.Errorf("invalid or duplicate rewrite %q", rule.Name)
		}
		names[rule.Name] = true
		if err := rule.Pattern.check(0); err != nil {
			return nil, Cost{}, fmt.Errorf("rewrite %s: %w", rule.Name, err)
		}
		key := ruleKey{rule.Pattern.Op, -1}
		if rule.Pattern.Args != nil {
			key.arity = len(rule.Pattern.Args)
		}
		p.index[key] = append(p.index[key], i)
	}
	p.bindings[s.current] = c.Planning.Inputs[""]
	for name, sym := range s.names {
		p.bindings[sym] = c.Planning.Inputs[name]
	}
	winner := p.visit(simplify(root), exact(1))
	out, err := winner.emit()
	return out, winner.total, err
}

func (p *planner) rulesFor(k *exec.Kernel) []int {
	var indices []int
	for _, n := range []int{-1, len(k.Args)} {
		indices = append(indices, p.index[ruleKey{"", n}]...)
		if op, ok := k.Callable.(*types.OperatorType); ok {
			indices = append(indices, p.index[ruleKey{op.ID(), n}]...)
		}
	}
	slices.Sort(indices) // stable registration order across wildcard buckets
	return indices
}

func (p Pattern) check(depth int) error {
	if depth >= maxDepth {
		return fmt.Errorf("pattern exceeds nesting limit")
	}
	for _, typ := range []exec.Pattern{p.Callable, p.Type} {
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

// Match against the checked shape, independently of which implementations
// won at lower levels. This lets a parent cover an already optimized child.
func (p Pattern) match(e Expr, m *Match, root bool) bool {
	if p.Type.Defined() && !p.Type.Match(e.Type(), m.Bindings) {
		return false
	}
	k := e.info().kernel
	if p.Form != "" && (k == nil || k.Form != p.Form) {
		return false
	}
	if p.Op != "" && (k == nil || !types.OperatorOf(p.Op).Equal(k.Callable)) {
		return false
	}
	if p.Callable.Defined() && (k == nil || !p.Callable.Match(k.Callable, m.Bindings)) {
		return false
	}
	if !root && p.Args == nil {
		m.Inputs = append(m.Inputs, e)
		return true
	}
	if k == nil {
		return false
	}
	var args []Expr
	switch n := e.(type) {
	case *Binary:
		args = []Expr{n.Left, n.Right}
	case *Call:
		// Only a static operator can disappear inside a larger cover.
		// A general callee may read a value or construct a closure.
		if !root {
			switch fn := n.Callee.(type) {
			case *OperatorRef:
			case *Ref:
				if !fn.sym.builtin {
					return false
				}
			default:
				return false
			}
		}
		for _, view := range n.views {
			if view != nil {
				return false
			}
		}
		args = n.Args
	case *Unary:
		args = []Expr{n.Operand}
	case *Field:
		args = []Expr{n.Base}
	default:
		return false
	}
	m.Covered = append(m.Covered, e)
	if p.Args == nil {
		m.Inputs = append(m.Inputs, args...)
		return true
	}
	if len(args) != len(p.Args) {
		return false
	}
	for i, child := range p.Args {
		if !child.match(args[i], m, false) {
			return false
		}
	}
	if root && len(m.Covered) > 1 {
		// The replacement Call must retain or synthesize a valid callee.
		switch e.(type) {
		case *Binary, *Call:
		default:
			return false
		}
	}
	return true
}

// visit prices every offer against the same checked shape. Children of
// a larger match can bypass a smaller winning offer entirely.
func (p *planner) visit(e Expr, count Estimate) *choice {
	children := Children(e)
	inputs := make([]*choice, len(children))
	for i, child := range children {
		calls := count
		switch n := e.(type) {
		case *Filter, *Projection:
			if i == 1 {
				calls = count.times(inputs[0].stats.Items)
			}
		case *Logical:
			if i == 1 {
				ratio := inputs[0].stats.TrueRatio
				if n.Op == "@or" && ratio.Known() {
					ratio.Value = 1 - ratio.Value
				}
				calls = count.times(ratio)
			}
		case *Function:
			calls = Estimate{}
		}
		inputs[i] = p.visit(child, calls)
		if n, ok := e.(*Block); ok && i < len(n.symbols) {
			p.bindings[n.symbols[i]] = inputs[i].stats
		}
	}
	stats, source := p.statistics(e, inputs)
	var best *choice
	consider := func(q *choice, metrics exec.Metrics) {
		q.expr, q.stats = e, stats
		local := localCost(e, q.form, metrics, stats, source, count)
		if p.compiler.Estimate != nil {
			local = p.compiler.Estimate(Candidate{e, q.form, stats, count, local})
		}
		q.total = local
		for _, input := range q.inputs {
			q.total = q.total.Plus(input.total)
		}
		d := Decision{Origin: e.Origin(), Form: q.form, Stats: stats,
			ExpectedRuns: max(1, p.compiler.Planning.ExpectedRuns), Local: local, Total: q.total,
			Selected: true, Reason: "baseline"}
		if best != nil {
			d.Incumbent, d.Previous = best.form, best.total
			d.compare()
		}
		if d.Selected {
			best = q
		}
		if p.compiler.Trace != nil && q.form != "" {
			p.compiler.Trace(d)
		}
	}
	if k := e.info().kernel; k != nil {
		for _, variant := range p.compiler.checker.Candidates(k) {
			consider(&choice{kernel: variant, form: variant.Form, inputs: inputs}, variant.Metrics)
		}
		for _, i := range p.rulesFor(k) {
			rule := &p.rules[i]
			m := Match{Bindings: exec.Bindings{}}
			if !rule.Pattern.match(e, &m, true) || rule.When != nil && !rule.When(m) {
				continue
			}
			q := &choice{rule: rule, match: m, form: rule.Name, inputs: inputs}
			if len(m.Covered) > 1 {
				q.inputs = nil
				if _, call := e.(*Call); call {
					q.inputs = append(q.inputs, inputs[0])
				}
				for _, input := range m.Inputs {
					q.inputs = append(q.inputs, p.best[input.info()])
				}
			}
			consider(q, rule.Metrics)
		}
	} else {
		consider(&choice{inputs: inputs}, localMetrics(e))
	}
	p.best[e.info()] = best
	return best
}

func (p *planner) statistics(e Expr, children []*choice) (result, source Stats) {
	switch n := e.(type) {
	case *Ref:
		result = p.bindings[n.sym]
	case *ArrayExpr:
		result.Items = exact(float64(len(n.Items)))
	case *Boolean:
		result.TrueRatio = exact(0)
		if n.Value {
			result.TrueRatio = exact(1)
		}
	case *Block:
		result = children[len(children)-1].stats
	case *Ascription:
		result = children[0].stats
	case *Filter:
		source = children[0].stats
		result.Items = source.Items.times(children[1].stats.TrueRatio)
	case *Projection, *Field, *Unary, *Binary, *Call:
		for i, child := range children {
			if _, call := e.(*Call); call && i == 0 {
				continue
			}
			if _, collection := exec.ItemType(child.expr.Type()); collection {
				source = child.stats
				break
			}
		}
		if k := e.info().kernel; k != nil && k.Metrics.Traversals > 0 {
			if _, collection := exec.ItemType(e.Type()); collection {
				result.Items = source.Items
			}
		}
	}
	if !result.ItemBytes.Known() {
		result.ItemBytes = itemSize(e.Type())
	}
	return
}

func localMetrics(e Expr) exec.Metrics {
	switch e.(type) {
	case *ArrayExpr, *RecordExpr, *Function, *Call:
		return exec.Metrics{Work: 1, Allocations: 1}
	case *OperatorRef, *Blank, TypeExpr:
		return exec.Metrics{}
	default:
		return exec.Metrics{Work: 1}
	}
}

// emit constructs only the chosen operations, preserving lexical symbols
// and links to the input syntax. A failed preparation aborts compilation.
func (q *choice) emit() (Expr, error) {
	children := make([]Expr, len(q.inputs))
	for i, input := range q.inputs {
		child, err := input.emit()
		if err != nil {
			return nil, err
		}
		children[i] = child
	}
	var out Expr
	if q.rule == nil {
		out = rebuild(q.expr, children)
		out.info().kernel = q.kernel
	} else {
		fn, err := q.rule.Build(q.match)
		if err == nil && fn == nil {
			err = fmt.Errorf("missing implementation")
		}
		if err != nil {
			return nil, fmt.Errorf("%s: rewrite %s: %w", q.expr.Origin(), q.rule.Name, err)
		}
		out = q.replace(fn, children)
	}
	out.info().metrics = q.total.Metrics
	return out, nil
}

func (q *choice) replace(fn exec.CallFunc, children []Expr) Expr {
	root, rule, m := q.expr, q.rule, q.match
	k := *root.info().kernel
	k.Form, k.Call, k.Metrics = rule.Name, fn, rule.Metrics
	k.Overload.Eval = nil
	if len(m.Covered) == 1 {
		node := rebuild(root, children)
		node.info().kernel = &k
		return node
	}
	k.Children = make([]*exec.Kernel, len(m.Covered))
	for i, op := range m.Covered {
		k.Children[i] = op.info().kernel
	}
	k.Child, k.Route = nil, nil
	k.Laws = exec.Laws{}
	k.Left, k.Right = types.InvalidType, types.InvalidType
	var callee Expr
	if _, ok := root.(*Call); ok {
		callee, children = children[0], children[1:]
	} else {
		callee = &OperatorRef{Info: Info{origin: root.Origin(), typ: k.Callable, original: root.Original()}, Op: k.Op}
	}
	k.Args = make([]Type, len(children))
	for i, input := range children {
		k.Args[i] = input.Type()
	}
	out := &Call{Info: *root.info(), Callee: callee, Args: children, views: make([]*exec.Kernel, len(children))}
	out.kernel = &k
	if rule.guard != nil {
		out.guard = rule.guard(m, out)
	}
	return out
}

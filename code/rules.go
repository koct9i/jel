package code

import (
	"fmt"
	"slices"
	"strings"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Tier is explicit. Two applicable candidates in the best tier are ambiguous.
type Tier uint8

const (
	TierExact Tier = iota
	TierStructural
	TierGeneric
	TierDynamic
)

// CallConstraint requires a call on the substituted inputs and matches its
// result, which can supply variables for other constraints.
type CallConstraint struct {
	Callable lang.Pattern
	Args     []lang.Pattern
	Result   lang.Pattern
}

// CallRule describes a statically matched invocation. Build runs only for
// the unique winner and receives child code in Requires order.
type CallRule struct {
	Name            string
	Tier            Tier
	Callable        lang.Pattern
	Args            []lang.Pattern
	Requires        []CallConstraint
	Build           func(lang.Bindings, []*Binding) (*Binding, error)
	Implementations []Implementation
}

type ruleKey struct {
	kind  types.Kind
	op    lang.Op
	arity int
}

func keyOf(t types.Type, n int) ruleKey {
	k := ruleKey{kind: t.Kind(), arity: n}
	if op, ok := t.(*types.OperatorType); ok {
		k.op = op
	}
	return k
}

func (r Registry) candidates(t types.Type, n int) []CallRule {
	key := keyOf(t, n)
	a, b := r.rules[key], r.rules[ruleKey{arity: n}]
	if len(b) == 0 {
		return a
	}
	return slices.Concat(a, b)
}

func (r Registry) register(rule CallRule) error {
	if rule.Name == "" || rule.Build == nil || rule.Tier > TierDynamic {
		return fmt.Errorf("invalid call rule %q", rule.Name)
	}
	rule.Args = slices.Clone(rule.Args)
	rule.Requires = slices.Clone(rule.Requires)
	patterns := slices.Concat([]lang.Pattern{rule.Callable}, rule.Args)
	for i, req := range rule.Requires {
		rule.Requires[i].Args = slices.Clone(req.Args)
		patterns = append(patterns, req.Callable, req.Result)
		patterns = append(patterns, req.Args...)
	}
	rule.Implementations = slices.Clone(rule.Implementations)
	forms := map[string]bool{}
	for i, impl := range rule.Implementations {
		if impl.Name == "" || impl.Form == "" || forms[impl.Form] || impl.Build == nil || len(impl.Args) != len(rule.Args) {
			return fmt.Errorf("rule %s: invalid or duplicate implementation %q", rule.Name, impl.Form)
		}
		forms[impl.Form] = true
		rule.Implementations[i].Args = slices.Clone(impl.Args)
		patterns = append(patterns, impl.Args...)
	}
	for _, p := range patterns {
		if err := p.Check(); err != nil {
			return fmt.Errorf("rule %s: %w", rule.Name, err)
		}
	}
	head, op := rule.Callable.Head()
	key := ruleKey{head, op, len(rule.Args)}
	if rule.Tier == TierExact {
		t, ok := rule.Callable.Substitute(nil)
		args, complete := substitute(rule.Args, nil)
		if !ok || !complete {
			return fmt.Errorf("rule %s requires an exact signature", rule.Name)
		}
		if op, ok := t.(*types.OperatorType); ok && len(args) == 2 {
			for _, o := range r.ops[op].Overloads {
				if args[0].Equal(o.Left) && args[1].Equal(o.Right) {
					return fmt.Errorf("duplicate exact signature for %s %v", t, args)
				}
			}
		}
		for _, other := range r.rules[key] {
			if other.Tier == TierExact && other.matches(t, args, lang.Bindings{}) {
				return fmt.Errorf("duplicate exact signature for %s %v", t, args)
			}
		}
	}
	r.rules[key] = append(r.rules[key], rule)
	return nil
}

func substitute(ps []lang.Pattern, b lang.Bindings) ([]types.Type, bool) {
	ts := make([]types.Type, len(ps))
	for i, p := range ps {
		t, ok := p.Substitute(b)
		if !ok {
			return nil, false
		}
		ts[i] = t
	}
	return ts, true
}

func (r CallRule) matches(target types.Type, args []types.Type, b lang.Bindings) bool {
	if !r.Callable.Match(target, b) {
		return false
	}
	return matchArgs(r.Args, args, b)
}

func matchArgs(patterns []lang.Pattern, args []types.Type, b lang.Bindings) bool {
	if len(patterns) != len(args) {
		return false
	}
	for i, p := range patterns {
		if !p.Match(args[i], b) {
			return false
		}
	}
	return true
}

// Each successful constraint can supply variables for earlier constraints.
// Retain children in declaration order regardless of inference order.
func (c *Checker) constrain(reqs []CallConstraint, b lang.Bindings) ([]*Binding, error) {
	children := make([]*Binding, len(reqs))
	for remaining := len(reqs); remaining > 0; {
		before := remaining
		for i, req := range reqs {
			if children[i] != nil {
				continue
			}
			target, ready := req.Callable.Substitute(b)
			if !ready {
				continue
			}
			args, ready := substitute(req.Args, b)
			if !ready {
				continue
			}
			child, err := c.Resolve(target, args...)
			if err != nil {
				return nil, fmt.Errorf("constraint %d: %w", i+1, err)
			}
			if !req.Result.Match(child.Result, b) {
				want := req.Result.String()
				if t, ok := req.Result.Substitute(b); ok {
					want = t.String()
				}
				return nil, fmt.Errorf("constraint %d: %s returns %s, expected %s", i+1, target, child.Result, want)
			}
			children[i] = child
			remaining--
		}
		if remaining == before {
			return nil, fmt.Errorf("cannot infer callable constraint inputs")
		}
	}
	return children, nil
}

func (c *Checker) selectRule(target types.Type, args []types.Type) (*Binding, []Implementation, error) {
	rules := c.registry.candidates(target, len(args))
	var failure error
	for tier := TierExact; tier <= TierDynamic; tier++ {
		var winner CallRule
		var bindings lang.Bindings
		var children []*Binding
		var names []string
		var binary *Binding
		if op, ok := target.(*types.OperatorType); ok && tier == TierStructural && len(args) == 2 {
			var err error
			binary, err = c.parameterized(op, args[0], args[1])
			if err != nil {
				return nil, nil, err
			}
			if binary != nil {
				names = append(names, binary.Form)
			}
		}
		for _, rule := range rules {
			if rule.Tier != tier {
				continue
			}
			b := lang.Bindings{}
			if !rule.matches(target, args, b) {
				continue
			}
			kids, err := c.constrain(rule.Requires, b)
			if err != nil {
				if failure == nil {
					failure = fmt.Errorf("%s: %w", rule.Name, err)
				}
				continue
			}
			names = append(names, rule.Name)
			winner, bindings, children = rule, b, kids
		}
		if len(names) > 1 {
			slices.Sort(names)
			return nil, nil, fmt.Errorf("ambiguous rules %s", strings.Join(names, ", "))
		}
		if binary != nil {
			return binary, nil, nil
		}
		if len(names) == 1 {
			k, err := winner.Build(bindings, children)
			if err != nil {
				return nil, nil, err
			}
			if k == nil || k.Apply == nil || k.Form == "" {
				return nil, nil, fmt.Errorf("invalid code from %s", winner.Name)
			}
			bound := *k
			bound.Children = children

			return &bound, winner.Implementations, nil
		}
	}
	return nil, nil, failure
}

// Implementation is a costed alternative to a checked call rule. Its argument
// patterns further restrict the signature. Build reuses the resolved children.
type Implementation struct {
	Name    string
	Form    string
	Args    []lang.Pattern
	Metrics lang.Metrics
	Build   func(*Binding) lang.CallFunc
}

// Candidates returns equivalent implementations for the same checked
// signature, starting with the semantic rule in declaration order.
func (c *Checker) Candidates(k *Binding) []*Binding {
	if variants, ok := c.variants[k]; ok {
		return slices.Clone(variants)
	}
	return []*Binding{k}
}

// Baseline returns the checked rule before physical specialization.
func (c *Checker) Baseline(k *Binding) *Binding {
	if variants, ok := c.variants[k]; ok {
		return variants[0]
	}
	return k
}

func (c *Checker) implementations(base *Binding, impls []Implementation) (*Binding, error) {
	if len(impls) == 0 {
		return base, nil
	}
	all := []*Binding{base}
	names := map[string]bool{base.Name: true}
	for _, impl := range impls {
		if !matchArgs(impl.Args, base.Args, lang.Bindings{}) {
			continue
		}
		if impl.Form == base.Form {
			return nil, fmt.Errorf("duplicate code form %q", impl.Form)
		}
		if names[impl.Name] {
			return nil, fmt.Errorf("duplicate intrinsic name %q for %s", impl.Name, base.Signature())
		}
		names[impl.Name] = true
		k := *base
		k.Name, k.Factory = impl.Name, true
		k.Form, k.Metrics, k.Apply = impl.Form, impl.Metrics, impl.Build(base.Clone())
		if k.Apply == nil {
			return nil, fmt.Errorf("missing implementation for %q", impl.Form)
		}
		c.facts[&k] = c.facts[base]

		all = append(all, &k)
	}
	if len(all) == 1 {
		return base, nil
	}
	// Signature resolution retains the semantic baseline. Planning owns
	// cost policy and selects from these equivalent implementations.
	for _, k := range all {
		c.variants[k] = all
	}
	return base, nil
}

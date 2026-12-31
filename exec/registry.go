package exec

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

type LiftPolicy uint8

const (
	LiftNone LiftPolicy = iota
	LiftExact
)

// Rule either declines with (nil, nil), binds the complete operand types,
// or reports an error in its domain. Rules must be safe for concurrent use.
type Rule func(*Checker, Op, types.Type, types.Type) (*Code, error)

type Operation struct {
	Overloads []Overload
	Rules     []Rule
	Lift      LiftPolicy
}

// Registry is an immutable table of operations and application rules. Its zero value
// selects the built-ins.
type Registry struct {
	standard     bool
	ops          map[Op]Operation
	rules        map[ruleKey][]CallRule
	intrinsics   []Intrinsic
	intrinsicMap types.CollectionView
}

// NewRegistry snapshots a complete binary operation table and extends the
// built-in higher-order rules with the supplied call rules.
func NewRegistry(operations map[Op]Operation, rules ...CallRule) (Registry, error) {
	table := make(map[Op]Operation, len(operations))
	for _, op := range sortedOperations(operations) {
		operation := operations[op]
		if op == nil || !op.Valid() || operation.Lift > LiftExact {
			return Registry{}, fmt.Errorf("invalid operation %v or lift policy", op)
		}

		for i, o := range operation.Overloads {
			if err := o.Check(); err != nil {
				return Registry{}, fmt.Errorf("%s overload %d: %w", operatorLabel(op), i, err)
			}
			for _, other := range operation.Overloads[:i] {
				if o.Left.Equal(other.Left) && o.Right.Equal(other.Right) {
					return Registry{}, fmt.Errorf("duplicate overload for %s %s %s", o.Left, operatorLabel(op), o.Right)
				}
			}
		}
		for i, rule := range operation.Rules {
			if rule == nil {
				return Registry{}, fmt.Errorf("%s rule %d is nil", operatorLabel(op), i)
			}
		}
		operation.Overloads = slices.Clone(operation.Overloads)
		operation.Rules = slices.Clone(operation.Rules)
		table[op] = operation
	}
	r := Registry{ops: table, rules: make(map[ruleKey][]CallRule)}
	for _, rule := range append(builtinCallRules(), rules...) {
		if err := r.register(rule); err != nil {
			return Registry{}, err
		}
	}
	r.intrinsics = nativeIntrinsics(table)
	var err error
	r.intrinsicMap, err = buildIntrinsicMap(r.intrinsics)
	if err != nil {
		return Registry{}, err
	}
	return r, nil
}

// Builtins returns independent declarations for hosts to extend before
// constructing a registry.
func Builtins() map[Op]Operation {
	return builtinOperations()
}

var defaults = func() Registry {
	r, err := NewRegistry(Builtins())
	if err != nil {
		panic(err)
	}
	r.standard = true
	return r
}()

// Checker caches bindings for one compilation. A Registry can create many
// independent checkers for concurrent compilations.
type Checker struct {
	facts    map[*Code]codeFacts
	registry Registry
	lift     bool
	cache    map[signatureKey][]*Code
	variants map[*Code][]*Code
	active   map[signatureKey][]signature
	builders map[*Code]func([]*Code) (*Code, error)
}

type signatureKey struct {
	ruleKey
	lift bool
}
type signature struct {
	target types.Type
	args   []types.Type
}

func (r Registry) Checker() *Checker {
	if r.ops == nil {
		r = defaults
	}
	return &Checker{registry: r, lift: true, facts: make(map[*Code]codeFacts),
		cache: make(map[signatureKey][]*Code), active: make(map[signatureKey][]signature),
		variants: make(map[*Code][]*Code),
		builders: make(map[*Code]func([]*Code) (*Code, error)),
	}
}

// Resolve checks an application in a fresh session. Reuse a Checker when
// resolving several signatures that should share cached code.
func (r Registry) Resolve(target types.Type, args ...types.Type) (*Code, error) {
	return r.Checker().Resolve(target, args...)
}

// ResolveAs checks the required output even when the input signature was cached.
func (c *Checker) ResolveAs(result, target types.Type, args ...types.Type) (*Code, error) {
	k, err := c.Resolve(target, args...)
	if err != nil {
		return nil, err
	}
	if !k.Result.AssignableTo(result) {
		return nil, fmt.Errorf("%s %v returns %s, expected %s", target, args, k.Result, result)
	}
	return k, nil
}

// Resolve binds an application from its static types. Treat the returned
// code as immutable. No callable or captured value enters the cache.
func (c *Checker) Resolve(target types.Type, args ...types.Type) (*Code, error) {
	if err := target.Check(); err != nil {
		return nil, err
	}
	for _, t := range args {
		if err := t.Check(); err != nil {
			return nil, err
		}
	}
	key := signatureKey{keyOf(target, len(args)), c.lift}
	for _, k := range c.cache[key] {
		if k.Callable.Equal(target) && slices.EqualFunc(k.Args, args, types.Type.Equal) {
			return k, nil
		}
	}
	active := c.active[key]
	for _, s := range active {
		if s.target.Equal(target) && slices.EqualFunc(s.args, args, types.Type.Equal) {
			return nil, fmt.Errorf("recursive resolution of %s %v", target, args)
		}
	}
	c.active[key] = append(active, signature{target, args})
	defer func() { c.active[key] = active }()
	k, impls, err := c.resolve(target, args)
	if err != nil {
		return nil, fmt.Errorf("%s %v: %w", target, args, err)
	}
	if k == nil {
		if op, ok := target.(*types.OperatorType); ok && len(args) == 2 {
			return nil, fmt.Errorf("unsupported %s %s %s", args[0], operatorLabel(op), args[1])
		}
		return nil, fmt.Errorf("unsupported call %s %v", target, args)
	}
	if err := k.Result.Check(); err != nil {
		return nil, err
	}
	// A host rule may reuse its declaration across concurrent checkers.
	original := k
	bound := *k
	k = &bound
	c.facts[k] = c.facts[original]
	c.builders[k] = c.builders[original]
	k.Callable = target
	k.Args = slices.Clone(args)
	if op, ok := target.(*types.OperatorType); ok {
		k.Op = op
	}
	if k.Metrics == (Metrics{}) {
		k.Metrics = Metrics{Work: 1}
	}
	if k.intrinsic == "" {
		k.intrinsic, k.factory = "jel.code."+k.Form+".v1", true
	}
	k, err = c.implementations(k, impls)
	if err != nil {
		return nil, err
	}
	c.cache[key] = append(c.cache[key], k)
	return k, nil
}

func (c *Checker) resolve(target types.Type, args []types.Type) (*Code, []Implementation, error) {
	if p, ok := target.(*types.PartialType); ok {
		k, err := c.bindPartial(p, args)
		return k, nil, err
	}
	op, isOp := target.(*types.OperatorType)
	if isOp && len(args) == 2 {
		for _, o := range c.registry.ops[op].Overloads {
			if o.Left.Equal(args[0]) && o.Right.Equal(args[1]) {
				k := &Code{Op: op, Overload: o, intrinsic: op.Name(), Form: "native"}
				c.facts[k] = codeFacts{standard: c.registry.standard}
				return k, nil, nil
			}
		}
	}
	k, impls, err := c.selectRule(target, args)
	if k == nil && err == nil {
		k, err = c.fallback(target, args)
	}
	return k, impls, err
}

func (c *Checker) fallback(target types.Type, args []types.Type) (*Code, error) {
	switch t := target.(type) {
	case *types.OperatorType:
		if t.Builtin() {
			return c.builtin(t, args)
		}
		if len(args) != 2 {
			return nil, fmt.Errorf("expected 2 arguments, got %d", len(args))
		}
		if c.lift && c.registry.ops[t].Lift == LiftExact {
			return c.liftCode(t, args[0], args[1])
		}
		return nil, nil
	case *types.FunctionType:
		return bindFunction(t, args)
	case *types.MapType:
		return bindLookup(t, args)
	default:
		return nil, fmt.Errorf("call compilation is not implemented for %s", target)
	}
}

func (c *Checker) parameterized(op Op, left, right types.Type) (*Code, error) {
	operation := c.registry.ops[op]
	var match *Code
	for _, rule := range operation.Rules {
		k, err := rule(c, op, left, right)
		if err != nil {
			return nil, err
		}
		if k == nil {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("ambiguous rules %q and %q", match.Form, k.Form)
		}
		if err := k.Overload.Check(); err != nil {
			return nil, err
		}
		if k.Op != op || k.Form == "" || !k.Left.Equal(left) || !k.Right.Equal(right) {
			return nil, fmt.Errorf("rule returned inconsistent code")
		}
		match = k
	}
	return match, nil
}

func (c *Checker) Lookup(op Op, args ...types.Type) (*Executor, error) {
	return c.registry.Lookup(op, args...)
}
func (c *Checker) LookupField(base types.Type, name string) (*Executor, error) {
	return LookupField(base, name)
}

func (c *Checker) Fusion(form string, codes ...*Code) *Code {
	if len(codes) != 2 {
		return nil
	}
	outer, inner := codes[0], codes[1]
	valid := form == "ScaleShift" && c.canScaleShift(inner, outer) || form == "array.compare" && c.canFuseArrayComparison(inner, outer)
	if !valid {
		return nil
	}
	out := &Code{Op: outer.Op, Callable: outer.Callable, Args: []types.Type{inner.Args[0], inner.Args[1], outer.Args[1]}, Children: []*Code{outer, inner}, Overload: Overload{Result: outer.Result}, Form: form, Metrics: Metrics{Work: 3, Allocations: 1, Traversals: 1}, ElementOps: 2, intrinsic: "jel.code." + form + ".v1", factory: true}
	return out
}

// NewChecker exposes expressions and local planning facts to the compiler.
func (r Registry) NewChecker(resolver types.Resolver) lang.Checker {
	return newExpressionChecker(r.Checker(), resolver)
}

// These facts belong to the concrete engine and never enter shared code
// descriptors or inspection copies. They establish fusion provenance.
type codeFacts struct{ standard, lifted bool }

func sortedOperations(operations map[Op]Operation) []Op {
	ordered := slices.Collect(maps.Keys(operations))
	slices.SortFunc(ordered, func(a, b Op) int {
		if a == b {
			return 0
		}
		if a == nil {
			return -1
		}
		if b == nil {
			return 1
		}
		return cmp.Compare(a.Name(), b.Name())
	})
	return ordered
}

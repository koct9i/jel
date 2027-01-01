package exec

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Environment supplies the checked schemas and concrete intrinsic snapshot for
// an executable expression. Preparation never selects operation implementations.
type Environment struct {
	Input      types.Type
	Names      map[string]types.Type
	Types      types.Resolver
	Intrinsics types.CollectionView
	Provider   lang.Provider
}

type lexical struct {
	current *symbol
	names   map[string]*symbol
}

func (s lexical) nested() lexical { s.names = maps.Clone(s.names); return s }

type staticValue struct {
	value          any
	known, factory bool
}
type preparation struct {
	*Program
	env      Environment
	builtins map[string]*symbol
	entries  map[string]map[string]lang.Intrinsic
	statics  map[expr.Expr]staticValue
}

// Prepare validates the executable vocabulary, binds lexical references and
// prepares pure constructors and providers. The supplied tree stays immutable.
func Prepare(root expr.Expr, env Environment) (*Program, error) {
	if _, err := expr.NewTree(root); err != nil {
		return nil, err
	}
	if env.Input != nil {
		if err := env.Input.Check(); err != nil {
			return nil, fmt.Errorf("input schema: %w", err)
		}
	}
	p := &Program{root: clone(root, make(map[expr.Expr]expr.Expr), make(map[expr.Expr]bool)), names: make(map[string]*symbol), bindings: make(map[expr.Expr]binding)}
	s := lexical{names: make(map[string]*symbol)}
	if env.Input != nil {
		p.current = &symbol{name: "$", typ: env.Input}
		s.current = p.current
	}
	for _, name := range sortedKeys(env.Names) {
		if !expr.ValidIdentifier(name) {
			return nil, fmt.Errorf("invalid external variable name %q", name)
		}
		if err := env.Names[name].Check(); err != nil {
			return nil, fmt.Errorf("$%s: %w", name, err)
		}
		sym := &symbol{name: "$" + name, typ: env.Names[name]}
		p.names[name], s.names[name] = sym, sym
	}
	c := &preparation{Program: p, env: env, builtins: make(map[string]*symbol), entries: make(map[string]map[string]lang.Intrinsic), statics: make(map[expr.Expr]staticValue)}
	if env.Intrinsics != nil {
		if !env.Intrinsics.Type().Equal(lang.IntrinsicMapType) {
			return nil, fmt.Errorf("invalid intrinsic map schema")
		}
		for entry, err := range env.Intrinsics.Entries(context.Background()) {
			if err != nil {
				return nil, err
			}
			key, ok := types.AsRecord(entry.Key)
			if !ok {
				return nil, fmt.Errorf("invalid intrinsic key")
			}
			name, named := key["name"].(string)
			sig, typed := key["signature"].(*types.FuncType)
			fn, callable := entry.Value.(lang.FuncValue)
			if !named || !typed || sig == nil || !callable || fn.Signature == nil || !sig.Equal(fn.Signature) {
				return nil, fmt.Errorf("invalid intrinsic entry %q", name)
			}
			intrinsic := lang.Intrinsic{Name: name, Func: fn.Named(name), Factory: fn.Factory()}
			if err := intrinsic.Check(); err != nil {
				return nil, err
			}
			id, err := types.KeyID(sig)
			if err != nil {
				return nil, err
			}
			if c.entries[name] == nil {
				c.entries[name] = make(map[string]lang.Intrinsic)
			}
			if _, exists := c.entries[name][id]; exists {
				return nil, fmt.Errorf("duplicate intrinsic %q", name)
			}
			c.entries[name][id] = intrinsic
		}
	}
	if err := c.bind(p.root, s); err != nil {
		return nil, err
	}
	if err := c.prepare(p.root); err != nil {
		return nil, err
	}
	return p, nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
func clone(e expr.Expr, seen map[expr.Expr]expr.Expr, lexical map[expr.Expr]bool) expr.Expr {
	if copy := seen[e]; copy != nil && !hasLexicalRefs(e, lexical) {
		return copy
	}
	children := expr.Children(e)
	for i, child := range children {
		children[i] = clone(child, seen, lexical)
	}
	copy := expr.Rebuild(e, children)
	seen[e] = copy
	return copy
}

func hasLexicalRefs(e expr.Expr, cache map[expr.Expr]bool) bool {
	if found, ok := cache[e]; ok {
		return found
	}
	found := false
	if ref, ok := e.(*expr.Ref); ok {
		found = !ref.Builtin
	}
	for _, child := range expr.Children(e) {
		found = hasLexicalRefs(child, cache) || found
	}
	cache[e] = found
	return found
}

func (c *preparation) intrinsic(name string, sig *types.FuncType) (lang.Intrinsic, error) {
	id, err := types.KeyID(sig)
	if err != nil {
		return lang.Intrinsic{}, err
	}
	if entry, ok := c.entries[name][id]; ok {
		return entry, nil
	}
	return lang.Intrinsic{}, fmt.Errorf("unknown intrinsic %q with signature %s", name, sig)
}

func (c *preparation) builtin(name string) (*symbol, error) {
	if sym := c.builtins[name]; sym != nil {
		return sym, nil
	}
	var sym *symbol
	if name == "intr" && c.env.Intrinsics != nil {
		sym = &symbol{name: name, typ: lang.IntrinsicMapType, builtin: true, value: c.env.Intrinsics}
	} else if constant, ok := lang.Builtin(name); ok {
		sym = &symbol{name: name, typ: constant.Type, builtin: true, constant: true, value: constant.Value}
	} else if typ, err := c.env.Types.Resolve(name); err == nil {
		sym = &symbol{name: name, typ: types.TypeType, builtin: true, constant: true, value: typ}
	}
	if sym == nil {
		return nil, fmt.Errorf("unknown builtin %q", name)
	}
	c.builtins[name] = sym
	return sym, nil
}

func (c *preparation) bind(e expr.Expr, s lexical) error {
	if _, blank := e.(*expr.Blank); blank {
		return nil
	}
	if e.Type() == nil {
		return fmt.Errorf("%s: executable expression has no type", e.Origin())
	}
	if err := e.Type().Check(); err != nil {
		return fmt.Errorf("%s: executable type: %w", e.Origin(), err)
	}
	state := binding{}
	switch n := e.(type) {
	case expr.TypeExpr:
		return n.Resolved().Check()
	case *expr.Ref:
		var err error
		if n.Builtin {
			state.symbol, err = c.builtin(n.Name)
		} else if n.Name == "" {
			state.symbol = s.current
		} else {
			state.symbol = s.names[n.Name]
			if state.symbol == nil {
				state.symbol, err = c.builtin(n.Name)
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", n.Origin(), err)
		}
		if state.symbol == nil {
			return fmt.Errorf("%s: unbound reference $%s", n.Origin(), n.Name)
		}
		if !state.symbol.typ.Equal(n.Type()) {
			return fmt.Errorf("%s: reference type does not match %s", n.Origin(), state.symbol.typ)
		}
	case *expr.Number:
		value, err := strconv.ParseFloat(n.Text, 64)
		if err != nil {
			return err
		}
		state.value, state.constant = value, true
	case *expr.Func:
		sig, ok := n.Type().(*types.FuncType)
		if !ok || len(sig.Parameters()) != len(n.Params) {
			return fmt.Errorf("invalid function signature")
		}
		s = s.nested()
		for i, param := range n.Params {
			sym := &symbol{name: "$" + param.Name, typ: sig.Parameters()[i]}
			s.names[param.Name] = sym
			state.parameters = append(state.parameters, sym)
			if param.Context {
				s.current = sym
			}
		}
		if err := c.bind(n.Body, s); err != nil {
			return err
		}
	case *expr.Block:
		s = s.nested()
		for _, item := range n.Bindings {
			if err := c.bind(item.Value, s); err != nil {
				return err
			}
			typ := item.Value.Type()
			if item.Type != nil {
				typ = item.Type.Resolved()
			}
			sym := &symbol{name: "$" + item.Name, typ: typ}
			if value, known := c.literal(item.Value); known {
				sym.value, sym.constant = value, true
			}
			s.names[item.Name] = sym
			state.parameters = append(state.parameters, sym)
		}
		if err := c.bind(n.Result, s); err != nil {
			return err
		}
	case *expr.Int, *expr.Str, *expr.Bool, *expr.Null, *expr.None, *expr.OperatorRef,
		*expr.ListExpr, *expr.TupleExpr, *expr.RecordExpr, *expr.MapExpr, *expr.Ascription, *expr.Guard, *expr.Call:
		for _, child := range expr.Children(e) {
			if err := c.bind(child, s); err != nil {
				return err
			}
		}
		if call, ok := e.(*expr.Call); ok {
			for _, arg := range call.Args {
				if _, blank := arg.(*expr.Blank); blank {
					if _, partial := call.Type().(*types.PartialType); !partial {
						return fmt.Errorf("%s: partial construction requires a partial type", call.Origin())
					}
				}
			}
			if name, _, args, named := call.Intrinsic(); named {
				inputs := make([]types.Type, len(args))
				for i, arg := range args {
					inputs[i] = arg.Type()
				}
				entry, err := c.intrinsic(name, types.Signature(inputs, call.Type()))
				if err != nil {
					return err
				}
				fn := entry.Func
				state.fn = &fn
			}
		}
		if guard, ok := e.(*expr.Guard); ok {
			inputs := make([]types.Type, len(guard.Checks))
			for i, ref := range guard.Checks {
				inputs[i] = ref.Type()
			}
			entry, err := c.intrinsic(guard.Predicate, types.Signature(inputs, types.BoolType))
			if err != nil {
				return err
			}
			fn := entry.Func
			state.fn = &fn
		}
	default:
		return fmt.Errorf("%s: source operation %T requires planning", e.Origin(), e)
	}
	c.bindings[e] = state
	return nil
}

func (c *preparation) literal(e expr.Expr) (any, bool) {
	switch n := e.(type) {
	case *expr.Int:
		return n.N, true
	case *expr.Number:
		return c.bindings[e].value, true
	case *expr.Str:
		return n.Text, true
	case *expr.Bool:
		return n.Value, true
	case *expr.Null:
		return nil, true
	case *expr.None:
		return types.NoneValue{}, true
	case *expr.OperatorRef:
		return lang.OperatorValue{Op: n.Op}, true
	case expr.TypeExpr:
		return n.Resolved(), true
	case *expr.Ref:
		if sym := c.bindings[e].symbol; sym != nil && sym.constant {
			return sym.value, true
		}
	case *expr.Ascription:
		return c.literal(n.Expr)
	}
	return nil, false
}

func (c *preparation) static(e expr.Expr) (staticValue, error) {
	if value, ok := c.statics[e]; ok {
		return value, nil
	}
	value := staticValue{}
	if literal, known := c.literal(e); known {
		value = staticValue{value: literal, known: true}
	} else {
		switch n := e.(type) {
		case *expr.Ascription:
			return c.static(n.Expr)
		case *expr.Call:
			if state := c.bindings[e]; state.fn != nil {
				if state.fn.Factory() {
					_, _, args, _ := n.Intrinsic()
					made, err := c.factory(*state.fn, args, n.Type(), n.Origin())
					if err != nil {
						return value, err
					}
					value = made
				}
				break
			}
			if ref, ok := n.Callee.(*expr.Ref); ok && ref.Builtin && ref.Name == "require" && len(n.Args) == 2 {
				if intr, ok := n.Args[0].(*expr.Ref); ok && intr.Builtin && intr.Name == "intr" {
					if key, ok := n.Args[1].(*expr.RecordExpr); ok {
						name, named := key.Fields["name"].(*expr.Str)
						typ, typed := key.Fields["signature"].(expr.TypeExpr)
						if named && typed {
							if sig, ok := typ.Resolved().(*types.FuncType); ok {
								entry, err := c.intrinsic(name.Text, sig)
								if err != nil {
									return value, err
								}
								value = staticValue{value: entry.Func, known: true, factory: entry.Factory}
							}
						}
					}
				}
			}
			if !value.known {
				callee, err := c.static(n.Callee)
				if err != nil {
					return value, err
				}
				if callee.known && callee.factory {
					made, err := c.factory(callee.value.(lang.FuncValue), n.Args, n.Type(), n.Origin())
					if err != nil {
						return value, err
					}
					value = made
				}
			}
		}
	}
	c.statics[e] = value
	return value, nil
}

func (c *preparation) factory(fn lang.FuncValue, operands []expr.Expr, result types.Type, origin string) (staticValue, error) {
	args := make([]any, len(operands))
	for i, arg := range operands {
		value, err := c.static(arg)
		if err != nil || !value.known {
			return staticValue{}, err
		}
		args[i] = value.value
	}
	value, err := fn.Apply(&lang.Run{Context: context.Background()}, fn, args)
	if err != nil {
		return staticValue{}, fmt.Errorf("%s: kernel constructor: %w", origin, err)
	}
	made, ok := value.(lang.FuncValue)
	if !ok || made.Signature == nil || made.Apply == nil || !made.Signature.Equal(result) {
		return staticValue{}, fmt.Errorf("constructor returned an invalid kernel function")
	}
	return staticValue{value: made, known: true}, nil
}

func (c *preparation) prepare(root expr.Expr) error {
	preparedFuncs := make(map[expr.Expr]lang.FuncValue)
	var prepareFunc func(expr.Expr, lang.FuncValue) (lang.FuncValue, error)
	prepareFunc = func(e expr.Expr, fn lang.FuncValue) (lang.FuncValue, error) {
		if prepared, ok := preparedFuncs[e]; ok {
			return prepared, nil
		}
		// Locations wrap invocation errors and do not change kernel selection.
		// Share preparation of the actual expression across located call sites.
		if call, ok := e.(*expr.Call); ok {
			if name, _, args, intrinsic := call.Intrinsic(); intrinsic && name == "jel.at.v1" && len(args) == 2 {
				value, err := c.static(args[1])
				if err != nil {
					return lang.FuncValue{}, err
				}
				if local, ok := value.value.(lang.FuncValue); value.known && ok {
					prepared, err := prepareFunc(args[1], local)
					if err != nil {
						return lang.FuncValue{}, err
					}
					origin, err := c.static(args[0])
					if err != nil {
						return lang.FuncValue{}, err
					}
					text, ok := origin.value.(string)
					if !origin.known || !ok {
						return lang.FuncValue{}, fmt.Errorf("location constructor requires a constant string")
					}
					return prepared.At(text), nil
				}
			}
		}
		if c.env.Provider == nil {
			return fn, nil
		}
		prepared, accepted, err := c.env.Provider.Prepare(expr.Clone(e), fn)
		if err != nil {
			return lang.FuncValue{}, err
		}
		if !accepted {
			preparedFuncs[e] = fn
			return fn, nil
		}
		if prepared.Apply == nil || prepared.Signature == nil || !prepared.Type().Equal(fn.Type()) {
			return lang.FuncValue{}, fmt.Errorf("provider accepted an expression with an invalid function")
		}
		preparedFuncs[e] = prepared
		return prepared, nil
	}
	seen := make(map[expr.Expr]bool)
	var visit func(expr.Expr) error
	visit = func(e expr.Expr) error {
		if seen[e] {
			return nil
		}
		seen[e] = true
		value, err := c.static(e)
		if err != nil {
			return err
		}
		if value.known {
			if fn, ok := value.value.(lang.FuncValue); ok {
				if !value.factory {
					fn, err = prepareFunc(e, fn)
					if err != nil {
						return err
					}
				}
				state := c.bindings[e]
				state.value, state.constant = fn, true
				c.bindings[e] = state
				return nil
			}
			if _, ok := e.(*expr.Number); ok {
				state := c.bindings[e]
				state.value, state.constant = value.value, true
				c.bindings[e] = state
			}
		}
		for _, child := range expr.Children(e) {
			if err := visit(child); err != nil {
				return err
			}
		}
		if _, ok := e.(*expr.Call); ok && c.bindings[e].fn != nil {
			state := c.bindings[e]
			fn := *state.fn
			if !fn.Factory() {
				fn, err = prepareFunc(e, fn)
				if err != nil {
					return err
				}
			}
			state.fn = &fn
			c.bindings[e] = state
		}

		return nil
	}
	return visit(root)
}

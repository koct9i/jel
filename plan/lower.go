package plan

import (
	"fmt"
	"strconv"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

type staticValue struct {
	value          any
	known, factory bool
	name           string
}

// schemaNames gives otherwise unnamed declarations deterministic references
// derived solely from the input environment, not from planner decisions.
func (c *compilation) schemaNames(input types.Type, names map[string]types.Type) error {
	seen := make(map[types.Type]bool)
	var visit func(types.Type) error
	visit = func(t types.Type) error {
		if seen[t] {
			return nil
		}
		seen[t] = true
		needs := t.Kind() == types.KindNominal
		if op, ok := t.(*types.OperatorType); ok {
			named, err := lang.NamedOperator(op.Name())
			needs = err != nil || named != op
		}
		if needs {
			if _, found := c.Types.NameOf(t); !found {
				for index := 0; ; index++ {
					name := "__jel_type_" + strconv.Itoa(index)
					if _, err := c.Types.Resolve(name); err == nil {
						continue
					}
					next, err := c.Types.With(map[string]types.Type{name: t})
					if err != nil {
						return err
					}
					c.Types = next
					break
				}
			}
		}
		if t.Kind() == types.KindRecord {
			fields := t.Fields()
			for _, name := range sortedKeys(fields) {
				if err := visit(fields[name]); err != nil {
					return err
				}
			}
		} else {
			for _, arg := range t.Args() {
				if err := visit(arg); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if input != nil {
		if err := visit(input); err != nil {
			return err
		}
	}
	for _, name := range sortedKeys(names) {
		if err := visit(names[name]); err != nil {
			return err
		}
	}
	if _, ok := c.Operations.(lang.IntrinsicSource); ok {
		if _, err := c.intrinsicEntries(""); err != nil {
			return err
		}
		for _, name := range sortedKeys(c.intrinsics) {
			// A Map promises no enumeration order. Semantic type keys keep
			// generated aliases stable in the same declaration environment.
			signatures := make(map[string]types.Type)
			for _, entry := range c.intrinsics[name] {
				key, err := types.KeyID(entry.Func.Signature)
				if err != nil {
					return err
				}
				signatures[key] = entry.Func.Signature
			}
			for _, key := range sortedKeys(signatures) {
				if err := visit(signatures[key]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func typed[E expr.Expr](e E, t types.Type) E { e.SetType(t); return e }

func (c *compilation) literal(value any) (expr.Expr, error) {
	switch v := value.(type) {
	case string:
		return typed(&expr.Str{Text: v}, types.StrType), nil
	case int64:
		return typed(&expr.Int{N: v}, types.IntType), nil
	case bool:
		return typed(&expr.Bool{Value: v}, types.BoolType), nil
	case nil:
		return typed(&expr.Null{}, types.NullType), nil
	case types.NoneValue:
		return typed(&expr.None{}, types.NoneType), nil
	case types.Type:
		return c.typeSyntax(v, "")
	default:
		return nil, fmt.Errorf("unserializable kernel parameter %T", value)
	}
}

func (c *compilation) constructor(name string, result *types.FuncType, args ...expr.Expr) (expr.Expr, error) {
	params := make([]types.Type, len(args))
	for i, arg := range args {
		params[i] = arg.Type()
	}
	return c.intrinsicCall(name, types.Signature(params, result), args)
}

// Generated calls retain their result selector in syntax. Parameterized families
// and result overloads can then recover the complete key after JSON loading.
func (c *compilation) intrinsicCall(name string, sig *types.FuncType, args []expr.Expr) (*expr.Call, error) {
	entry, err := c.resolveIntrinsic(name, sig)
	if err != nil {
		return nil, err
	}
	typ, err := c.typeSyntax(sig.Result(), "")
	if err != nil {
		return nil, err
	}
	call := typed(namedCall(name, typ, args), sig.Result())
	c.state(call).intrinsic = &entry
	return call, nil
}

// materialize binds an already executable backend expression in this
// compilation. Its structure is the complete selected implementation.
func (c *compilation) materialize(implementation *lang.Implementation) (expr.Expr, error) {
	if tree := c.implementationTrees[implementation]; tree != nil {
		return tree, nil
	}
	if err := implementation.Check(); err != nil {
		return nil, err
	}
	syntax, ok := implementation.Expr.(expr.Expr)
	if !ok {
		return nil, fmt.Errorf("backend returned unsupported expression %T", implementation.Expr)
	}
	if _, err := expr.NewTree(syntax); err != nil {
		return nil, err
	}
	tree, err := c.resolve(syntax, scope{resolver: c.Types, names: map[string]*symbol{}})
	if err != nil {
		return nil, err
	}
	if _, err = c.check(tree); err != nil {
		return nil, err
	}
	if !tree.Type().Equal(implementation.Signature()) {
		return nil, fmt.Errorf("backend expression changed its checked signature")
	}
	tree = c.expand(tree)
	if c.implementationTrees == nil {
		c.implementationTrees = map[*lang.Implementation]expr.Expr{}
	}
	c.implementationTrees[implementation] = tree
	return tree, nil
}

func (c *compilation) static(e expr.Expr) (staticValue, error) {
	if c.staticValues == nil {
		c.staticValues = make(map[expr.Expr]staticValue)
	}
	if value, ok := c.staticValues[e]; ok {
		return value, nil
	}
	a := c.state(e)
	value := staticValue{}
	if constant, known := c.constantValue(e); known {
		value = staticValue{value: constant, known: true}
	} else {
		switch n := e.(type) {
		case *expr.Ascription:
			if a.view == nil {
				v, err := c.static(n.Expr)
				if err != nil {
					return value, err
				}
				value = v
			}
		case *expr.Call:
			if entry := a.intrinsic; entry != nil {
				if entry.Factory {
					_, _, args, _ := n.Intrinsic()
					var err error
					value, err = c.staticFactory(args, n.Type())
					if err != nil {
						return value, err
					}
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
								entry, err := c.resolveIntrinsic(name.Text, sig)
								if err != nil {
									return value, err
								}
								value = staticValue{value: entry.Func, known: true, factory: entry.Factory, name: entry.Name}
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
					value, err = c.staticFactory(n.Args, n.Type())
					if err != nil {
						return value, err
					}
				}
			}
		}
	}
	c.staticValues[e] = value
	return value, nil
}

func (c *compilation) staticFactory(operands []expr.Expr, resultType types.Type) (staticValue, error) {
	for _, arg := range operands {
		item, err := c.static(arg)
		if err != nil || !item.known {
			return staticValue{}, err
		}
	}
	// Planning proves that a constructor is static from its declaration. Only
	// exec.Prepare may invoke it and validate the returned implementation.
	signature, ok := resultType.(*types.FuncType)
	if !ok {
		return staticValue{}, fmt.Errorf("constructor must return a function")
	}
	return staticValue{value: lang.FuncValue{Signature: signature}, known: true}, nil
}

func (c *compilation) contextFunc(body expr.Expr, item *symbol) *expr.Func {
	name := c.freshName("__jel_context_")
	fn := &expr.Func{Params: []expr.Parameter{{Name: name, Context: true}}, Body: body}
	fn.SetType(types.Signature([]types.Type{item.typ}, body.Type()))
	c.state(fn).symbols = []*symbol{item}
	return fn
}

func (c *compilation) lowerView(e expr.Expr, view *lang.Implementation, want types.Type) (expr.Expr, error) {
	value, err := c.lower(e)
	if err != nil {
		return nil, err
	}
	if view == nil {
		return value, nil
	}
	implementation, err := c.materialize(view)
	if err != nil {
		return nil, err
	}
	return c.constructor("jel.bind.v1", want.(*types.FuncType), implementation, value)
}

func (c *compilation) lower(e expr.Expr) (expr.Expr, error) {
	constant, err := c.static(e)
	if err != nil {
		return nil, err
	}
	if constant.known {
		if _, ok := constant.value.(lang.FuncValue); ok {
			return e, nil
		}
	}
	a := c.state(e)
	if construction(e) {
		children := expr.Children(e)
		expected, _, err := childTypes(e, e.Type())
		if err != nil {
			return nil, err
		}
		for i, child := range children {
			var view *lang.Implementation
			if i < len(a.views) {
				view = a.views[i]
			}
			children[i], err = c.lowerView(child, view, expected[i])
			if err != nil {
				return nil, err
			}
		}
		out := c.rebuild(e, children)
		c.state(out).views = nil
		actual := make([]types.Type, len(children))
		for i, child := range children {
			actual[i] = child.Type()
		}
		inferred, err := constructionType(out, actual)
		if err != nil || !inferred.Equal(e.Type()) {
			return c.explicitType(out, e.Type())
		}
		return out, nil
	}
	if n, ok := e.(*expr.Guard); ok {
		if err := c.guardPredicate(n); err != nil {
			return nil, err
		}
	}
	if n, ok := e.(*expr.Func); ok {
		result := n.Type().(*types.FuncType).Result()
		body, err := c.lowerView(n.Body, a.view, result)
		if err != nil {
			return nil, err
		}
		if !body.Type().Equal(result) {
			body, err = c.explicitType(body, result)
			if err != nil {
				return nil, err
			}
		}
		out := c.rebuild(e, []expr.Expr{body}).(*expr.Func)
		c.state(out).view = nil
		// Lowered call signatures must stand on their own. Inference through
		// source applications may no longer be available after serialization.
		for i := range out.Params {
			if out.Params[i].Type == nil {
				out.Params[i].Type, err = c.typeSyntax(a.symbols[i].typ, n.Origin())
				if err != nil {
					return nil, err
				}
			}
		}
		return out, nil
	}
	if n, ok := e.(*expr.Block); ok {
		children := make([]expr.Expr, 0, len(n.Bindings)+1)
		for i, b := range n.Bindings {
			value, err := c.lowerView(b.Value, a.views[i], a.symbols[i].typ)
			if err != nil {
				return nil, err
			}
			children = append(children, value)
		}
		value, err := c.lowerView(n.Result, a.view, n.Type())
		if err != nil {
			return nil, err
		}
		if !value.Type().Equal(n.Type()) {
			value, err = c.explicitType(value, n.Type())
			if err != nil {
				return nil, err
			}
		}
		children = append(children, value)
		out := c.rebuild(e, children).(*expr.Block)
		c.state(out).views = nil
		c.state(out).view = nil
		for i := range out.Bindings {
			if out.Bindings[i].Type == nil {
				out.Bindings[i].Type, err = c.typeSyntax(a.symbols[i].typ, n.Origin())
				if err != nil {
					return nil, err
				}
			}
		}
		return out, nil
	}
	if n, ok := e.(*expr.Ascription); ok {
		value, err := c.lowerView(n.Expr, a.view, n.Type())
		if err != nil {
			return nil, err
		}
		if existing, ok := value.(*expr.Ascription); ok && existing.TypeExpr.Resolved().Equal(n.Type()) {
			existing.SetOriginal(n.Original())
			existing.SetOrigin(n.Origin())
			return existing, nil
		}
		out := c.rebuild(e, []expr.Expr{value})
		c.state(out).view = nil
		return out, nil
	}
	if n, ok := e.(*expr.Call); ok && a.intrinsic != nil {
		_, selector, operands, _ := n.Intrinsic()
		args := make([]expr.Expr, len(operands))
		params := a.intrinsic.Func.Signature.Parameters()
		for i, arg := range operands {
			var view *lang.Implementation
			if len(a.views) > i {
				view = a.views[i]
			}
			value, err := c.lowerView(arg, view, params[i])
			if err != nil {
				return nil, err
			}
			args[i] = value
		}
		children := []expr.Expr{n.Callee}
		if selector != nil {
			children = append(children, selector)
		}
		out := c.rebuild(e, append(children, args...))
		c.state(out).views = nil
		return out, nil
	}
	if n, ok := e.(*expr.Call); ok {
		callee, err := c.static(n.Callee)
		if err != nil {
			return nil, err
		}
		if callee.known {
			if fn, ok := callee.value.(lang.FuncValue); ok {
				if name := callee.name; name != "" && n.Type().Kind() != types.KindPartial {
					args := make([]expr.Expr, len(n.Args))
					for i, arg := range n.Args {
						value, err := c.lowerView(arg, a.views[i], fn.Signature.Parameters()[i])
						if err != nil {
							return nil, err
						}
						args[i] = value
					}
					out, err := c.intrinsicCall(name, fn.Signature, args)
					if err != nil {
						return nil, err
					}
					out.SetOrigin(n.Origin())
					out.SetOriginal(n.Original())
					out.SetMetrics(n.Metrics())
					return out, nil
				}
				{
					children := []expr.Expr{n.Callee}
					for _, arg := range n.Args {
						value, err := c.lower(arg)
						if err != nil {
							return nil, err
						}
						children = append(children, value)
					}
					return c.rebuild(e, children), nil
				}
			}
		}
	}
	implementation := a.implementation
	if _, ok := e.(*expr.Guard); ok {
		implementation = nil
	}
	if implementation == nil {
		if n, ok := e.(*expr.Call); ok {
			children := make([]expr.Expr, len(n.Args)+1)
			callee, err := c.lower(n.Callee)
			if err != nil {
				return nil, err
			}
			children[0] = callee
			var slots []types.Type
			if partial, ok := n.Type().(*types.PartialType); ok {
				slots = partial.Slots()
			}
			for i, arg := range n.Args {
				want := arg.Type()
				if len(slots) > i {
					want = slots[i]
				}
				value, err := c.lowerView(arg, a.views[i], want)
				if err != nil {
					return nil, err
				}
				children[i+1] = value
			}
			out := c.rebuild(e, children)
			c.state(out).views = nil
			return out, nil
		}
		children := expr.Children(e)
		for i, child := range children {
			value, err := c.lower(child)
			if err != nil {
				return nil, err
			}
			children[i] = value
		}
		return c.rebuild(e, children), nil
	}
	var target expr.Expr
	var args []expr.Expr
	selected := implementation
	switch n := e.(type) {
	case *expr.Binary:
		args = []expr.Expr{n.Left, n.Right}
	case *expr.Unary:
		args = []expr.Expr{n.Operand}
	case *expr.Field:
		args = []expr.Expr{n.Base}
	case *expr.Logical:
		fn := typed(&expr.Func{Body: n.Right}, types.Signature(nil, n.Right.Type()))
		c.state(fn).symbols = nil
		args = []expr.Expr{n.Left, fn}
	case *expr.Filter:
		args = []expr.Expr{n.Base, c.contextFunc(n.Predicate, a.item)}
	case *expr.Projection:
		body := c.contextFunc(n.Body, a.item)
		c.state(body).view = a.view
		result := implementation.Args()[1]
		body.SetType(types.Signature([]types.Type{a.item.typ}, result))
		args = []expr.Expr{n.Base, body}
	case *expr.Call:
		var err error
		target, err = c.lower(n.Callee)
		if err != nil {
			return nil, err
		}
		args = make([]expr.Expr, len(n.Args))
		for i, arg := range n.Args {
			value, err := c.lowerView(arg, a.views[i], implementation.Args()[i])
			if err != nil {
				return nil, err
			}
			args[i] = value
		}
	default:
		return nil, fmt.Errorf("cannot lower executable %T", e)
	}
	if target == nil {
		if selected.Expr.Type().(*types.FuncType).Parameters()[0].Kind() == types.KindNull {
			target = typed(&expr.Null{}, types.NullType)
		} else {
			target = typed(&expr.OperatorRef{Op: selected.Callable().(*types.OperatorType)}, selected.Callable())
		}
		for i, arg := range args {
			value, err := c.lower(arg)
			if err != nil {
				return nil, err
			}
			args[i] = value
		}
	}
	fn, err := c.materialize(selected)
	if err != nil {
		return nil, err
	}
	fn, err = c.constructor("jel.at.v1", fn.Type().(*types.FuncType), typed(&expr.Str{Text: e.Origin()}, types.StrType), fn)
	if err != nil {
		return nil, err
	}
	out := typed(&expr.Call{Callee: fn, Args: append([]expr.Expr{target}, args...)}, e.Type())
	out.SetOrigin(e.Origin())
	out.SetOriginal(e.Original())
	out.SetMetrics(e.Metrics())
	c.state(out).implementation = selected
	return out, nil
}

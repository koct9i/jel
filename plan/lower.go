package plan

import (
	"context"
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
	if err := visit(input); err != nil {
		return err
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
				key, err := types.KeyID(entry.Function.Signature)
				if err != nil {
					return err
				}
				signatures[key] = entry.Function.Signature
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
		return typed(&expr.String{Text: v}, types.StringType), nil
	case int64:
		return typed(&expr.Integer{N: v}, types.IntType), nil
	case bool:
		return typed(&expr.Boolean{Value: v}, types.BoolType), nil
	case nil:
		return typed(&expr.Null{}, types.NullType), nil
	case struct{}:
		return typed(&expr.Unit{}, types.UnitType), nil
	case types.Type:
		return c.typeSyntax(v, "")
	default:
		return nil, fmt.Errorf("unserializable kernel parameter %T", value)
	}
}

func (c *compilation) constructor(name string, result *types.FunctionType, args ...expr.Expr) (expr.Expr, error) {
	params := make([]types.Type, len(args))
	for i, arg := range args {
		params[i] = arg.Type()
	}
	return c.intrinsicCall(name, types.Signature(params, result), args)
}

// Generated calls retain their result selector in syntax. Parameterized families
// and result overloads can then recover the complete key after JSON loading.
func (c *compilation) intrinsicCall(name string, sig *types.FunctionType, args []expr.Expr) (*expr.IntrinsicCall, error) {
	entry, err := c.resolveIntrinsic(name, sig)
	if err != nil {
		return nil, err
	}
	typ, err := c.typeSyntax(sig.Result(), "")
	if err != nil {
		return nil, err
	}
	call := typed(&expr.IntrinsicCall{Name: name, Result: typ, Args: args}, sig.Result())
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
	if a.constant {
		value = staticValue{value: a.value, known: true, factory: a.factory}
	} else {
		switch n := e.(type) {
		case *expr.Integer:
			value = staticValue{value: n.N, known: true}
		case *expr.Number:
			value = staticValue{value: a.number, known: true}
		case *expr.String:
			value = staticValue{value: n.Text, known: true}
		case *expr.Boolean:
			value = staticValue{value: n.Value, known: true}
		case *expr.Null:
			value.known = true
		case *expr.Unit:
			value = staticValue{value: struct{}{}, known: true}
		case expr.TypeExpr:
			value = staticValue{value: n.Resolved(), known: true}
		case *expr.OperatorRef:
			value = staticValue{value: lang.OperatorValue{Op: n.Op}, known: true}
		case *expr.Ref:
			if sym := a.sym; sym != nil && sym.builtin && sym.typ.Kind() == types.KindOperator {
				value = staticValue{value: sym.value, known: true}
			}
		case *expr.Ascription:
			if a.view == nil {
				v, err := c.static(n.Expr)
				if err != nil {
					return value, err
				}
				value = v
			}
		case *expr.IntrinsicCall:
			if entry := a.intrinsic; entry != nil && entry.Factory {
				var err error
				value, err = c.staticFactory(entry.Function, n.Args, n.Type(), n.Origin())
				if err != nil {
					return value, err
				}
			}
		case *expr.Call:
			if ref, ok := n.Callee.(*expr.Ref); ok && ref.Builtin && ref.Name == "require" && len(n.Args) == 2 {
				if intr, ok := n.Args[0].(*expr.Ref); ok && intr.Builtin && intr.Name == "intr" {
					if key, ok := n.Args[1].(*expr.RecordExpr); ok {
						name, named := key.Fields["name"].(*expr.String)
						typ, typed := key.Fields["signature"].(expr.TypeExpr)
						if named && typed {
							if sig, ok := typ.Resolved().(*types.FunctionType); ok {
								entry, err := c.resolveIntrinsic(name.Text, sig)
								if err != nil {
									return value, err
								}
								value = staticValue{value: entry.Function, known: true, factory: entry.Factory, name: entry.Name}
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
					value, err = c.staticFactory(callee.value.(lang.FunctionValue), n.Args, n.Type(), n.Origin())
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

func (c *compilation) staticFactory(fn lang.FunctionValue, operands []expr.Expr, resultType types.Type, origin string) (staticValue, error) {
	args := make([]any, len(operands))
	for i, arg := range operands {
		item, err := c.static(arg)
		if err != nil || !item.known {
			return staticValue{}, err
		}
		args[i] = item.value
	}
	result, err := fn.Apply(&lang.Run{Context: context.Background()}, fn, args)
	if err != nil {
		return staticValue{}, fmt.Errorf("%s: kernel constructor: %w", origin, err)
	}
	made, ok := result.(lang.FunctionValue)
	if !ok || made.Apply == nil || !made.Type().Equal(resultType) {
		return staticValue{}, fmt.Errorf("constructor returned an invalid kernel function")
	}
	return staticValue{value: made, known: true}, nil
}

func (c *compilation) contextFunction(body expr.Expr, item *symbol) *expr.Function {
	name := c.freshName("__jel_context_")
	fn := &expr.Function{Params: []expr.Parameter{{Name: name, Context: true}}, Body: body}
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
	return c.constructor("jel.bind.v1", want.(*types.FunctionType), implementation, value)
}

func (c *compilation) lower(e expr.Expr) (expr.Expr, error) {
	constant, err := c.static(e)
	if err != nil {
		return nil, err
	}
	if constant.known {
		if _, ok := constant.value.(lang.FunctionValue); ok {
			return e, nil
		}
	}
	a := c.state(e)
	if n, ok := e.(*expr.Function); ok {
		body, err := c.lower(n.Body)
		if err != nil {
			return nil, err
		}
		out := c.rebuild(e, []expr.Expr{body}).(*expr.Function)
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
		value, err := c.lower(n.Result)
		if err != nil {
			return nil, err
		}
		children = append(children, value)
		out := c.rebuild(e, children)
		c.state(out).views = nil
		return out, nil
	}
	if n, ok := e.(*expr.Ascription); ok {
		value, err := c.lowerView(n.Expr, a.view, n.Type())
		if err != nil {
			return nil, err
		}
		out := c.rebuild(e, []expr.Expr{value})
		c.state(out).view = nil
		return out, nil
	}
	if n, ok := e.(*expr.IntrinsicCall); ok {
		args := make([]expr.Expr, len(n.Args))
		params := a.intrinsic.Function.Signature.Parameters()
		for i, arg := range n.Args {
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
		children := args
		if n.Result != nil {
			children = append([]expr.Expr{n.Result}, args...)
		}
		out := c.rebuild(e, children)
		c.state(out).views = nil
		return out, nil
	}
	if n, ok := e.(*expr.Call); ok {
		callee, err := c.static(n.Callee)
		if err != nil {
			return nil, err
		}
		if callee.known {
			if fn, ok := callee.value.(lang.FunctionValue); ok {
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
		body, err := c.lower(n.Right)
		if err != nil {
			return nil, err
		}
		fn := typed(&expr.Function{Body: body}, types.Signature(nil, body.Type()))
		c.state(fn).symbols = nil
		left, err := c.lower(n.Left)
		if err != nil {
			return nil, err
		}
		args = []expr.Expr{left, fn}
	case *expr.Filter:
		body, err := c.lower(n.Predicate)
		if err != nil {
			return nil, err
		}
		fn := c.contextFunction(body, a.item)
		base, err := c.lower(n.Base)
		if err != nil {
			return nil, err
		}
		args = []expr.Expr{base, fn}
	case *expr.Projection:
		body, err := c.lower(n.Body)
		if err != nil {
			return nil, err
		}
		fn := c.contextFunction(body, a.item)
		base, err := c.lower(n.Base)
		if err != nil {
			return nil, err
		}
		args = []expr.Expr{base, fn}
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
		if selected.Expr.Type().(*types.FunctionType).Parameters()[0].Kind() == types.KindUnit {
			target = typed(&expr.Unit{}, types.UnitType)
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
	fn, err = c.constructor("jel.at.v1", fn.Type().(*types.FunctionType), typed(&expr.String{Text: e.Origin()}, types.StringType), fn)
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

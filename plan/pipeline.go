package plan

import (
	"fmt"
	"strconv"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func (c *compilation) freshName(prefix string) string {
	for {
		name := prefix + strconv.Itoa(c.fresh)
		c.fresh++
		if !c.used[name] {
			c.used[name] = true
			return name
		}
	}
}

// bindOnce makes evaluation order explicit in the existing lexical core.
func (c *compilation) bindOnce(value expr.Expr, origin string, body func(*expr.Ref) (expr.Expr, error)) (expr.Expr, error) {
	name := c.freshName("__jel_pipe_")
	sym := &symbol{name: "$" + name, typ: types.UnresolvedType}
	ref := &expr.Ref{Name: name}
	ref.SetOrigin(origin)
	c.state(ref).sym = sym
	result, err := body(ref)
	if err != nil {
		return nil, err
	}
	block := &expr.Block{Bindings: []expr.Binding{{Parameter: expr.Parameter{Name: name}, Value: value}}, Result: result}
	block.SetOrigin(origin)
	block.SetOriginal(value.Original())
	c.nodes[block] = &annotation{symbols: []*symbol{sym}, views: make([]*lang.Implementation, 1)}
	return block, nil
}

func (c *compilation) checkPipeline(n *expr.Pipeline, want types.Type) (types.Type, error) {
	if expanded := c.state(n).expanded; expanded != nil {
		return expanded.Type(), nil
	}
	current := n.Input
	stages := append([]expr.Expr(nil), n.Stages...)
	for i, stage := range stages {
		switch stage.(type) {
		case *expr.Ref, *expr.Field:
		default:
			continue
		}
		value, known := c.constantValue(stage)
		if !known {
			return types.InvalidType, fmt.Errorf("%s: pipeline target requires a compile-time string or type value", stage.Origin())
		}
		switch target := value.(type) {
		case string:
			if target == "" {
				return types.InvalidType, fmt.Errorf("%s: intrinsic name must not be empty", stage.Origin())
			}
			stages[i] = typed(&expr.Str{Text: target}, types.StrType)
			stages[i].SetOrigin(stage.Origin())
			stages[i].SetOriginal(stage.Original())
		case types.Type:
			typ, err := c.typeSyntax(target, stage.Origin())
			if err != nil {
				return types.InvalidType, err
			}
			stages[i] = typ
		default:
			return types.InvalidType, fmt.Errorf("%s: pipeline target must be a string or type value", stage.Origin())
		}
	}
	for i, stage := range stages {
		var err error
		switch target := stage.(type) {
		case *expr.Str:
			var result expr.TypeExpr
			if i+1 < len(stages) {
				result, _ = stages[i+1].(expr.TypeExpr)
			}
			if result == nil && i == len(stages)-1 && want != nil {
				result, err = c.typeSyntax(want, target.Origin())
				if err != nil {
					return types.InvalidType, err
				}
			}
			current, err = c.pipeIntrinsic(current, target, result)
		case expr.TypeExpr:
			current, err = c.cast(current, target)
		case *expr.Call:
			current, err = c.bindOnce(current, target.Origin(), func(input *expr.Ref) (expr.Expr, error) {
				call := &expr.Call{Callee: target.Callee, Args: append([]expr.Expr{input}, target.Args...)}
				if name, named := c.namedTarget(target); named {
					args := target.Args
					var selector expr.TypeExpr
					if len(args) > 0 {
						if typ, ok := args[0].(expr.TypeExpr); ok {
							selector, args = typ, args[1:]
						}
					}
					call = namedCall(name, selector, append([]expr.Expr{input}, args...))
				}
				call.SetOrigin(target.Origin())
				call.SetOriginal(target.Original())
				return call, nil
			})
			if err == nil {
				_, err = c.check(current)
			}
		default:
			err = fmt.Errorf("unsupported pipeline target %T", stage)
		}
		if err != nil {
			return types.InvalidType, fmt.Errorf("%s: %w", stage.Origin(), err)
		}
	}
	current.SetOriginal(n.Original())
	c.state(n).expanded = current
	n.SetType(current.Type())
	return n.Type(), nil
}

func (c *compilation) pipeIntrinsic(input expr.Expr, name *expr.Str, result expr.TypeExpr) (expr.Expr, error) {
	call := func(args []expr.Expr) (expr.Expr, error) {
		n := namedCall(name.Text, result, args)
		n.SetOrigin(name.Origin())
		n.SetOriginal(name.Original())
		if _, err := c.checkNamedCall(n, name.Text, result, args, nil); err != nil {
			if result == nil {
				return nil, err
			}
			// A known result may still admit the following cast even when
			// no overload returns exactly the requested target type.
			if _, err := c.checkNamedCall(n, name.Text, nil, args, nil); err != nil {
				return nil, err
			}
		}
		return n, nil
	}
	if tuple, ok := input.(*expr.TupleExpr); ok {
		return call(tuple.Items)
	}
	tupleType, err := c.check(input)
	if err != nil {
		return nil, err
	}
	if tupleType.Kind() != types.KindTuple {
		return nil, fmt.Errorf("intrinsic pipeline requires a tuple, got %s", tupleType)
	}
	items := tupleType.Args()
	var invocation *expr.Call
	block, err := c.bindOnce(input, name.Origin(), func(ref *expr.Ref) (expr.Expr, error) {
		args := make([]expr.Expr, len(items))
		for i, item := range items {
			sig := types.Signature([]types.Type{tupleType, types.IntType}, item)
			args[i], err = c.intrinsicCall("TupleAt", sig, []expr.Expr{ref, typed(&expr.Int{N: int64(i)}, types.IntType)})
			if err != nil {
				return nil, err
			}
		}
		// Checking waits until the temporary's type has been bound by the block.
		invocation = namedCall(name.Text, result, args)
		invocation.SetOrigin(name.Origin())
		invocation.SetOriginal(name.Original())
		return invocation, nil
	})
	if err != nil {
		return nil, err
	}
	if _, err = c.check(block); err != nil {
		if result == nil {
			return nil, err
		}
		_, _, args, _ := invocation.Intrinsic()
		invocation.Args = args
		if _, err = c.check(block); err != nil {
			return nil, err
		}
	}
	return block, nil
}

// A cast first offers its expected type to inference. A remaining narrowing
// operation is an ordinary named intrinsic and is checked by the backend.
func (c *compilation) cast(input expr.Expr, target expr.TypeExpr) (expr.Expr, error) {
	want := target.Resolved()
	if view, err := c.ascribe(input, want); err == nil {
		// An optional whose type is exactly the nested payload is explicitly
		// wrapped, even when covariance also permits an identity assignment.
		nested := want.Kind() == types.KindOpt && input.Type().Kind() == types.KindOpt && input.Type().Equal(want.Element())
		if !nested {
			if input.Type().Equal(want) && view == nil {
				return input, nil
			}
			out := typed(&expr.Ascription{Expr: input, TypeExpr: target}, want)
			out.SetOrigin(target.Origin())
			out.SetOriginal(input.Original())
			c.state(out).view = view
			return out, nil
		}
	}
	if want.Kind() == types.KindOpt {
		// Constructor context can supply a closure's parameter types or an
		// empty collection's schema without evaluating the payload.
		if view, err := c.ascribe(input, want.Element()); err == nil {
			payload, err := c.typeSyntax(want.Element(), target.Origin())
			if err != nil {
				return nil, err
			}
			wrapped := typed(&expr.Ascription{Expr: input, TypeExpr: payload}, want.Element())
			wrapped.SetOrigin(input.Origin())
			wrapped.SetOriginal(input.Original())
			c.state(wrapped).view = view
			input = wrapped
		}
	}
	actual, err := c.check(input)
	if err != nil {
		return nil, err
	}
	out, err := c.intrinsicCall("Cast", types.Signature([]types.Type{actual}, want), []expr.Expr{input})
	if err != nil {
		return nil, err
	}
	out.SetOrigin(target.Origin())
	out.SetOriginal(input.Original())
	return out, nil
}

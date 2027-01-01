package exec

import (
	"context"
	"fmt"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

type symbol struct {
	name              string
	typ               types.Type
	builtin, constant bool
	value             any
}

type frame struct {
	parent *frame
	sym    *symbol
	value  any
}
type binding struct {
	symbol     *symbol
	parameters []*symbol
	value      any
	constant   bool
	fn         *lang.FuncValue
}

// Program evaluates a lowered expression. Bindings and prepared function values
// are derived state; selected implementations and fallback behavior are in root.
type Program struct {
	root     expr.Expr
	current  *symbol
	names    map[string]*symbol
	bindings map[expr.Expr]binding
}

// Root returns a copy of the executable expression for inspection or encoding.
func (p *Program) Root() expr.Expr       { return expr.Clone(p.root) }
func (p *Program) Type() types.Type      { return p.root.Type() }
func (p *Program) Metrics() lang.Metrics { return p.root.Metrics() }

func (p *Program) MarshalJSON() ([]byte, error) {
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil program")
	}
	tree, err := expr.NewTree(p.root)
	if err != nil {
		return nil, err
	}
	return expr.EncodeJSON(tree)
}

func (p *Program) Eval(input any, vars types.Record) (any, error) {
	return p.EvalContext(context.Background(), input, vars)
}

// EvalContext validates schemas without fetching stored values, then evaluates
// with cancellation and fresh lexical frames.
func (p *Program) EvalContext(ctx context.Context, input any, vars types.Record) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("nil program")
	}
	var f *frame
	if p.current != nil {
		if err := p.current.typ.Validate(input); err != nil {
			return nil, fmt.Errorf("input: %w", err)
		}
		f = &frame{sym: p.current, value: input}
	}
	for _, name := range sortedKeys(p.names) {
		sym := p.names[name]
		value, ok := vars[name]
		if !ok {
			return nil, fmt.Errorf("missing value for $%s", name)
		}
		if err := sym.typ.Validate(value); err != nil {
			return nil, fmt.Errorf("$%s: %w", name, err)
		}
		f = &frame{parent: f, sym: sym, value: value}
	}
	return p.evaluate(&lang.Run{Context: ctx}, p.root, f)
}

func raw(f *frame, sym *symbol) (any, bool) {
	if sym.builtin {
		return sym.value, true
	}
	for ; f != nil; f = f.parent {
		if f.sym == sym {
			return f.value, true
		}
	}
	return nil, false
}

func (p *Program) evaluate(run *lang.Run, e expr.Expr, f *frame) (any, error) {
	if err := run.Context.Err(); err != nil {
		return nil, err
	}
	state := p.bindings[e]
	if state.constant {
		return state.value, nil
	}
	switch n := e.(type) {
	case *expr.Int:
		return n.N, nil
	case *expr.Str:
		return n.Text, nil
	case *expr.Bool:
		return n.Value, nil
	case *expr.Null:
		return nil, nil
	case *expr.None:
		return types.NoneValue{}, nil
	case expr.TypeExpr:
		return n.Resolved(), nil
	case *expr.OperatorRef:
		return lang.OperatorValue{Op: n.Op}, nil
	case *expr.Ref:
		value, ok := raw(f, state.symbol)
		if !ok {
			return nil, fmt.Errorf("%s: no value for $%s", n.Origin(), n.Name)
		}
		value, err := lang.Read(run.Context, value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		return value, nil
	case *expr.ListExpr:
		out := make(types.List, len(n.Items))
		for i, item := range n.Items {
			value, err := p.evaluate(run, item, f)
			if err != nil {
				return nil, err
			}
			out[i] = value
		}
		return out, nil
	case *expr.TupleExpr:
		out := make(types.Tuple, len(n.Items))
		for i, item := range n.Items {
			value, err := p.evaluate(run, item, f)
			if err != nil {
				return nil, err
			}
			out[i] = value
		}
		return out, nil
	case *expr.RecordExpr:
		out := make(types.Record, len(n.Fields))
		for _, name := range sortedKeys(n.Fields) {
			value, err := p.evaluate(run, n.Fields[name], f)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
		return out, nil
	case *expr.MapExpr:
		entries := make([]store.Entry[any, any], len(n.Entries))
		for i, entry := range n.Entries {
			key, err := p.evaluate(run, entry.Left, f)
			if err != nil {
				return nil, err
			}
			value, err := p.evaluate(run, entry.Right, f)
			if err != nil {
				return nil, err
			}
			entries[i] = store.Entry[any, any]{Key: key, Value: value}
		}
		out, err := memory.NewMap(n.Type(), entries)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", n.Origin(), err)
		}
		return out, nil
	case *expr.Func:
		return lang.FuncValue{Signature: n.Type().(*types.FuncType), Apply: func(run *lang.Run, _ any, args []any) (any, error) {
			if len(args) != len(state.parameters) {
				return nil, fmt.Errorf("expected %d arguments", len(state.parameters))
			}
			inner := f
			for i, sym := range state.parameters {
				inner = &frame{parent: inner, sym: sym, value: args[i]}
			}
			return p.evaluate(run, n.Body, inner)
		}}, nil
	case *expr.Block:
		for i, b := range n.Bindings {
			value, err := p.evaluate(run, b.Value, f)
			if err != nil {
				return nil, err
			}
			f = &frame{parent: f, sym: state.parameters[i], value: value}
		}
		return p.evaluate(run, n.Result, f)
	case *expr.Ascription:
		return p.evaluate(run, n.Expr, f)
	case *expr.Guard:
		args := make([]any, len(n.Checks))
		for i, ref := range n.Checks {
			value, ok := raw(f, p.bindings[ref].symbol)
			if !ok {
				return nil, fmt.Errorf("%s: unbound guard reference", n.Origin())
			}
			args[i] = value
		}
		if state.fn == nil {
			return nil, fmt.Errorf("%s: unprepared guard predicate", n.Origin())
		}
		value, err := apply(run, n.Origin(), *state.fn, args)
		if err != nil {
			return nil, err
		}
		safe, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("guard predicate returned %T, expected bool", value)
		}
		if safe {
			return p.evaluate(run, n.Then, f)
		}
		return p.evaluate(run, n.Else, f)
	case *expr.Call:
		if state.fn != nil {
			_, _, operands, _ := n.Intrinsic()
			args := make([]any, len(operands))
			for i, arg := range operands {
				value, err := p.evaluate(run, arg, f)
				if err != nil {
					return nil, err
				}
				args[i] = value
			}
			return apply(run, n.Origin(), *state.fn, args)
		}
		callee, err := p.evaluate(run, n.Callee, f)
		if err != nil {
			return nil, err
		}
		args := make([]any, 0, len(n.Args))
		partial := false
		for _, arg := range n.Args {
			if _, blank := arg.(*expr.Blank); blank {
				partial = true
				continue
			}
			value, err := p.evaluate(run, arg, f)
			if err != nil {
				return nil, err
			}
			args = append(args, value)
		}
		if partial {
			return lang.PartialValue{Schema: n.Type().(*types.PartialType), Target: callee, Captures: args}, nil
		}
		fn, ok := callee.(lang.FuncValue)
		if !ok || fn.Apply == nil {
			return nil, fmt.Errorf("%s: expected prepared function, got %T", n.Origin(), callee)
		}
		return apply(run, n.Origin(), fn, args)
	default:
		return nil, fmt.Errorf("%s: unlowered expression %T", e.Origin(), e)
	}
}

func apply(run *lang.Run, origin string, fn lang.FuncValue, args []any) (any, error) {
	value, err := fn.Apply(run, fn, args)
	if located, ok := err.(lang.LocatedError); ok {
		return nil, located.Err
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", origin, err)
	}
	return value, nil
}

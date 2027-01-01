package code

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// expressionChecker keeps native resolution caches private to the engine. Its
// public results contain executable expressions and local cost facts only.
type expressionChecker struct {
	*Checker
	types       types.Resolver
	expressions map[*Binding]*lang.Implementation
	native      map[*lang.Implementation]*Binding
}

func newExpressionChecker(c *Checker, resolver types.Resolver) *expressionChecker {
	return &expressionChecker{Checker: c, types: resolver, expressions: map[*Binding]*lang.Implementation{}, native: map[*lang.Implementation]*Binding{}}
}
func (c *expressionChecker) implementation(k *Binding) (*lang.Implementation, error) {
	if i := c.expressions[k]; i != nil {
		return i, nil
	}
	tree, err := c.expression(k)
	if err != nil {
		return nil, err
	}
	i := &lang.Implementation{Expr: tree, Form: k.Form, Metrics: k.Metrics, ElementOps: k.ElementOps}
	c.expressions[k], c.native[i] = i, k
	return i, nil
}
func (c *expressionChecker) Resolve(target types.Type, args ...types.Type) (*lang.Implementation, error) {
	k, err := c.Checker.Resolve(target, args...)
	if err != nil {
		return nil, err
	}
	return c.implementation(k)
}
func (c *expressionChecker) ResolveAs(result, target types.Type, args ...types.Type) (*lang.Implementation, error) {
	k, err := c.Checker.ResolveAs(result, target, args...)
	if err != nil {
		return nil, err
	}
	return c.implementation(k)
}
func (c *expressionChecker) Candidates(i *lang.Implementation) ([]*lang.Implementation, error) {
	k := c.native[i]
	if k == nil {
		return []*lang.Implementation{i}, nil
	}
	out := []*lang.Implementation{}
	for _, candidate := range c.Checker.Candidates(k) {
		v, err := c.implementation(candidate)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
func (c *expressionChecker) Fusion(form, origin string, implementations ...*lang.Implementation) *lang.Implementation {
	codes := make([]*Binding, len(implementations))
	for j, i := range implementations {
		codes[j] = c.native[i]
		if codes[j] == nil {
			return nil
		}
	}
	k := c.Checker.Fusion(form, codes...)
	if k == nil {
		return nil
	}
	k.parameters = []lang.Value{origin}
	i, err := c.implementation(k)
	if err != nil {
		return nil
	}
	return i
}

// NamedImplementation describes a registered intrinsic using the native
// operator calling convention. It does not resolve or execute the intrinsic.
func NamedImplementation(name string, callable types.Type, args []types.Type, result types.Type, resolver types.Resolver) (*lang.Implementation, error) {
	c := newExpressionChecker(nil, resolver)
	return c.implementation(&Binding{Callable: callable, Args: slices.Clone(args), Op: operatorType(callable), Result: result, Form: name, Name: name, Metrics: lang.Metrics{Work: 1}})
}
func operatorType(t types.Type) lang.Op { op, _ := t.(*types.OperatorType); return op }

func (c *expressionChecker) Syntax(op lang.Op, args ...types.Type) (*lang.Implementation, error) {
	impl, err := c.Checker.Lookup(op, args...)
	if err != nil {
		return nil, err
	}
	runtimeArgs := slices.Clone(args)
	if op == lang.OpAnd || op == lang.OpOr {
		runtimeArgs[1] = types.Signature(nil, args[1])
	}
	if op == lang.OpFilter || op == lang.OpProject {
		item, _ := lang.ItemType(args[0])
		runtimeArgs[1] = types.Signature([]types.Type{item}, args[1])
	}
	metrics := lang.Metrics{Work: 1}
	if _, many := lang.ItemType(args[0]); many {
		metrics.Allocations, metrics.Traversals = 1, 1
	}
	return c.implementation(&Binding{Op: op, Callable: types.NullType, Args: runtimeArgs, Form: op.Source(), Result: impl.Signature.Result(), Metrics: metrics, Name: syntaxName(op), Factory: true})
}
func (c *expressionChecker) Field(base types.Type, name string) (*lang.Implementation, error) {
	impl, err := LookupField(base, name)
	if err != nil {
		return nil, err
	}
	metrics := lang.Metrics{Work: 1}
	if _, many := lang.ItemType(base); many {
		metrics.Allocations, metrics.Traversals = 1, 1
	}
	return c.implementation(&Binding{Op: lang.OpField, Callable: types.NullType, Args: []types.Type{base}, Form: "field", parameters: []lang.Value{name}, Result: impl.Signature.Result(), Metrics: metrics, Name: "jel.code.field.v1", Factory: true})
}
func typedExpression[E expr.Expr](e E, t types.Type) E { e.SetType(t); return e }
func (c *expressionChecker) typeSyntax(t types.Type) (expr.TypeExpr, error) {
	return expr.DescribeType(t, c.types, "")
}
func (c *expressionChecker) literal(value lang.Value) (expr.Expr, error) {
	switch v := value.(type) {
	case string:
		return typedExpression(&expr.Str{Text: v}, types.StrType), nil
	case int64:
		return typedExpression(&expr.Int{N: v}, types.IntType), nil
	case bool:
		return typedExpression(&expr.Bool{Value: v}, types.BoolType), nil
	case types.Type:
		return c.typeSyntax(v)
	case nil:
		return typedExpression(&expr.Null{}, types.NullType), nil
	case types.NoneValue:
		return typedExpression(&expr.None{}, types.NoneType), nil
	}
	return nil, fmt.Errorf("unserializable intrinsic parameter %T", value)
}
func (c *expressionChecker) intrinsicRef(name string, sig *types.FuncType) (expr.Expr, error) {
	typ, err := c.typeSyntax(sig)
	if err != nil {
		return nil, err
	}
	key := typedExpression(&expr.RecordExpr{Fields: map[string]expr.Expr{"name": typedExpression(&expr.Str{Text: name}, types.StrType), "signature": typ}}, lang.IntrinsicKeyType)
	return typedExpression(&expr.Call{Callee: &expr.Ref{Name: "require", Builtin: true}, Args: []expr.Expr{&expr.Ref{Name: "intr", Builtin: true}, key}}, sig), nil
}
func (c *expressionChecker) constructor(name string, result *types.FuncType, args ...expr.Expr) (expr.Expr, error) {
	typ, err := c.typeSyntax(result)
	if err != nil {
		return nil, err
	}
	return typedExpression(&expr.Call{Callee: typedExpression(&expr.Str{Text: name}, types.StrType), Args: append([]expr.Expr{typ}, args...)}, result), nil
}
func (c *expressionChecker) expression(k *Binding) (expr.Expr, error) {
	if k.Name == "" {
		return nil, fmt.Errorf("implementation %q has no intrinsic name", k.Form)
	}
	if !k.Factory {
		if k.Callable.Kind() == types.KindOperator {
			ref, err := c.intrinsicRef(k.Name, types.Signature(k.Args, k.Result))
			if err != nil {
				return nil, err
			}
			return c.constructor("jel.code.operator.v1", k.Signature(), ref)
		}
		return c.intrinsicRef(k.Name, k.Signature())
	}
	children := k.Children
	if k.Name == "jel.code.ScaleList.v1" || k.Name == "jel.code.ShiftList.v1" {
		children = []*Binding{k.Children[0].Child()}
	}
	if k.Name == "jel.code.ScaleShift.v1" {
		children = []*Binding{k.Children[1].Children[0].Child(), k.Children[0].Children[0].Child()}
	}
	if k.Name == "jel.code.list.compare.v1" {
		children = []*Binding{k.Children[1].Child(), k.Children[0].Child()}
	}
	args := make([]expr.Expr, 0, len(children)+len(k.parameters))
	for _, child := range children {
		tree, err := c.expression(child)
		if err != nil {
			return nil, err
		}
		args = append(args, tree)
	}
	for _, param := range k.parameters {
		v, err := c.literal(param)
		if err != nil {
			return nil, err
		}
		args = append(args, v)
	}
	return c.constructor(k.Name, k.Signature(), args...)
}

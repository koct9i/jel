package plan

import (
	"context"
	"fmt"
	"slices"

	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func (c *compilation) builtin(name string) (*symbol, error) {
	if sym := c.builtins[name]; sym != nil {
		return sym, nil
	}
	var sym *symbol
	if name == "intr" {
		source, ok := c.Operations.(lang.IntrinsicSource)
		if !ok {
			return nil, fmt.Errorf("operation registry does not expose intrinsics")
		}
		table := source.Intrinsics()
		if table == nil || !table.Type().Equal(lang.IntrinsicMapType) {
			return nil, fmt.Errorf("intrinsic registry must have type %s", lang.IntrinsicMapType)
		}
		sym = &symbol{name: "$intr", typ: table.Type(), builtin: true, intrinsicMap: true, value: table}
	} else if value, ok := lang.Builtin(name); ok {
		sym = &symbol{name: name, typ: value.Type, builtin: true, constant: true, value: value.Value}
	} else if typ, err := c.Types.Resolve(name); err == nil {
		sym = &symbol{name: name, typ: types.TypeType, builtin: true, constant: true, value: typ}
	}
	if sym != nil {
		if c.builtins == nil {
			c.builtins = make(map[string]*symbol)
		}
		c.builtins[name] = sym
	}
	return sym, nil
}

func (c *compilation) intrinsicMap(e expr.Expr) bool {
	if ascription, ok := e.(*expr.Ascription); ok {
		return ascription.TypeExpr.Resolved().Equal(lang.IntrinsicMapType) && c.intrinsicMap(ascription.Expr)
	}
	ref, ok := e.(*expr.Ref)
	if !ok {
		return false
	}
	sym := c.state(ref).sym
	return sym != nil && sym.intrinsicMap && sym.typ.Equal(lang.IntrinsicMapType)
}

func (c *compilation) intrinsicSelector(e expr.Expr) (*expr.Call, string, bool) {
	call, ok := e.(*expr.Call)
	if !ok || len(call.Args) != 1 || !c.intrinsicMap(call.Callee) {
		return nil, "", false
	}
	name, ok := call.Args[0].(*expr.Str)
	if !ok {
		return nil, "", false
	}
	return call, name.Text, true
}

func (c *compilation) intrinsicEntries(name string) ([]lang.Intrinsic, error) {
	if c.intrinsics != nil {
		return c.intrinsics[name], nil
	}
	sym, err := c.builtin("intr")
	if err != nil {
		return nil, err
	}
	entries := make(map[string][]lang.Intrinsic)
	for entry, err := range sym.value.(types.CollectionView).Entries(context.Background()) {
		if err != nil {
			return nil, err
		}
		key, ok := types.AsRecord(entry.Key)
		if !ok {
			return nil, fmt.Errorf("invalid intrinsic key %T", entry.Key)
		}
		entryName, named := key["name"].(string)
		signature, typed := key["signature"].(*types.FuncType)
		fn, callable := entry.Value.(lang.FuncValue)
		if !named || !typed || signature == nil || !callable {
			return nil, fmt.Errorf("invalid intrinsic entry %q", entryName)
		}
		intrinsic := lang.Intrinsic{Name: entryName, Func: fn, Factory: fn.Factory()}
		if err := intrinsic.Check(); err != nil {
			return nil, err
		}
		if !signature.Equal(fn.Signature) {
			return nil, fmt.Errorf("invalid intrinsic entry %q", entryName)
		}
		entries[entryName] = append(entries[entryName], intrinsic)
	}
	c.intrinsics = entries
	return entries[name], nil
}

func (c *compilation) resolveIntrinsic(name string, sig *types.FuncType) (lang.Intrinsic, error) {
	entries, err := c.intrinsicEntries(name)
	if err != nil {
		return lang.Intrinsic{}, err
	}
	for _, entry := range entries {
		if entry.Func.Type().Equal(sig) {
			return entry, nil
		}
	}
	resolver, ok := c.checker.(lang.IntrinsicResolver)
	if !ok {
		resolver, ok = c.Operations.(lang.IntrinsicResolver)
	}
	if ok {
		entry, found, err := resolver.BindIntrinsic(name, sig)
		if err != nil {
			return lang.Intrinsic{}, err
		}
		if found {
			if err := entry.Check(); err != nil {
				return lang.Intrinsic{}, fmt.Errorf("invalid intrinsic binding %q: %w", name, err)
			}
			if entry.Name != name || !entry.Func.Type().Equal(sig) {
				return lang.Intrinsic{}, fmt.Errorf("invalid intrinsic binding %q", name)
			}
			entry.Func = entry.Func.Named(name).WithFactory(entry.Factory)
			c.intrinsics[name] = append(c.intrinsics[name], entry)
			return entry, nil
		}
	}
	return lang.Intrinsic{}, fmt.Errorf("unknown intrinsic %q with signature %s", name, sig)
}

func (c *compilation) freezeIntrinsics() error {
	if c.intrinsics == nil {
		return nil
	}
	var rows []store.Entry[any, lang.FuncValue]
	for _, name := range sortedKeys(c.intrinsics) {
		for _, entry := range c.intrinsics[name] {
			rows = append(rows, store.Entry[any, lang.FuncValue]{Key: entry.Key(), Value: entry.Func})
		}
	}
	table, err := memory.NewMap(lang.IntrinsicMapType, rows)
	if err != nil {
		return err
	}
	c.builtins["intr"].value = store.Wrap(table)
	return nil
}

// refineIntrinsicLookup preserves ordinary lookup evaluation while recovering
// the callable type guaranteed by an intrinsic Map's literal signature key.
func (c *compilation) refineIntrinsicLookup(n *expr.Call, target types.Type, implementation *lang.Implementation) (*lang.Implementation, error) {
	var key expr.Expr
	strict := false
	if c.intrinsicMap(n.Callee) && len(n.Args) == 1 {
		key = n.Args[0]
	} else if op, ok := target.(*types.OperatorType); ok && len(n.Args) == 2 &&
		(op == lang.OpLookup || op == lang.OpRequire) && c.intrinsicMap(n.Args[0]) {
		key, strict = n.Args[1], op == lang.OpRequire
	} else {
		return implementation, nil
	}
	record, ok := key.(*expr.RecordExpr)
	if !ok {
		return implementation, nil
	}
	name, named := record.Fields["name"].(*expr.Str)
	typ, typed := record.Fields["signature"].(expr.TypeExpr)
	if !named || !typed {
		return implementation, nil
	}
	signature, ok := typ.Resolved().(*types.FuncType)
	if !ok {
		if !strict {
			return implementation, nil
		}
		return nil, fmt.Errorf("intrinsic signature must be a function, got %s", typ.Resolved())
	}
	if strict {
		if _, err := c.resolveIntrinsic(name.Text, signature); err != nil {
			return nil, err
		}
	}
	result := types.Type(signature)
	if !strict {
		result = types.OptionOf(signature)
	}
	callSignature := types.Signature(append([]types.Type{implementation.Callable()}, implementation.Args()...), result)
	tree, err := c.constructor("jel.code.checked.v1", callSignature, implementation.Expr.(expr.Expr))
	if err != nil {
		return nil, err
	}
	bound := *implementation
	bound.Expr = tree
	return &bound, nil
}

func (c *compilation) matchIntrinsic(name string, inputs []types.Type, result types.Type, contextual bool) (lang.Intrinsic, error) {
	entries, err := c.intrinsicEntries(name)
	if err != nil {
		return lang.Intrinsic{}, err
	}
	var matches []lang.Intrinsic
	for _, entry := range entries {
		sig := entry.Func.Signature
		if contextual && !slices.EqualFunc(sig.Parameters(), inputs, func(want, got types.Type) bool {
			return got == types.BlankType || want.Equal(got)
		}) {
			continue
		}
		if result != nil && !sig.Result().Equal(result) {
			continue
		}
		matches = append(matches, entry)
	}
	if len(matches) == 0 {
		if contextual && result != nil && !slices.Contains(inputs, types.BlankType) {
			entry, err := c.resolveIntrinsic(name, types.Signature(inputs, result))
			if err == nil {
				matches = append(matches, entry)
			}
		}
	}
	if len(matches) == 0 {
		return lang.Intrinsic{}, fmt.Errorf("no intrinsic %q matches argument types %v", name, inputs)
	}
	if len(matches) != 1 {
		return lang.Intrinsic{}, fmt.Errorf("ambiguous intrinsic %q; supply an explicit result type", name)
	}
	return matches[0], nil
}

// namedCall represents the intrinsic name and optional result selector as
// ordinary call operands, followed by the actual kernel arguments.
func namedCall(name string, result expr.TypeExpr, args []expr.Expr) *expr.Call {
	if result != nil {
		args = append([]expr.Expr{result}, args...)
	}
	return &expr.Call{Callee: typed(&expr.Str{Text: name}, types.StrType), Args: args}
}

// namedTarget recognizes only immutable string callees. Applications are never
// evaluated to discover a name; runtime overload selection is unsupported.
func (c *compilation) namedTarget(e expr.Expr) (string, bool) {
	n, ok := e.(*expr.Call)
	if !ok {
		return "", false
	}
	value, known := c.constantValue(n.Callee)
	name, ok := value.(string)
	return name, known && ok
}

func (c *compilation) checkIntrinsicCall(n *expr.Call, result types.Type) (types.Type, error) {
	name, _ := c.namedTarget(n)
	callee := typed(&expr.Str{Text: name}, types.StrType)
	callee.SetOrigin(n.Callee.Origin())
	callee.SetOriginal(n.Callee.Original())
	n.Callee = callee
	_, selector, args, _ := n.Intrinsic()
	return c.checkNamedCall(n, name, selector, args, result)
}

func (c *compilation) checkNamedCall(n *expr.Call, name string, selector expr.TypeExpr, args []expr.Expr, result types.Type) (types.Type, error) {
	if name == "" {
		return types.InvalidType, fmt.Errorf("intrinsic call requires a nonempty name")
	}
	if selector != nil {
		result = selector.Resolved()
	}
	inputs := make([]types.Type, len(args))
	for i, arg := range args {
		if _, blank := arg.(*expr.Blank); blank {
			return types.InvalidType, fmt.Errorf("intrinsic call requires value arguments")
		}
		if c.needsInputs(arg) {
			inputs[i] = types.BlankType // inference hint, never a runtime blank
			continue
		}
		t, err := c.check(arg)
		if err != nil {
			return types.InvalidType, err
		}
		inputs[i] = t
	}
	entry, err := c.matchIntrinsic(name, inputs, result, true)
	if err != nil {
		return types.InvalidType, fmt.Errorf("%s: %w", n.Origin(), err)
	}
	params := entry.Func.Signature.Parameters()
	a := c.state(n)
	a.views = make([]*lang.Implementation, len(args))
	for i, arg := range args {
		if inputs[i] != types.BlankType {
			continue
		}
		if params[i].Kind() != types.KindFunc {
			return types.InvalidType, fmt.Errorf("%s: cannot infer intrinsic argument %d", n.Origin(), i+1)
		}
		a.views[i], err = c.ascribe(arg, params[i])
		if err != nil {
			return types.InvalidType, err
		}
	}
	a.intrinsic = &entry
	n.SetType(entry.Func.Signature.Result())
	if selector == nil {
		selector, err = c.typeSyntax(n.Type(), n.Origin())
		if err != nil {
			return types.InvalidType, err
		}
	}
	n.Args = append([]expr.Expr{selector}, args...)
	return n.Type(), nil
}

func (c *compilation) selectIntrinsic(n *expr.Call, inputs []types.Type, result types.Type, contextual bool) (types.Type, error) {
	_, name, _ := c.intrinsicSelector(n)
	entry, err := c.matchIntrinsic(name, inputs, result, contextual)
	if err != nil {
		return types.InvalidType, err
	}
	signature := entry.Func.Signature
	typ, err := c.typeSyntax(signature, n.Origin())
	if err != nil {
		return types.InvalidType, err
	}
	require, err := c.builtinRef("require", n.Origin())
	if err != nil {
		return types.InvalidType, err
	}
	intr, err := c.builtinRef("intr", n.Origin())
	if err != nil {
		return types.InvalidType, err
	}
	expanded := &expr.Call{Callee: require, Args: []expr.Expr{intr, &expr.RecordExpr{Fields: map[string]expr.Expr{
		"name": &expr.Str{Text: name}, "signature": typ,
	}}}}
	expanded.SetOrigin(n.Origin())
	expanded.SetOriginal(n.Original())
	if _, err := c.check(expanded); err != nil {
		return types.InvalidType, err
	}
	c.state(n).expanded = expanded
	n.SetType(signature)
	return signature, nil
}

func (c *compilation) builtinRef(name, origin string) (*expr.Ref, error) {
	sym, err := c.builtin(name)
	if err != nil {
		return nil, err
	}
	ref := &expr.Ref{Name: name, Builtin: true}
	ref.SetOrigin(origin)
	ref.SetType(sym.typ)
	c.state(ref).sym = sym
	return ref, nil
}

func (c *compilation) typeSyntax(t types.Type, origin string) (expr.TypeExpr, error) {
	return expr.DescribeType(t, c.Types, origin)
}

// expand replaces checked inference conveniences before planning. Rebuilding
// preserves binding annotations while leaving the caller's source untouched.
func (c *compilation) expand(e expr.Expr) expr.Expr {
	if replacement := c.state(e).expanded; replacement != nil {
		return c.expand(replacement)
	}
	children := expr.Children(e)
	changed := false
	for i, child := range children {
		expanded := c.expand(child)
		changed = changed || expanded != child
		children[i] = expanded
	}
	if changed {
		return c.rebuild(e, children)
	}
	return e
}

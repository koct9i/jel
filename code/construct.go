package code

import (
	"fmt"
	"slices"
	"strings"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/collection"
	valueimpl "github.com/koct9i/jel/code/value"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func codeChildren(k *Code) []*Code {
	if k.Child != nil {
		return []*Code{k.Child}
	}
	return k.Children
}

func (c *Checker) rebuild(base *Code, children []*Code) (*Code, error) {
	var out *Code
	if build := c.builders[base]; build != nil {
		var err error
		out, err = build(children)
		if err != nil {
			return nil, err
		}
	} else {
		if len(children) != 0 {
			return nil, fmt.Errorf("%s has no kernel constructor", base.Form)
		}
		copy := *base
		out = &copy
	}
	if out == nil || !out.Result.Equal(base.Result) {
		return nil, fmt.Errorf("constructor changed the result of %s", base.Form)
	}
	out.Op, out.Callable, out.Args, out.intrinsic, out.factory = base.Op, base.Callable, slices.Clone(base.Args), base.intrinsic, base.factory
	return out, nil
}

// BindIntrinsic binds a named intrinsic family from its complete signature. Child
// implementations are ordinary functions, never hidden Code backlinks.
func (c *Checker) BindIntrinsic(name string, signature *types.FuncType) (Intrinsic, bool, error) {
	if err := signature.Check(); err != nil {
		return Intrinsic{}, false, err
	}
	for _, bind := range []func(string, *types.FuncType) (Intrinsic, bool, error){
		valueimpl.BindIntrinsic, callimpl.BindIntrinsic, collection.BindIntrinsic,
	} {
		if intrinsic, found, err := bind(name, signature); found || err != nil {
			return intrinsic, found, err
		}
	}
	if !strings.HasPrefix(name, "jel.code.") {
		return Intrinsic{}, false, nil
	}
	output, ok := signature.Result().(*types.FuncType)
	if !ok {
		return Intrinsic{}, false, fmt.Errorf("constructor %s must return a function", name)
	}
	params := signature.Parameters()
	constructor := func(apply CallFunc) (Intrinsic, bool, error) {
		return Intrinsic{Name: name, Factory: true, Func: FuncValue{Signature: signature, Apply: apply}}, true, nil
	}
	full := output.Parameters()
	if len(full) == 0 {
		return Intrinsic{}, false, fmt.Errorf("kernel %s requires a callable", name)
	}
	if full[0].Kind() == types.KindUnit {
		return c.syntaxConstructor(name, signature, output)
	}
	base, err := c.Resolve(full[0], full[1:]...)
	if err != nil {
		return Intrinsic{}, false, err
	}
	var chosen *Code
	for _, k := range c.Candidates(base) {
		if k.factory && k.intrinsic == name {
			chosen = k
			break
		}
	}
	if chosen == nil {
		return Intrinsic{}, false, nil
	}
	children := codeChildren(chosen)
	if len(params) != len(children) || !chosen.FuncType().Equal(output) {
		return Intrinsic{}, false, fmt.Errorf("invalid constructor signature %s", signature)
	}
	for i, child := range children {
		if !params[i].Equal(child.FuncType()) {
			return Intrinsic{}, false, fmt.Errorf("invalid child signature for %s", name)
		}
	}
	return constructor(func(_ *Run, _ Value, args []Value) (Value, error) {
		children := make([]*Code, len(args))
		for i, arg := range args {
			fn, ok := arg.(FuncValue)
			if !ok {
				return nil, fmt.Errorf("expected child function")
			}
			children[i] = funcBinding(fn)
		}
		k, err := c.rebuild(chosen, children)
		if err != nil {
			return nil, err
		}
		return k.Func(), nil
	})
}

// funcBinding adapts a checked child function for native registration builders.
// The function owns its implementation; it cannot reveal a Code tree.
func funcBinding(fn FuncValue) *Code {
	full := fn.Signature.Parameters()
	return &Code{Callable: full[0], Op: operatorType(full[0]), Args: slices.Clone(full[1:]), Overload: Overload{Result: fn.Signature.Result()}, Call: func(run *Run, target Value, args []Value) (Value, error) {
		return fn.Apply(run, fn, append([]Value{target}, args...))
	}}
}
func (c *Checker) syntaxConstructor(name string, signature, output *types.FuncType) (Intrinsic, bool, error) {
	params, full := signature.Parameters(), output.Parameters()
	form := strings.TrimSuffix(strings.TrimPrefix(name, "jel.code."), ".v1")
	op, _ := lang.LookupSource(form)
	if form == "field" {
		op = lang.OpField
	}
	if form != "field" && form != "-" && form != "not" && form != "and" && form != "or" && form != "[]" && form != ".()" {
		return Intrinsic{}, false, nil
	}
	want := 0
	if form == "field" {
		want = 1
	}
	if len(params) != want || want == 1 && !params[0].Equal(types.StrType) {
		return Intrinsic{}, false, fmt.Errorf("invalid syntax constructor %s", signature)
	}
	if len(full) < 2 {
		return Intrinsic{}, false, fmt.Errorf("missing syntax operands")
	}
	lookup := func(field string) (*Kernel, error) {
		if form == "field" {
			if len(full) != 2 {
				return nil, fmt.Errorf("field requires one operand")
			}
			return c.LookupField(full[1], field)
		}
		args := slices.Clone(full[1:])
		if form == "and" || form == "or" || form == "[]" || form == ".()" {
			if len(args) != 2 {
				return nil, fmt.Errorf("deferred operation requires two operands")
			}
			body, ok := args[1].(*types.FuncType)
			if !ok {
				return nil, fmt.Errorf("deferred body must be a function")
			}
			if form == "and" || form == "or" {
				if len(body.Parameters()) != 0 {
					return nil, fmt.Errorf("logical body must have no parameters")
				}
			} else {
				item, ok := lang.ItemType(args[0])
				if !ok || len(body.Parameters()) != 1 || !item.Equal(body.Parameters()[0]) {
					return nil, fmt.Errorf("invalid collection body signature")
				}
			}
			args[1] = body.Result()
		}
		return c.Lookup(op, args...)
	}
	if want == 0 {
		impl, err := lookup("")
		if err != nil {
			return Intrinsic{}, false, err
		}
		if !impl.Type().Equal(output.Result()) {
			return Intrinsic{}, false, fmt.Errorf("syntax result mismatch")
		}
	}
	fn := FuncValue{Signature: signature, Apply: func(_ *Run, _ Value, values []Value) (Value, error) {
		field := ""
		if want == 1 {
			field = values[0].(string)
		}
		impl, err := lookup(field)
		if err != nil {
			return nil, err
		}
		if !impl.Type().Equal(output.Result()) {
			return nil, fmt.Errorf("syntax result mismatch")
		}
		return callimpl.Syntax(output, form, impl.Func()), nil
	}}
	return Intrinsic{Name: name, Factory: true, Func: fn}, true, nil
}

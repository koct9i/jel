package code

import (
	"fmt"
	"slices"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func (r Registry) syntaxConstructor(name string, signature, output *types.FuncType) (lang.Intrinsic, bool, error) {
	params, full := signature.Parameters(), output.Parameters()
	op := syntaxFamilies[name]
	form := op.Source()
	if op == lang.OpField {
		form = "field"
	}
	want := 0
	if form == "field" {
		want = 1
	}
	if len(params) != want || want == 1 && !params[0].Equal(types.StrType) {
		return lang.Intrinsic{}, false, fmt.Errorf("invalid syntax constructor %s", signature)
	}
	if len(full) < 2 {
		return lang.Intrinsic{}, false, fmt.Errorf("missing syntax operands")
	}
	lookup := func(field string) (lang.FuncValue, error) {
		if form == "field" {
			if len(full) != 2 {
				return lang.FuncValue{}, fmt.Errorf("field requires one operand")
			}
			return LookupField(full[1], field)
		}
		args := slices.Clone(full[1:])
		if form == "and" || form == "or" || form == "[]" || form == ".()" {
			if len(args) != 2 {
				return lang.FuncValue{}, fmt.Errorf("deferred operation requires two operands")
			}
			body, ok := args[1].(*types.FuncType)
			if !ok {
				return lang.FuncValue{}, fmt.Errorf("deferred body must be a function")
			}
			if form == "and" || form == "or" {
				if len(body.Parameters()) != 0 {
					return lang.FuncValue{}, fmt.Errorf("logical body must have no parameters")
				}
			} else {
				item, ok := lang.ItemType(args[0])
				if !ok || len(body.Parameters()) != 1 || !item.Equal(body.Parameters()[0]) {
					return lang.FuncValue{}, fmt.Errorf("invalid collection body signature")
				}
			}
			args[1] = body.Result()
		}
		return Lookup(op, args...)
	}
	if want == 0 {
		impl, err := lookup("")
		if err != nil {
			return lang.Intrinsic{}, false, err
		}
		if !impl.Signature.Result().Equal(output.Result()) {
			return lang.Intrinsic{}, false, fmt.Errorf("syntax result mismatch")
		}
	}
	fn := lang.FuncValue{Signature: signature, Apply: func(_ *lang.Run, _ lang.Value, values []lang.Value) (lang.Value, error) {
		field := ""
		if want == 1 {
			field = values[0].(string)
		}
		impl, err := lookup(field)
		if err != nil {
			return nil, err
		}
		if !impl.Signature.Result().Equal(output.Result()) {
			return nil, fmt.Errorf("syntax result mismatch")
		}
		return callimpl.Syntax(output, form, impl), nil
	}}
	return lang.Intrinsic{Name: name, Factory: true, Func: fn}, true, nil
}

package code

import (
	"fmt"
	"maps"
	"slices"

	callimpl "github.com/koct9i/jel/code/call"
	"github.com/koct9i/jel/code/collection"
	"github.com/koct9i/jel/code/scalar"
	valueimpl "github.com/koct9i/jel/code/value"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

// Family binds a concrete named intrinsic from its complete signature. Bind
// checks declarations and creates functions; it never evaluates runtime inputs.
type Family struct {
	Name string
	Bind func(*types.FuncType) (lang.Intrinsic, error)
}

var syntaxFamilies = map[string]lang.Op{
	"jel.code.-.v1": lang.OpSub, "jel.code.not.v1": lang.OpNot,
	"jel.code.and.v1": lang.OpAnd, "jel.code.or.v1": lang.OpOr,
	"jel.code.field.v1": lang.OpField, "jel.code.[].v1": lang.OpFilter,
	"jel.code..().v1": lang.OpProject,
}

func syntaxName(op lang.Op) string {
	for name, candidate := range syntaxFamilies {
		if candidate == op {
			return name
		}
	}
	return ""
}

func builtinFamilies(r Registry) map[string]Family {
	result := make(map[string]Family)
	add := func(names []string, bind func(string, *types.FuncType) (lang.Intrinsic, bool, error)) {
		for _, name := range names {
			result[name] = Family{Name: name, Bind: func(sig *types.FuncType) (lang.Intrinsic, error) {
				entry, found, err := bind(name, sig)
				if !found && err == nil {
					err = fmt.Errorf("invalid intrinsic family %q", name)
				}
				return entry, err
			}}
		}
	}
	add([]string{"Cast", "Opt", "TypeOf", "TupleAt", "jel.guard.nativeInt.v1", "jel.guard.optPresent.v1"}, valueimpl.BindIntrinsic)
	for _, name := range []string{lang.OpEq.Name(), lang.OpNe.Name()} {
		result[name] = Family{Name: name, Bind: func(sig *types.FuncType) (lang.Intrinsic, error) {
			return scalar.BindAbsence(name, sig)
		}}
	}
	add([]string{"jel.at.v1", "jel.bind.v1", "jel.code.operator.v1", "jel.code.checked.v1"}, callimpl.BindIntrinsic)
	add([]string{"jel.code.ScaleShift.v1", "jel.code.list.compare.v1"}, collection.BindIntrinsic)
	add(slices.Collect(maps.Keys(syntaxFamilies)), func(name string, sig *types.FuncType) (lang.Intrinsic, bool, error) {
		output, ok := sig.Result().(*types.FuncType)
		if !ok || len(output.Parameters()) == 0 || !output.Parameters()[0].Equal(types.NullType) {
			return lang.Intrinsic{}, false, fmt.Errorf("syntax constructor must return a callable-first function")
		}
		return r.syntaxConstructor(name, sig, output)
	})
	add([]string{
		"jel.code.partial.v1", "jel.code.func.v1", "jel.code.map.lookup.v1", "jel.code.opt.call.v1",
		"jel.code.MapEach.v1", "jel.code.ScaleList.v1", "jel.code.ShiftList.v1",
		"jel.code.Reduce.v1", "jel.code.SumInt.v1", "jel.code.ProductInt.v1",
		"jel.code.lookup.v1", "jel.code.require.v1", "jel.code.map.zipExact.v1",
		"jel.code.list.left.v1", "jel.code.list.right.v1", "jel.code.list.zipExact.v1",
		"jel.code.map.left.v1", "jel.code.map.right.v1", "jel.code.describe.v1", "jel.code.signature.v1",
	}, r.operationFactory)
	return result
}

// WithFamilies registers named binders without modifying the source registry.
func (r Registry) WithFamilies(families ...Family) (Registry, error) {
	if r.ops == nil {
		r = defaults
	}
	r.families = maps.Clone(r.families)
	for _, family := range families {
		if family.Name == "" || family.Bind == nil {
			return Registry{}, fmt.Errorf("invalid intrinsic family %q", family.Name)
		}
		if _, exists := r.families[family.Name]; exists {
			return Registry{}, fmt.Errorf("duplicate intrinsic family %q", family.Name)
		}
		r.families[family.Name] = family
	}
	return r, nil
}

func (r Registry) BindIntrinsic(name string, signature *types.FuncType) (lang.Intrinsic, bool, error) {
	if r.ops == nil {
		r = defaults
	}
	if err := signature.Check(); err != nil {
		return lang.Intrinsic{}, false, err
	}
	for _, entry := range r.intrinsics {
		if entry.Name == name && entry.Func.Signature.Equal(signature) {
			return entry, true, nil
		}
	}
	family, found := r.families[name]
	if !found {
		return lang.Intrinsic{}, false, nil
	}
	entry, err := family.Bind(signature)
	if err != nil {
		return lang.Intrinsic{}, false, err
	}
	if err := entry.Check(); err != nil {
		return lang.Intrinsic{}, false, err
	}
	if entry.Name != name || !entry.Func.Signature.Equal(signature) {
		return lang.Intrinsic{}, false, fmt.Errorf("family %q returned a different intrinsic", name)
	}
	return entry, true, nil
}
func (c *Checker) BindIntrinsic(name string, signature *types.FuncType) (lang.Intrinsic, bool, error) {
	return c.registry.BindIntrinsic(name, signature)
}

func (r Registry) operationFactory(name string, signature *types.FuncType) (lang.Intrinsic, bool, error) {
	output, ok := signature.Result().(*types.FuncType)
	if !ok || len(output.Parameters()) == 0 {
		return lang.Intrinsic{}, false, fmt.Errorf("constructor %s must return a callable-first function", name)
	}
	full := output.Parameters()
	checker := r.Checker()
	base, err := checker.Resolve(full[0], full[1:]...)
	if err != nil {
		return lang.Intrinsic{}, false, err
	}
	var selected *Binding
	for _, candidate := range checker.Candidates(base) {
		if candidate.Name == name {
			selected = candidate
			break
		}
	}
	if selected == nil {
		return lang.Intrinsic{}, false, fmt.Errorf("intrinsic %q does not implement %s", name, output)
	}
	children := selected.Children
	if selected.Name == "jel.code.ScaleList.v1" || selected.Name == "jel.code.ShiftList.v1" {
		children = []*Binding{selected.Children[0].Child()}
	}
	params := signature.Parameters()
	if !selected.Signature().Equal(output) || len(params) != len(children) {
		return lang.Intrinsic{}, false, fmt.Errorf("invalid constructor signature %s", signature)
	}
	for i, child := range children {
		if child == nil || !params[i].Equal(child.Signature()) {
			return lang.Intrinsic{}, false, fmt.Errorf("invalid child signature for %s", name)
		}
	}
	build, err := operationBuilder(selected)
	if err != nil {
		return lang.Intrinsic{}, false, err
	}
	return lang.Intrinsic{Name: name, Factory: true, Func: lang.FuncValue{Signature: signature, Apply: func(_ *lang.Run, _ lang.Value, values []lang.Value) (lang.Value, error) {
		children := make([]lang.FuncValue, len(values))
		for i, value := range values {
			fn, ok := value.(lang.FuncValue)
			if !ok || fn.Apply == nil || fn.Signature == nil || !fn.Signature.Equal(params[i]) {
				return nil, fmt.Errorf("invalid child function for %s", name)
			}
			children[i] = fn
		}
		return callimpl.Kernel(output, build(children)), nil
	}}}, true, nil
}

// operationBuilder snapshots only schemas, routing and plain functions. Neither
// the constructor nor its result retains a Checker or native binding graph.
func operationBuilder(selected *Binding) (func([]lang.FuncValue) lang.CallFunc, error) {
	result, args, target := selected.Result, slices.Clone(selected.Args), selected.Callable
	switch selected.Name {
	case "jel.code.list.left.v1", "jel.code.list.right.v1", "jel.code.list.zipExact.v1", "jel.code.map.left.v1", "jel.code.map.right.v1", "jel.code.map.zipExact.v1":
		if selected.Name == "jel.code.map.zipExact.v1" && target == lang.OpZipWith {
			return func(children []lang.FuncValue) lang.CallFunc {
				return collection.ZipWith(args[0], args[1], result, callimpl.Invocation(children[0]))
			}, nil
		}
		left := args[0].Kind() == types.KindList || args[0].Kind() == types.KindMap
		right := args[1].Kind() == types.KindList || args[1].Kind() == types.KindMap
		return func(children []lang.FuncValue) lang.CallFunc {
			invoke := callimpl.Invocation(children[0])
			apply := func(run *lang.Run, a, b lang.Value) (lang.Value, error) {
				return invoke(run, lang.OperatorValue{Op: target.(*types.OperatorType)}, a, b)
			}
			binary := collection.LiftList(result, left, right, apply)
			if result.Kind() == types.KindMap {
				binary = collection.LiftMap(args[0], args[1], result, left, right, apply)
			}
			read := callimpl.BinaryRun(binary)
			return func(run *lang.Run, _ lang.Value, values []lang.Value) (lang.Value, error) { return read(run, values) }
		}, nil
	case "jel.code.partial.v1":
		partial, route := target.(*types.PartialType), slices.Clone(selected.Route)
		return func(children []lang.FuncValue) lang.CallFunc {
			return callimpl.Partial(partial, route, callimpl.Invocation(children[0]))
		}, nil
	case "jel.code.func.v1":
		return func([]lang.FuncValue) lang.CallFunc { return callimpl.Func }, nil
	case "jel.code.map.lookup.v1":
		return func([]lang.FuncValue) lang.CallFunc { return collection.Lookup(target) }, nil
	case "jel.code.opt.call.v1":
		return func([]lang.FuncValue) lang.CallFunc { return valueimpl.CallOpt }, nil
	case "jel.code.MapEach.v1":
		return func(children []lang.FuncValue) lang.CallFunc {
			return collection.MapEach(result, callimpl.Invocation(children[0]))
		}, nil
	case "jel.code.ScaleList.v1", "jel.code.ShiftList.v1":
		return func(children []lang.FuncValue) lang.CallFunc {
			return collection.MapRight(result, nil, callimpl.Invocation(children[0]))
		}, nil
	case "jel.code.Reduce.v1":
		return func(children []lang.FuncValue) lang.CallFunc {
			return collection.Reduce(callimpl.Invocation(children[0]))
		}, nil
	case "jel.code.SumInt.v1", "jel.code.ProductInt.v1":
		return func(children []lang.FuncValue) lang.CallFunc { return collection.ReduceKernel(children[0]) }, nil
	case "jel.code.lookup.v1":
		return func(children []lang.FuncValue) lang.CallFunc {
			return collection.ApplyMap(callimpl.Invocation(children[0]))
		}, nil
	case "jel.code.require.v1":
		return func(children []lang.FuncValue) lang.CallFunc {
			return collection.Require(callimpl.Invocation(children[0]))
		}, nil
	case "jel.code.describe.v1", "jel.code.signature.v1":
		apply := selected.Apply
		return func([]lang.FuncValue) lang.CallFunc { return apply }, nil
	}
	return nil, fmt.Errorf("%s has no registered constructor", selected.Form)
}

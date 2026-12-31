package exec

import (
	"fmt"
	"maps"
	"slices"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

// NativeIntrinsicName identifies the exact native implementation family.
// Its complete argument/result signature distinguishes individual overloads.
func NativeIntrinsicName(op Op) string {
	if definition, ok := lang.LookupOperation(op); ok {
		return "jel." + definition.Name + ".native.v1"
	}
	return "host." + op + ".native.v1"
}

func nativeIntrinsics(operations map[Op]Operation) []Intrinsic {
	var entries []Intrinsic
	for _, op := range slices.Sorted(maps.Keys(operations)) {
		for _, overload := range operations[op].Overloads {
			args := []types.Type{overload.Left, overload.Right}
			signature := types.Signature(args, overload.Result)
			code := &Code{Op: op, Kernel: lang.Kernel{Name: NativeIntrinsicName(op)}, Form: "native", Overload: overload,
				Callable: lang.OperatorType(op), Args: args, Metrics: Metrics{Work: 1}}
			entries = append(entries, Intrinsic{Name: code.Kernel.Name,
				Function: code.View(OperatorValue{ID: op}, signature)})
		}
	}
	return entries
}

func buildIntrinsicMap(intrinsics []Intrinsic) (types.CollectionView, error) {
	entries := make([]store.Entry[any, FunctionValue], len(intrinsics))
	for i, intrinsic := range intrinsics {
		function := intrinsic.Function
		if err := intrinsic.Check(); err != nil {
			return nil, err
		}
		entries[i] = store.Entry[any, FunctionValue]{Key: intrinsic.Key(),
			Value: function.Named(intrinsic.Name).WithFactory(intrinsic.Factory)}
	}
	table, err := memory.NewMap(lang.IntrinsicMapType, entries)
	if err != nil {
		return nil, fmt.Errorf("intrinsics: %w", err)
	}
	return store.Wrap(table), nil
}

// Intrinsics returns an immutable finite Map keyed by name and signature.
func (r Registry) Intrinsics() types.CollectionView {
	if r.ops == nil {
		r = defaults
	}
	return r.intrinsicMap
}

// WithIntrinsics snapshots additional concrete entries without modifying r.
func (r Registry) WithIntrinsics(intrinsics ...Intrinsic) (Registry, error) {
	if r.ops == nil {
		r = defaults
	}
	r.intrinsics = slices.Concat(r.intrinsics, intrinsics)
	var err error
	r.intrinsicMap, err = buildIntrinsicMap(r.intrinsics)
	if err != nil {
		return Registry{}, err
	}
	return r, nil
}

func (r Registry) BindIntrinsic(name string, signature *types.FunctionType) (Intrinsic, bool, error) {
	return r.Checker().BindIntrinsic(name, signature)
}

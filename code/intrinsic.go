package code

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/memory"
	"github.com/koct9i/jel/types"
)

func nativeIntrinsics(operations map[lang.Op]Operation) []lang.Intrinsic {
	var entries []lang.Intrinsic
	for _, op := range sortedOperations(operations) {
		for _, overload := range operations[op].Overloads {
			args := []types.Type{overload.Left, overload.Right}
			signature := types.Signature(args, overload.Result)
			code := Native(op, "native", overload)
			code.Metrics = lang.Metrics{Work: 1}
			entries = append(entries, lang.Intrinsic{Name: code.Name,
				Func: code.View(lang.OperatorValue{Op: op}, signature)})
		}
	}
	return entries
}

func buildIntrinsicMap(intrinsics []lang.Intrinsic) (types.CollectionView, error) {
	entries := make([]store.Entry[any, lang.FuncValue], len(intrinsics))
	for i, intrinsic := range intrinsics {
		fn := intrinsic.Func
		if err := intrinsic.Check(); err != nil {
			return nil, err
		}
		entries[i] = store.Entry[any, lang.FuncValue]{Key: intrinsic.Key(),
			Value: fn.Named(intrinsic.Name).WithFactory(intrinsic.Factory)}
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
func (r Registry) WithIntrinsics(intrinsics ...lang.Intrinsic) (Registry, error) {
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

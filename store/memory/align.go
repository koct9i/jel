package memory

import (
	"context"
	"errors"
	"fmt"

	"github.com/koct9i/jel/store"
	"github.com/koct9i/jel/store/internal/collection"
	"github.com/koct9i/jel/types"
)

// ErrSupportMismatch reports unequal Map key sets.
var ErrSupportMismatch = errors.New("Map support mismatch")

type support struct {
	items  map[string]store.Entry[any, any]
	source store.Map[any, any]
}

// Snapshot just keys when possible. For traversal-only providers retain
// the entries from the same pass so evaluation never rereads a stream.
func indexSupport(ctx context.Context, view types.CollectionView) (support, error) {
	s := support{items: make(map[string]store.Entry[any, any])}
	keyType := view.Type().Key()
	add := func(entry store.Entry[any, any]) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		id, err := collection.KeyID(keyType, entry.Key)
		if err != nil {
			return err
		}
		if _, exists := s.items[id]; exists {
			return fmt.Errorf("duplicate Map key %v", entry.Key)
		}
		s.items[id] = entry
		return nil
	}
	if m, ok := view.(store.Map[any, any]); ok {
		s.source = m
		for key, err := range m.Keys(ctx) {
			if err != nil {
				return support{}, err
			}
			if err := add(store.Entry[any, any]{Key: key}); err != nil {
				return support{}, err
			}
		}
	} else {
		for entry, err := range view.Entries(ctx) {
			if err != nil {
				return support{}, err
			}
			if err := add(entry); err != nil {
				return support{}, err
			}
		}
	}
	return s, nil
}

func (s support) value(ctx context.Context, entry store.Entry[any, any]) (any, error) {
	if s.source == nil {
		return entry.Value, nil
	}
	opt, err := s.source.Lookup(ctx, entry.Key)
	if err != nil {
		return nil, err
	}
	v, ok := opt.Get()
	if !ok {
		return nil, fmt.Errorf("%w: missing key %v", ErrSupportMismatch, entry.Key)
	}
	return v, nil
}

// ZipExact checks both supports using Jel key equality before combining
// any payloads. The result has no traversal order guarantee.
func ZipExact(ctx context.Context, left, right types.CollectionView, result types.Type, combine func(any, any) (any, error)) (store.SizedMap[any, any], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if result.Kind() != types.KindMap || left.Type().Kind() != types.KindMap || right.Type().Kind() != types.KindMap ||
		!left.Type().Key().Equal(result.Key()) || !right.Type().Key().Equal(result.Key()) {
		return nil, fmt.Errorf("exact alignment requires Maps with equal key types")
	}
	a, err := indexSupport(ctx, left)
	if err != nil {
		return nil, err
	}
	b, err := indexSupport(ctx, right)
	if err != nil {
		return nil, err
	}
	if len(a.items) != len(b.items) {
		return nil, fmt.Errorf("%w: %d and %d keys", ErrSupportMismatch, len(a.items), len(b.items))
	}
	for id, entry := range a.items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, ok := b.items[id]; !ok {
			return nil, fmt.Errorf("%w: missing right key %v", ErrSupportMismatch, entry.Key)
		}
	}
	out := make([]store.Entry[any, any], 0, len(a.items))
	for id, entry := range a.items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		x, err := a.value(ctx, entry)
		if err != nil {
			return nil, err
		}
		y, err := b.value(ctx, b.items[id])
		if err != nil {
			return nil, err
		}
		v, err := combine(x, y)
		if err != nil {
			return nil, fmt.Errorf("Map key %v: %w", entry.Key, err)
		}
		out = append(out, store.Entry[any, any]{Key: entry.Key, Value: v})
	}
	return NewMap(result, out)
}

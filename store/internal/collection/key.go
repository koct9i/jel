package collection

import (
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/koct9i/jel/types"
)

// KeyID identifies a key within one fixed schema. Ordinary component shapes
// come from the schema; Type values encode their own descriptor structure.
func KeyID(schema types.Type, key any) (string, error) {
	if err := schema.Validate(key); err != nil {
		return "", err
	}
	b, err := appendKey(nil, key)
	return string(b), err
}

func appendKey(b []byte, key any) ([]byte, error) {
	switch k := key.(type) {
	case nil, struct{}:
		return b, nil
	case bool:
		if k {
			return append(b, 1), nil
		}
		return append(b, 0), nil
	case int64:
		return binary.AppendVarint(b, k), nil
	case time.Duration:
		return binary.AppendVarint(b, int64(k)), nil
	case time.Time:
		b = binary.AppendVarint(b, k.Unix())
		return binary.AppendUvarint(b, uint64(k.Nanosecond())), nil
	case string:
		b = binary.AppendUvarint(b, uint64(len(k)))
		return append(b, k...), nil
	case types.Type:
		id, err := types.KeyID(k)
		if err != nil {
			return nil, err
		}
		b = binary.AppendUvarint(b, uint64(len(id)))
		return append(b, id...), nil
	case types.Tuple:
		for _, item := range k {
			var err error
			b, err = appendKey(b, item)
			if err != nil {
				return nil, err
			}
		}
		return b, nil
	default:
		r, ok := types.AsRecord(k)
		if !ok {
			return nil, fmt.Errorf("unsupported map key %T", key)
		}
		for _, name := range slices.Sorted(maps.Keys(r)) {
			var err error
			b, err = appendKey(b, r[name])
			if err != nil {
				return nil, err
			}
		}
		return b, nil
	}
}

// Never expose mutable key storage to callers or generators.
func cloneKey[K any](key K) K {
	switch k := any(key).(type) {
	case types.Tuple:
		out := make(types.Tuple, len(k))
		for i, item := range k {
			out[i] = cloneKey(item)
		}
		return any(out).(K)
	case types.Record:
		return any(cloneRecord(k)).(K)
	case map[string]any:
		return any(cloneRecord(k)).(K)
	default:
		return key
	}
}

func cloneRecord[R ~map[string]any](r R) R {
	out := make(R, len(r))
	for name, field := range r {
		out[name] = cloneKey(field)
	}
	return out
}

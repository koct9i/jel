package types

import (
	bin "encoding/binary"
	"maps"
	"slices"
)

// KeyID returns an opaque process-local key for a checked type descriptor.
// Keys are equal exactly when Type.Equal reports equality. Operator and nominal
// declaration identities are process-local; keys are not a serialization format.
func KeyID(t Type) (string, error) {
	if err := t.Check(); err != nil {
		return "", err
	}
	return string(appendTypeKey(nil, t)), nil
}

func keyText(dst []byte, text string) []byte {
	dst = bin.AppendUvarint(dst, uint64(len(text)))
	return append(dst, text...)
}

func appendTypeKey(dst []byte, t Type) []byte {
	dst = keyText(dst, string(t.Kind()))
	switch t := t.(type) {
	case *NominalType:
		return bin.AppendUvarint(dst, t.identity)
	case *OperatorType:
		return bin.AppendUvarint(dst, t.identity)
	case *RecordType:
		names := slices.Sorted(maps.Keys(t.fields))
		dst = bin.AppendUvarint(dst, uint64(len(names)))
		for _, name := range names {
			dst = keyText(dst, name)
			dst = appendTypeKey(dst, t.fields[name])
		}
		return dst
	case *UnionType:
		return appendMemberKeys(dst, t.args)
	case *IntersectionType:
		return appendMemberKeys(dst, t.args)
	default:
		args := t.Args()
		dst = bin.AppendUvarint(dst, uint64(len(args)))
		for _, arg := range args {
			dst = appendTypeKey(dst, arg)
		}
		return dst
	}
}

func appendMemberKeys(dst []byte, members []Type) []byte {
	keys := make([]string, len(members))
	for i, member := range members {
		keys[i] = string(appendTypeKey(nil, member))
	}
	slices.Sort(keys)
	dst = bin.AppendUvarint(dst, uint64(len(keys)))
	for _, key := range keys {
		dst = keyText(dst, key)
	}
	return dst
}

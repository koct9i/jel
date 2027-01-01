package lang

import (
	"fmt"

	"github.com/koct9i/jel/types"
)

// Intrinsic names a concrete implementation. The name and the function's
// complete signature together identify one immutable registry entry.
type Intrinsic struct {
	Name string
	Func FuncValue
	// Factory composes child functions and immutable metadata into a function.
	// It never invokes a supplied function or reads invocation values.
	Factory bool
}

// Check validates a concrete entry without invoking its implementation.
func (i Intrinsic) Check() error {
	if i.Name == "" || i.Func.Signature == nil || i.Func.Apply == nil {
		return fmt.Errorf("intrinsic %q requires a name, signature and implementation", i.Name)
	}
	if err := i.Func.Signature.Check(); err != nil {
		return fmt.Errorf("intrinsic %q: %w", i.Name, err)
	}
	if i.Factory && i.Func.Signature.Result().Kind() != types.KindFunc {
		return fmt.Errorf("intrinsic constructor %q must return a function", i.Name)
	}
	return nil
}

// Key returns this entry's name and complete signature for the builtin Map.
func (i Intrinsic) Key() types.Record {
	return types.Record{"name": i.Name, "signature": i.Func.Signature}
}

var (
	IntrinsicKeyType = types.RecordOf(map[string]types.Type{
		"name": types.StrType, "signature": types.TypeType,
	})
	IntrinsicMapType = types.MapOf(IntrinsicKeyType, types.AnyType)
)

// IntrinsicSource exposes the builtin Map of concrete callable values.
// Every key's signature must equal its function value's signature.
type IntrinsicSource interface {
	Intrinsics() types.CollectionView
}

// IntrinsicResolver binds a concrete member of a parameterized intrinsic
// family, including ordinary kernels and constructors. It returns false for
// an unknown name and never selects by cost.
type IntrinsicResolver interface {
	BindIntrinsic(string, *types.FuncType) (Intrinsic, bool, error)
}

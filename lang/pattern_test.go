package lang_test

import (
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestSubstituteChecksConstructorResults(t *testing.T) {
	valid := lang.Partial(lang.OperatorPattern(lang.OpMul), lang.Blank(), lang.Var("T"))
	want := types.PartialOf(lang.OpMul, types.BlankType, types.IntType)
	if got, ok := valid.Substitute(lang.Bindings{"T": types.IntType}); !ok || !got.Equal(want) {
		t.Fatal(got, ok)
	}
	for _, pattern := range []lang.Pattern{
		lang.Partial(lang.OperatorPattern(lang.OpMul)),
		lang.Partial(lang.OperatorPattern(lang.OpMul), lang.Exact(types.IntType)),
		lang.Partial(lang.Exact(types.UnresolvedType), lang.Blank()),
		lang.Map(lang.Exact(types.FloatType), lang.Exact(types.IntType)),
		lang.Array(lang.Exact(types.InvalidType)),
	} {
		if got, ok := pattern.Substitute(nil); ok || got != types.InvalidType {
			t.Fatalf("accepted invalid constructor %s: %v, %v", pattern, got, ok)
		}
	}
}

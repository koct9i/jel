package code_test

import (
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestBlanks(t *testing.T) {
	for _, p := range []code.Pattern{code.Any(), code.Var("T"), code.Exact(types.BlankType), code.OperatorPattern(lang.OpAdd)} {
		if p.Match(types.BlankType, code.Bindings{}) {
			t.Fatal(p)
		}
	}
	if !code.Blank().Match(types.BlankType, nil) || code.Blank().Match(types.AnyType, nil) || code.Exact(types.AnyType).Match(types.IntType, nil) {
		t.Fatal("wrong blank or any match")
	}
	p := code.Partial(code.OperatorPattern(lang.OpMul), code.Blank(), code.Var("T"))
	b := code.Bindings{}
	v := types.PartialOf(lang.OpMul, types.BlankType, types.IntType)
	if !p.Match(v, b) || b["T"] != types.IntType {
		t.Fatal(b)
	}
	if got, ok := p.Substitute(b); !ok || !got.Equal(v) {
		t.Fatal(got)
	}
}

func TestRepeatedMapKeys(t *testing.T) {
	host := types.Nominal("Host", types.StrType)
	other := types.Nominal("Host", types.StrType)
	b := code.Bindings{}
	p := code.Map(code.Var("K"), code.Any())
	if !p.Match(types.MapOf(host, types.IntType), b) || !p.Match(types.MapOf(host, types.FloatType), b) || p.Match(types.MapOf(other, types.FloatType), b) {
		t.Fatal(b)
	}
}

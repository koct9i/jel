package code_test

import (
	"testing"

	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestBlanks(t *testing.T) {
	for _, p := range []lang.Pattern{lang.Any(), lang.Var("T"), lang.Exact(types.BlankType), lang.OperatorPattern(lang.OpAdd)} {
		if p.Match(types.BlankType, lang.Bindings{}) {
			t.Fatal(p)
		}
	}
	if !lang.Blank().Match(types.BlankType, nil) || lang.Blank().Match(types.AnyType, nil) || lang.Exact(types.AnyType).Match(types.IntType, nil) {
		t.Fatal("wrong blank or any match")
	}
	p := lang.Partial(lang.OperatorPattern(lang.OpMul), lang.Blank(), lang.Var("T"))
	b := lang.Bindings{}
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
	b := lang.Bindings{}
	p := lang.Map(lang.Var("K"), lang.Any())
	if !p.Match(types.MapOf(host, types.IntType), b) || !p.Match(types.MapOf(host, types.FloatType), b) || p.Match(types.MapOf(other, types.FloatType), b) {
		t.Fatal(b)
	}
}

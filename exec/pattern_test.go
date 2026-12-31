package exec_test

import (
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestBlanks(t *testing.T) {
	for _, p := range []exec.Pattern{exec.Any(), exec.Var("T"), exec.Exact(types.BlankType), exec.OperatorPattern(lang.OpAdd)} {
		if p.Match(types.BlankType, exec.Bindings{}) {
			t.Fatal(p)
		}
	}
	if !exec.Blank().Match(types.BlankType, nil) || exec.Blank().Match(types.AnyType, nil) || exec.Exact(types.AnyType).Match(types.IntType, nil) {
		t.Fatal("wrong blank or Any match")
	}
	p := exec.Partial(exec.OperatorPattern(lang.OpMul), exec.Blank(), exec.Var("T"))
	b := exec.Bindings{}
	v := types.PartialOf(lang.OpMul, types.BlankType, types.IntType)
	if !p.Match(v, b) || b["T"] != types.IntType {
		t.Fatal(b)
	}
	if got, ok := p.Substitute(b); !ok || !got.Equal(v) {
		t.Fatal(got)
	}
}

func TestRepeatedMapKeys(t *testing.T) {
	host := types.Nominal("Host", types.StringType)
	other := types.Nominal("Host", types.StringType)
	b := exec.Bindings{}
	p := exec.Map(exec.Var("K"), exec.Any())
	if !p.Match(types.MapOf(host, types.IntType), b) || !p.Match(types.MapOf(host, types.FloatType), b) || p.Match(types.MapOf(other, types.FloatType), b) {
		t.Fatal(b)
	}
}

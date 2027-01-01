package exec_test

import (
	"reflect"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/types"
)

func TestPrepareBindsSharedSyntaxPerLexicalScope(t *testing.T) {
	shared := &expr.Ref{Name: "x"}
	shared.SetType(types.IntType)
	call := func(value int64) expr.Expr {
		fn := &expr.Func{Params: []expr.Parameter{{Name: "x"}}, Body: shared}
		fn.SetType(types.Signature([]types.Type{types.IntType}, types.IntType))
		arg := &expr.Int{N: value}
		arg.SetType(types.IntType)
		call := &expr.Call{Callee: fn, Args: []expr.Expr{arg}}
		call.SetType(types.IntType)
		return call
	}
	root := &expr.ListExpr{Items: []expr.Expr{call(2), call(3)}}
	root.SetType(types.ListOf(types.IntType))
	p, err := exec.Prepare(root, exec.Environment{Input: nil})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, types.List{int64(2), int64(3)}) {
		t.Fatal(got, err)
	}
}

func TestPrepareRejectsMalformedPartial(t *testing.T) {
	op := &expr.OperatorRef{Op: lang.OpAdd}
	op.SetType(lang.OpAdd)
	root := &expr.Call{Callee: op, Args: []expr.Expr{&expr.Blank{}, &expr.Blank{}}}
	root.SetType(types.IntType)
	if _, err := exec.Prepare(root, exec.Environment{Input: nil}); err == nil {
		t.Fatal("accepted partial construction with a non-partial result type")
	}
}

package plan_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/koct9i/jel/exec"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/store/generated"
	"github.com/koct9i/jel/types"
)

func TestTypeCallsUseCastAndInference(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   any
		typ    types.Type
	}{
		{`int(1)`, int64(1), types.IntType},
		{`number(1)`, int64(1), types.NumberType},
		{`$T:=type<int>;$T(2)`, int64(2), types.IntType},
		{`$T:any:=type<int>;$T(2)`, int64(2), types.IntType},
		{`$value:any:=2;int($value)`, int64(2), types.IntType},
		{`array<number>([1,2])`, types.Array{int64(1), int64(2)}, types.ArrayOf(types.NumberType)},
		{`tuple<int,string>((1,"s"))`, types.Tuple{int64(1), "s"}, types.TupleOf(types.IntType, types.StringType)},
		{`type<{a:int}>({a:1})`, types.Record{"a": int64(1)}, types.RecordOf(map[string]types.Type{"a": types.IntType})},
		{`function<int,int>(function($x){$x})(3)`, int64(3), types.IntType},
		{`$f:=function($x){$x};function<int,int>($f)(3)`, int64(3), types.IntType},
		{`function<(int,int),int>((+))(1,2)`, int64(3), types.IntType},
		{`[1,2] ~> array<number>()`, types.Array{int64(1), int64(2)}, types.ArrayOf(types.NumberType)},
		{`type(type<int>)`, types.TypeType, types.TypeType},
		{`type(type<int>)(3)`, types.IntType, types.TypeType},
	} {
		t.Run(tc.source, func(t *testing.T) {
			c := plan.Compiler{Operations: exec.Registry{}}
			source := parse(t, tc.source)
			before := canonical(t, source)
			p := compilePlan(t, c, source, types.NeverType)
			if canonical(t, source) != before {
				t.Fatal("changed source")
			}
			for range 2 {
				if !p.Type().Equal(tc.typ) {
					t.Fatal(p.Type(), tc.typ)
				}
				if got, err := p.Eval(nil, nil); err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatal(got, err)
				}
				p = reloadProgram(t, c, p, types.NeverType, nil)
			}
		})
	}
}

func TestTypeCallsGuideIntrinsicResultMatch(t *testing.T) {
	registry, err := (exec.Registry{}).WithIntrinsics(
		exec.Intrinsic{Name: "test.result", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{types.IntType}, types.IntType), Apply: func(_ *lang.Run, _ any, args []any) (any, error) { return args[0], nil }}},
		exec.Intrinsic{Name: "test.result", Function: lang.FunctionValue{Signature: types.Signature([]types.Type{types.IntType}, types.StringType), Apply: func(*lang.Run, any, []any) (any, error) { return "selected", nil }}},
	)
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: registry}
	for _, source := range []string{`string(Ic("test.result",1))`, `string((1,) ~> "test.result")`, `$T:=type<string>;$T((1,) ~> "test.result")`} {
		p := compilePlan(t, c, parse(t, source), types.NeverType)
		p = reloadProgram(t, c, p, types.NeverType, nil)
		if got, err := p.Eval(nil, nil); err != nil || got != "selected" {
			t.Fatal(source, got, err)
		}
	}
}

func TestTypeCallsPreserveDeclaredIdentity(t *testing.T) {
	id := types.Nominal("Hidden", types.IntType)
	resolver, err := types.NewResolver(map[string]types.Type{"app.ID": id, "app.id": id})
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Types: resolver, Operations: exec.Registry{}}
	names := map[string]types.Type{"value": types.AnyType}
	for _, source := range []string{`app.ID($value)`, `type<app.id>($value)`, `$T:=type<app.ID>;$T($value)`} {
		p, err := c.Compile(parse(t, source), types.NeverType, names)
		if err != nil {
			t.Fatal(source, err)
		}
		for range 2 {
			if p.Type() != id {
				t.Fatal("lost nominal identity", p.Type())
			}
			if got, err := p.Eval(nil, types.Record{"value": int64(7)}); err != nil || got != int64(7) {
				t.Fatal(source, got, err)
			}
			p = reloadProgram(t, c, p, types.NeverType, names)
		}
	}
}

func TestTypeSyntaxPreservesContextFieldCalls(t *testing.T) {
	function := lang.FunctionValue{
		Signature: types.Signature([]types.Type{types.IntType}, types.IntType),
		Apply: func(_ *lang.Run, _ any, args []any) (any, error) {
			return args[0].(int64) + 1, nil
		},
	}
	input := types.RecordOf(map[string]types.Type{
		"int": function.Signature, "type": function.Signature,
		"app": types.RecordOf(map[string]types.Type{"ID": function.Signature}),
	})
	value := types.Record{"int": function, "type": function, "app": types.Record{"ID": function}}
	for _, source := range []string{`$.int(1)`, `$.app.ID(1)`, `$.type(1)`, `.int(1)`, `.app.ID(1)`, `.type(1)`} {
		c := plan.Compiler{Operations: exec.Registry{}}
		p := compilePlan(t, c, parse(t, source), input)
		p = reloadProgram(t, c, p, input, nil)
		if got, err := p.Eval(value, nil); err != nil || got != int64(2) {
			t.Fatal(source, got, err)
		}
	}
}

func TestTypeCalleeDoesNotExecuteKernelDuringCompilation(t *testing.T) {
	calls := 0
	registry, err := (exec.Registry{}).WithIntrinsics(exec.Intrinsic{
		Name: "test.type",
		Function: lang.FunctionValue{
			Signature: types.Signature(nil, types.TypeType),
			Apply: func(*lang.Run, any, []any) (any, error) {
				calls++
				return types.IntType, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{`Ic("test.type")(1)`, `$T:=Ic("test.type");$T(1)`} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, registry); err == nil || !strings.Contains(err.Error(), "compile-time type") {
			t.Fatal(source, err)
		}
	}
	if calls != 0 {
		t.Fatal("compilation executed the kernel", calls)
	}
}

func TestTypeCallReadsArgumentOnce(t *testing.T) {
	reads := 0
	failure := errors.New("read failed")
	value, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { reads++; return 3, nil })
	if err != nil {
		t.Fatal(err)
	}
	c := plan.Compiler{Operations: exec.Registry{}}
	names := map[string]types.Type{"value": types.AnyType}
	p, err := c.Compile(parse(t, `int($value)`), types.NeverType, names)
	if err != nil {
		t.Fatal(err)
	}
	p = reloadProgram(t, c, p, types.NeverType, names)
	if reads != 0 {
		t.Fatal("compilation read the argument")
	}
	for range 2 {
		if got, err := p.Eval(nil, types.Record{"value": value}); err != nil || got != int64(3) {
			t.Fatal(got, err)
		}
	}
	if reads != 2 {
		t.Fatal(reads)
	}
	broken, err := generated.NewScalar(types.IntType, func(context.Context) (int64, error) { return 0, failure })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Eval(nil, types.Record{"value": broken}); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if _, err := p.Eval(nil, types.Record{"value": "wrong"}); err == nil || !strings.Contains(err.Error(), "cast to int") {
		t.Fatal(err)
	}
}

func TestTypeCallsRejectInvalidApplications(t *testing.T) {
	for _, source := range []string{`int()`, `int(1,2)`, `int(_)`, `string(1)`, `float(1)`, `type()`, `type(1,2)`, `type(_)`, `3 ~> type`} {
		if _, err := plan.Compile(parse(t, source), types.NeverType, nil, exec.Registry{}); err == nil {
			t.Fatal("accepted", source)
		}
	}
	c := plan.Compiler{Operations: exec.Registry{}}
	if _, err := c.Compile(parse(t, `$T(1)`), types.NeverType, map[string]types.Type{"T": types.TypeType}); err == nil || !strings.Contains(err.Error(), "compile-time type") {
		t.Fatal(err)
	}
}

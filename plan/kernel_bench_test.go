package plan_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

// BenchmarkKernelSelection includes evaluation and schema validation, with
// planning, JSON loading and preparation outside the timed loop.
func BenchmarkKernelSelection(b *testing.B) {
	for _, operation := range []struct{ name, source, generic, specialized string }{
		{"map", "map($, (*)(_, 2))", "MapEach", "ScaleList"},
		{"reduce", "reduce($, (+))", "Reduce", "SumInt"},
	} {
		for _, n := range []int{128, 4096} {
			input := make(types.List, n)
			for i := range input {
				input[i] = int64(i)
			}
			var expected any
			for _, form := range []string{operation.generic, operation.specialized} {
				compiler := plan.Compiler{Operations: code.Registry{}, Estimate: func(candidate plan.Candidate[expr.Expr]) plan.Cost {
					if candidate.Form == form {
						return plan.Cost{}
					}
					return candidate.Local
				}}
				tree, err := expr.Parse(operation.source)
				if err != nil {
					b.Fatal(err)
				}
				planned, err := compiler.Plan(tree, types.ListOf(types.IntType), nil)
				if err != nil {
					b.Fatal(err)
				}
				if got := selectedForm(planned.Root()); got != form {
					b.Fatalf("selected %s, expected %s", got, form)
				}
				for _, reload := range []bool{false, true} {
					current := planned
					if reload {
						wire, err := json.Marshal(planned)
						if err != nil {
							b.Fatal(err)
						}
						tree, err := expr.DecodeJSON(wire)
						if err != nil {
							b.Fatal(err)
						}
						current, err = compiler.Load(tree, types.ListOf(types.IntType), nil)
						if err != nil {
							b.Fatal(err)
						}
					}
					program, err := current.Prepare(nil)
					if err != nil {
						b.Fatal(err)
					}
					result, err := program.Eval(input, nil)
					if err != nil {
						b.Fatal(err)
					}
					if expected == nil {
						expected = result
					} else if !reflect.DeepEqual(result, expected) {
						b.Fatal("kernel selection or loading changed the result")
					}
					b.Run(fmt.Sprintf("%s/%d/%s/reload=%v", operation.name, n, form, reload), func(b *testing.B) {
						b.ReportAllocs()
						for b.Loop() {
							if _, err := program.Eval(input, nil); err != nil {
								b.Fatal(err)
							}
						}
					})
				}
			}
		}
	}
}

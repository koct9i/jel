package expr_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func TestExecutableSyntaxRoundTrip(t *testing.T) {
	for _, wire := range []string{
		`{"guard":{"predicate":"test.guard","checks":[{"$":"capture"}],"then":1,"else":null}}`,
		`{"func":{"params":[{"name":"item","context":true,"type":"int"}],"body":{"$":null}}}`,
	} {
		tree, err := expr.DecodeJSON([]byte(wire))
		if err != nil {
			t.Fatal(err)
		}
		copy, err := expr.NewTree(expr.Clone(tree.Root()))
		if err != nil || canonical(t, copy) != canonical(t, tree) {
			t.Fatal(err)
		}
		if _, err := expr.Format(tree); err == nil {
			t.Fatal("formatted JSON-only syntax")
		}
	}
	for _, wire := range []string{
		`{"guard":{"checks":[],"then":1,"else":2}}`,
		`{"guard":{"predicate":"","checks":[],"then":1,"else":2}}`,
		`{"guard":{"predicate":"test.guard","checks":[],"then":1,"typo":2}}`,
		`{"guard":{"predicate":"test.guard","checks":[],"typo":1,"else":2}}`,
		`{"guard":{"predicate":"test.guard","checks":[1],"then":1,"else":2}}`,
		`{"func":{"params":[{"name":"a","context":true},{"name":"b","context":true}],"body":1}}`,
		`{"block":[{":=":[{"name":"a","context":true},1]},2]}`,
	} {
		if _, err := expr.DecodeJSON([]byte(wire)); err == nil {
			t.Fatal("accepted malformed executable syntax", wire)
		}
	}
}

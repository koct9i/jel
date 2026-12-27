package plan_test

import (
	"testing"

	"github.com/koct9i/jel/expr"
)

func decode(t *testing.T, data string) *expr.Tree {
	t.Helper()
	tree, err := expr.DecodeJSON([]byte(data))
	if err != nil {
		t.Fatalf("DecodeJSON(%s): %v", data, err)
	}
	return tree
}

func parse(t *testing.T, source string) *expr.Tree {
	t.Helper()
	tree, err := expr.Parse(source)
	if err != nil {
		t.Fatalf("Parse(%q): %v", source, err)
	}
	return tree
}

func canonical(t *testing.T, tree *expr.Tree) string {
	t.Helper()
	data, err := expr.EncodeJSON(tree)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

package main

import (
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		out  string
		err  string
	}{
		{[]string{"not", "false"}, 0, "true", ""},
		{[]string{"-42"}, 0, "-42", ""},
		{[]string{`[{name: "Ada", age: 18}, {name: "Bo", age: 16}][age >= 18].name`}, 0, `["Ada"]`, ""},
		{[]string{"$typeOf((* )(_, 2))"}, 0, `"Partial<Operator<Mul>, _, Int>"`, ""},
		{[]string{"$reduce([2,3,4], (*))"}, 0, "24", ""},
		{[]string{"--help"}, 0, usage, ""},
		{nil, 2, "", usage},
		{[]string{"1 >="}, 1, "", "expected expression"},
		{[]string{"$missing"}, 1, "", "undefined $missing"},
		{[]string{"-(-9223372036854775808)"}, 1, "", "overflows Int"},
	} {
		var out, errs strings.Builder
		code := run(tc.args, &out, &errs)
		if code != tc.code || strings.TrimSpace(out.String()) != tc.out ||
			!strings.Contains(errs.String(), tc.err) || (tc.err == "" && errs.Len() != 0) {
			t.Errorf("run(%q) returned %d, stdout %q, stderr %q", tc.args, code, out.String(), errs.String())
		}
	}
}

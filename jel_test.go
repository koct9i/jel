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
		{[]string{"1==1"}, 0, "true", ""},
		{[]string{"-42"}, 0, "-42", ""},
		{[]string{"type(3)"}, 0, `"int"`, ""},
		{[]string{`type("map")`}, 0, `"str"`, ""},
		{[]string{`str("map")`}, 0, `"map"`, ""},
		{[]string{"type(int)"}, 0, `"type"`, ""},
		{[]string{"type(null)"}, 0, `"null"`, ""},
		{[]string{"type(none)"}, 0, `"none"`, ""},
		{[]string{"type(type)"}, 0, `"type"`, ""},
		{[]string{"map<str, int>"}, 0, `"map<str, int>"`, ""},
		{[]string{`map([1,2], func($x:int){$x+1})`}, 0, `[2,3]`, ""},
		{[]string{`[{name: "Ada", age: 18}, {name: "Bo", age: 16}][.age >= 18].name`}, 0, `["Ada"]`, ""},
		{[]string{"type((* )(_, 2))"}, 0, `"partial<operator<Mul>, _, int>"`, ""},
		{[]string{"reduce([2,3,4], (*))"}, 0, "24", ""},
		{[]string{"--help"}, 0, usage, ""},
		{nil, 2, "", usage},
		{[]string{"1 >="}, 1, "", "expected expression"},
		{[]string{"1 = 1"}, 1, "", "unexpected character"},
		{[]string{"$missing"}, 1, "", "undefined $missing"},
		{[]string{"-(-9223372036854775808)"}, 1, "", "overflows int"},
	} {
		var out, errs strings.Builder
		code := run(tc.args, &out, &errs)
		if code != tc.code || strings.TrimSpace(out.String()) != tc.out ||
			!strings.Contains(errs.String(), tc.err) || (tc.err == "" && errs.Len() != 0) {
			t.Errorf("run(%q) returned %d, stdout %q, stderr %q", tc.args, code, out.String(), errs.String())
		}
	}
}

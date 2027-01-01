package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/koct9i/jel/code"
	"github.com/koct9i/jel/expr"
	"github.com/koct9i/jel/lang"
	"github.com/koct9i/jel/plan"
	"github.com/koct9i/jel/types"
)

const usage = `Usage: jel EXPRESSION
Evaluate a Jel expression and print its result as JSON.
Example: jel '[1, 2, 3][$ >= 2]'`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	if err := evaluate(strings.Join(args, " "), stdout); err != nil {
		fmt.Fprintln(stderr, "jel:", err)
		return 1
	}
	return 0
}

func evaluate(source string, out io.Writer) error {
	tree, err := expr.Parse(source)
	if err != nil {
		return err
	}
	program, err := plan.Compile(tree, nil, nil, code.Registry{})
	if err != nil {
		return err
	}
	result, err := program.Eval(nil, nil)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(display(result))
}

// Reflection returns actual descriptors. Use their public spellings for
// display without serializing runtime identities or closure state.
func display(value any) any {
	switch v := value.(type) {
	case types.Type:
		return v.String()
	case lang.OperatorValue:
		return v.Type().String()
	case lang.PartialValue:
		return v.Type().String()
	case lang.FuncValue:
		return v.Type().String()
	case types.List:
		out := make(types.List, len(v))
		for i, item := range v {
			out[i] = display(item)
		}
		return out
	case types.Record:
		out := make(types.Record, len(v))
		for key, item := range v {
			out[key] = display(item)
		}
		return out
	}
	return value
}

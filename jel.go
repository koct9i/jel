package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/koct9i/jel/ast"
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
	tree, err := ast.Parse(source)
	if err != nil {
		return err
	}
	program, err := tree.Compile(ast.NeverType, nil)
	if err != nil {
		return err
	}
	result, err := program.Eval(nil, nil)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(result)
}

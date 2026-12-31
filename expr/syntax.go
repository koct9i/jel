package expr

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/koct9i/jel/lang"
)

// SyntaxError identifies a source line/column or a JSON Pointer fragment.
type SyntaxError struct {
	Origin  string
	Message string
}

func (e *SyntaxError) Error() string {
	if e.Origin == "" {
		return e.Message
	}
	return e.Origin + ": " + e.Message
}

func syntax(pos, format string, args ...any) error {
	return &SyntaxError{Origin: pos, Message: fmt.Sprintf(format, args...)}
}

// ValidIdentifier reports whether s can name a variable or declaration.
func ValidIdentifier(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !(i > 0 && unicode.IsDigit(r)) {
			return false
		}
	}
	return s != ""
}

// ValidTypeName reports whether s is a dot-separated type name.
func ValidTypeName(s string) bool {
	for _, part := range strings.Split(s, ".") {
		if !ValidIdentifier(part) {
			return false
		}
	}
	return true
}

// Reserved reports whether a single-key expression object requires dispatch
// as an operation, or escaping as @record when it represents a Record.
func Reserved(key string) bool {
	if key == "Ic" || strings.HasPrefix(key, "$") || strings.HasPrefix(key, "@") {
		return true
	}
	if key == "" {
		return false
	}
	for _, r := range key {
		if !strings.ContainsRune("!%&()*+-./:;<=>?[]^{|}~", r) {
			return false
		}
	}
	return true
}

func sourceOperator(source string) lang.Op { op, _ := lang.LookupSource(source); return op }

func bareField(s string) bool {
	if !ValidIdentifier(s) {
		return false
	}
	switch s {
	case "_", "true", "false", "null", "none", "unit", "function", "map", "not", "and", "or", "Ic":
		return false
	}
	return true
}

func capitalizedTypeName(name string) bool {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	for _, r := range name {
		return unicode.IsUpper(r) || unicode.IsTitle(r)
	}
	return false
}

func typeCallSyntax(t TypeExpr) bool {
	var name string
	switch n := t.(type) {
	case *TypeName:
		name = n.Name
	case *TypeApply:
		if n.Name == "->" {
			return true
		}
		name = n.Name
	}
	first, _, _ := strings.Cut(name, ".")
	return capitalizedTypeName(name) && bareField(first) && first != "type"
}

func pipelineStage(e Expr) bool {
	if nilNode(e) {
		return false
	}
	switch n := e.(type) {
	case *Call, *Ref, TypeExpr:
		return true
	case *String:
		return n.Text != ""
	}
	return false
}

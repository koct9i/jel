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
	if strings.HasPrefix(key, "$") || strings.HasPrefix(key, "@") {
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

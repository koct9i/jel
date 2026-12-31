package lang

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/types"
)

// Op is a stable operation identity. Built-ins retain their JSON spellings.
type Op = string

const (
	OpAdd       = "+"
	OpSub       = "-"
	OpMul       = "*"
	OpDiv       = "/"
	OpMod       = "%"
	OpEq        = "="
	OpNe        = "!="
	OpLt        = "<"
	OpLe        = "<="
	OpGt        = ">"
	OpGe        = ">="
	OpAnd       = "@and"
	OpOr        = "@or"
	OpNot       = "@not"
	OpField     = "."
	OpFilter    = "[]"
	OpProject   = ".()"
	OpAscribe   = ":"
	OpPipe      = "~>"
	OpMapEach   = "map"
	OpReduce    = "reduce"
	OpLookup    = "lookup"
	OpRequire   = "require"
	OpZipWith   = "zipWith"
	OpTypeOf    = "typeOf"
	OpDescribe  = "describe"
	OpSignature = "signature"
)

// Evaluation describes when an operation needs its operands.
type Evaluation uint8

const (
	Eager Evaluation = iota
	ShortCircuit
	Contextual
	// Annotation resolves the type operand during checking.
	Annotation
)

// Operation describes language identity and calling syntax. Arity is the
// callable arity, with -1 for a variable number of operands. Unary minus is
// a separate syntax form using the subtraction spelling. Laws belong to a
// resolved signature and are carried by its code.
type Operation struct {
	ID                Op
	Name, Source      string
	Arity, Precedence int
	Evaluation        Evaluation
	Callable, Builtin bool
}

var definitions = []Operation{
	{ID: OpAdd, Name: "Add", Source: "+", Arity: 2, Precedence: 6, Callable: true},
	{ID: OpSub, Name: "Sub", Source: "-", Arity: 2, Precedence: 6, Callable: true},
	{ID: OpMul, Name: "Mul", Source: "*", Arity: 2, Precedence: 7, Callable: true},
	{ID: OpDiv, Name: "Div", Source: "/", Arity: 2, Precedence: 7, Callable: true},
	{ID: OpMod, Name: "Mod", Source: "%", Arity: 2, Precedence: 7, Callable: true},
	{ID: OpEq, Name: "Eq", Source: "=", Arity: 2, Precedence: 5, Callable: true},
	{ID: OpNe, Name: "Ne", Source: "!=", Arity: 2, Precedence: 5, Callable: true},
	{ID: OpLt, Name: "Lt", Source: "<", Arity: 2, Precedence: 5, Callable: true},
	{ID: OpLe, Name: "Le", Source: "<=", Arity: 2, Precedence: 5, Callable: true},
	{ID: OpGt, Name: "Gt", Source: ">", Arity: 2, Precedence: 5, Callable: true},
	{ID: OpGe, Name: "Ge", Source: ">=", Arity: 2, Precedence: 5, Callable: true},
	{ID: OpAnd, Name: "And", Source: "and", Arity: 2, Precedence: 4, Evaluation: ShortCircuit},
	{ID: OpOr, Name: "Or", Source: "or", Arity: 2, Precedence: 3, Evaluation: ShortCircuit},
	{ID: OpNot, Name: "Not", Source: "not", Arity: 1},
	{ID: OpField, Name: "Field", Source: ".", Arity: 2},
	{ID: OpFilter, Name: "Filter", Source: "[]", Arity: 2, Evaluation: Contextual},
	{ID: OpProject, Name: "Project", Source: ".()", Arity: 2, Evaluation: Contextual},
	{ID: OpAscribe, Name: "Ascribe", Source: ":", Arity: 2, Precedence: 2, Evaluation: Annotation},
	{ID: OpPipe, Name: "Pipe", Source: "~>", Arity: -1, Precedence: 1},
	{ID: OpMapEach, Name: "MapEach", Source: "map", Arity: 2, Callable: true, Builtin: true},
	{ID: OpReduce, Name: "Reduce", Source: "reduce", Arity: 2, Callable: true, Builtin: true},
	{ID: OpLookup, Name: "Lookup", Source: "lookup", Arity: 2, Callable: true, Builtin: true},
	{ID: OpRequire, Name: "Require", Source: "require", Arity: 2, Callable: true, Builtin: true},
	{ID: OpZipWith, Name: "ZipWith", Source: "zipWith", Arity: 4, Callable: true, Builtin: true},
	{ID: OpTypeOf, Name: "TypeOf", Source: "typeOf", Arity: 1, Callable: true, Builtin: true},
	{ID: OpDescribe, Name: "Describe", Source: "describe", Arity: 1, Callable: true, Builtin: true},
	{ID: OpSignature, Name: "Signature", Source: "signature", Arity: 1, Callable: true, Builtin: true},
}

var byID = make(map[Op]Operation)
var byName = make(map[string]Operation)
var bySource = make(map[string]Operation)
var operatorTypes = func() map[Op]*types.OperatorType {
	out := make(map[Op]*types.OperatorType, len(definitions))
	for _, definition := range definitions {
		byID[definition.ID], byName[definition.Name], bySource[definition.Source] = definition, definition, definition
		out[definition.ID] = types.OperatorNamed(definition.ID, definition.Name)
	}
	return out
}()

// Operations returns an independent list in declaration order.
func Operations() []Operation { return slices.Clone(definitions) }

// LookupOperation returns the definition for an operation identity.
func LookupOperation(id Op) (Operation, bool) { op, ok := byID[id]; return op, ok }

// Precedence returns infix precedence for a source spelling, or zero.
func Precedence(source string) int { return bySource[source].Precedence }

// StrictOperator reports whether an identity can be a parenthesized operator.
func StrictOperator(id Op) bool { op, ok := byID[id]; return ok && op.Callable && !op.Builtin }

// OperatorType supplies a language display name while retaining opaque type
// identity. Undeclared host operations use the supplied identity as their name.
func OperatorType(id Op) *types.OperatorType {
	if typ, ok := operatorTypes[id]; ok {
		return typ
	}
	return types.OperatorOf(id)
}

// NamedOperator resolves the language identity used in an Operator type.
func NamedOperator(name string) (types.Type, error) {
	if op, ok := byName[name]; ok && op.Callable {
		return OperatorType(op.ID), nil
	}
	return types.InvalidType, fmt.Errorf("unknown operator identity %q", name)
}

// BuiltinArity describes a named built-in function such as map or reduce.
func BuiltinArity(id Op) (int, bool) {
	op, ok := byID[id]
	if !ok || !op.Builtin {
		return 0, false
	}
	return op.Arity, true
}

// Builtin supplies a predefined function value for lexical name lookup.
func Builtin(name string) (OperatorValue, bool) {
	_, ok := BuiltinArity(name)
	return OperatorValue{ID: name}, ok
}

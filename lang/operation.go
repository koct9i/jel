package lang

import (
	"fmt"
	"slices"

	"github.com/koct9i/jel/types"
)

// Op is an immutable operator descriptor shared by language and execution.
type Op = *types.OperatorType

// Built-in descriptors and their variables are shared and must remain immutable.
var (
	OpAdd       = types.NewOperator(types.OperatorDefinition{Name: "Add", Source: "+", Arity: 2, Precedence: 6, Callable: true})
	OpSub       = types.NewOperator(types.OperatorDefinition{Name: "Sub", Source: "-", Arity: 2, Precedence: 6, Callable: true})
	OpMul       = types.NewOperator(types.OperatorDefinition{Name: "Mul", Source: "*", Arity: 2, Precedence: 7, Callable: true})
	OpDiv       = types.NewOperator(types.OperatorDefinition{Name: "Div", Source: "/", Arity: 2, Precedence: 7, Callable: true})
	OpMod       = types.NewOperator(types.OperatorDefinition{Name: "Mod", Source: "%", Arity: 2, Precedence: 7, Callable: true})
	OpEq        = types.NewOperator(types.OperatorDefinition{Name: "Eq", Source: "=", Arity: 2, Precedence: 5, Callable: true})
	OpNe        = types.NewOperator(types.OperatorDefinition{Name: "Ne", Source: "!=", Arity: 2, Precedence: 5, Callable: true})
	OpLt        = types.NewOperator(types.OperatorDefinition{Name: "Lt", Source: "<", Arity: 2, Precedence: 5, Callable: true})
	OpLe        = types.NewOperator(types.OperatorDefinition{Name: "Le", Source: "<=", Arity: 2, Precedence: 5, Callable: true})
	OpGt        = types.NewOperator(types.OperatorDefinition{Name: "Gt", Source: ">", Arity: 2, Precedence: 5, Callable: true})
	OpGe        = types.NewOperator(types.OperatorDefinition{Name: "Ge", Source: ">=", Arity: 2, Precedence: 5, Callable: true})
	OpAnd       = types.NewOperator(types.OperatorDefinition{Name: "And", Source: "and", Arity: 2, Precedence: 4, Evaluation: types.ShortCircuit})
	OpOr        = types.NewOperator(types.OperatorDefinition{Name: "Or", Source: "or", Arity: 2, Precedence: 3, Evaluation: types.ShortCircuit})
	OpNot       = types.NewOperator(types.OperatorDefinition{Name: "Not", Source: "not", Arity: 1})
	OpField     = types.NewOperator(types.OperatorDefinition{Name: "Field", Source: ".", Arity: 2})
	OpFilter    = types.NewOperator(types.OperatorDefinition{Name: "Filter", Source: "[]", Arity: 2, Evaluation: types.Contextual})
	OpProject   = types.NewOperator(types.OperatorDefinition{Name: "Project", Source: ".()", Arity: 2, Evaluation: types.Contextual})
	OpAscribe   = types.NewOperator(types.OperatorDefinition{Name: "Ascribe", Source: ":", Arity: 2, Precedence: 2, Evaluation: types.Annotation})
	OpPipe      = types.NewOperator(types.OperatorDefinition{Name: "Pipe", Source: "~>", Arity: -1, Precedence: 1})
	OpIc        = types.NewOperator(types.OperatorDefinition{Name: "Ic", Source: "Ic", Arity: -1})
	OpMapEach   = types.NewOperator(types.OperatorDefinition{Name: "MapEach", Source: "map", Arity: 2, Callable: true, Builtin: true})
	OpReduce    = types.NewOperator(types.OperatorDefinition{Name: "Reduce", Source: "reduce", Arity: 2, Callable: true, Builtin: true})
	OpLookup    = types.NewOperator(types.OperatorDefinition{Name: "Lookup", Source: "lookup", Arity: 2, Callable: true, Builtin: true})
	OpRequire   = types.NewOperator(types.OperatorDefinition{Name: "Require", Source: "require", Arity: 2, Callable: true, Builtin: true})
	OpZipWith   = types.NewOperator(types.OperatorDefinition{Name: "ZipWith", Source: "zipWith", Arity: 4, Callable: true, Builtin: true})
	OpTypeOf    = types.NewOperator(types.OperatorDefinition{Name: "TypeOf", Source: "typeOf", Arity: 1, Callable: true, Builtin: true})
	OpDescribe  = types.NewOperator(types.OperatorDefinition{Name: "Describe", Source: "describe", Arity: 1, Callable: true, Builtin: true})
	OpSignature = types.NewOperator(types.OperatorDefinition{Name: "Signature", Source: "signature", Arity: 1, Callable: true, Builtin: true})
)

var definitions = []Op{
	OpAdd,
	OpSub,
	OpMul,
	OpDiv,
	OpMod,
	OpEq,
	OpNe,
	OpLt,
	OpLe,
	OpGt,
	OpGe,
	OpAnd,
	OpOr,
	OpNot,
	OpField,
	OpFilter,
	OpProject,
	OpAscribe,
	OpPipe,
	OpIc,
	OpMapEach,
	OpReduce,
	OpLookup,
	OpRequire,
	OpZipWith,
	OpTypeOf,
	OpDescribe,
	OpSignature,
}

// Every index retains the declared descriptor; no parallel type table is built.
var (
	byName    = make(map[string]Op)
	bySource  = make(map[string]Op)
	byBuiltin = make(map[string]Op)
)

func init() {
	for _, definition := range definitions {
		byName[definition.Name()] = definition
		bySource[definition.Source()] = definition
		if definition.Builtin() {
			byBuiltin[definition.Source()] = definition
		}
	}
}

// Operations returns a copy of the declaration list. Descriptors are immutable
// and shared with every language index.
func Operations() []Op { return slices.Clone(definitions) }

// LookupSource resolves the spelling used by the source parser.
func LookupSource(source string) (Op, bool) { op, ok := bySource[source]; return op, ok }

// Precedence returns infix precedence for a source spelling, or zero.
func Precedence(source string) int {
	if op := bySource[source]; op != nil {
		return op.Precedence()
	}
	return 0
}

// StrictOperator reports whether an operator uses strict operator-value syntax.
func StrictOperator(op Op) bool {
	return op != nil && op.Callable() && !op.Builtin() && op.Source() != ""
}

// NamedOperator resolves a callable operator by its name in type syntax.
func NamedOperator(name string) (types.Type, error) {
	if op := byName[name]; op != nil && op.Callable() {
		return op, nil
	}
	return types.InvalidType, fmt.Errorf("unknown operator identity %q", name)
}

// Builtin supplies a predefined function value by its lexical source name.
func Builtin(name string) (OperatorValue, bool) {
	op, ok := byBuiltin[name]
	if !ok {
		return OperatorValue{}, false
	}
	return OperatorValue{Op: op}, true
}

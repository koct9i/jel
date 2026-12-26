# Jel AST

Package `github.com/koct9i/jel/ast` implements the public syntax tree from
[Jel AST in JSON](../jel-ast.md), with concrete Go nodes shared by the source
parser and JSON reader.

```go
tree, err := ast.Parse(`users[age >= $minimum].name`)
if err != nil {
    return err
}
data, err := ast.EncodeJSON(tree)
// {".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}
```

`DecodeJSON` reads the full draft JSON syntax: literals, Arrays, Records, Maps,
references, operators, paths, projections, applications, pipelines, functions,
blocks and type expressions. It validates operand shapes and binding positions
without resolving names. Duplicate keys are errors in every object, including
quoted data. Errors contain source line/column coordinates or JSON Pointer
fragments.

`EncodeJSON` produces canonical JSON, combining paths and left-associated
pipelines, preferring named calls and escaping operator-shaped Records.
`@literal` expands into constant nodes without interpreting its contents.
Record member order is insignificant; argument, binding and Map entry order
are preserved. `Tree` also implements `json.Marshaler` and `json.Unmarshaler`.
Go's `json.Marshal` may HTML-escape operator characters; use `EncodeJSON` for
readable canonical bytes.

Numbers preserve their original decimal spelling without conversion to
floating point. Plain integers within `int64` use `Integer`; other numbers,
including negative zero, use `Number`. This syntax representation does not
choose the draft's unresolved Float/Decimal runtime semantics.

`Parse` accepts the expression syntax illustrated in the drafts. Precedence runs
from paths, filters and calls through prefix negation (`-`, `not`), multiplicative
arithmetic, additive arithmetic, comparisons, `and`, `or`, ascription and
pipelines, in that order. Strings use JSON quoting; arbitrary field labels can be written as
`$."two words"`. Line and block comments are accepted. A directly signed numeric
token such as `-1` is a literal; `-(1)` is a unary operation. Grouping parentheses
disappear from the tree.

`Format` preserves canonical syntax through parsing. `@type` values and
zero-binding `@block` nodes currently have only JSON spellings; formatting them
returns an error. Optional fields, refinements and generic declarations remain
outside the draft type grammar. Named generic type constructors remain
unresolved until compilation. Built-in constructors have checked arities.

`NewTree` validates generated syntax. `Normalize` creates a canonical tree;
`Equal` compares canonical syntax while ignoring annotations. `Children` and
`Walk` traverse expression positions, including the operands of type values.
Use `TypeChildren` and `WalkType` to inspect type syntax separately, including
annotations on declarations and ascriptions. Trees may share nodes but cannot contain cycles.
Nesting is limited to 512 syntax nodes along a branch.

## Type resolution

The [types package](../types/README.md) owns the runtime descriptors and
resolution rules. `ast.Type` aliases the `types.Type` interface. Schema maps
use `map[string]types.Type`.

`Expr.Type()` returns the expression's current runtime type. Compilation sets
types on a private copy and exposes the root's type through `Program.Type()`.
Hand-built nodes with a zero-value `Info` return nil before compilation.

`TypeExpr` extends `Expr`. Parsed type expressions have static type
`types.TypeType` even while `Resolved()` is still `types.UnresolvedType`.
Other parsed expressions start at `types.UnresolvedType`.
The same type node can appear as a value or as an annotation. For example,
`&ast.TypeName{Name: "Int"}` encodes as `{"@type":"Int"}` in a value position
and as `"Int"` in `Ascription.TypeExpr`.

`ResolveType` returns a separate tree of type nodes, each linked to its
runtime descriptor. On success, `node.Resolved().Valid()` is true for every
node in that copy. Resolution also works on a parameter or binding annotation
outside the enclosing expression.

`Tree.Compile` uses the built-in type names. `Tree.CompileWithTypes` accepts a
resolver for additional names. Both require non-nil input and external types.
Pass `types.NeverType` to leave `$` unbound, or `types.NullType` to bind it to a
Jel null. A nil map of external names means no external variables.

In this example an alias supplies the element schema for an empty Array.

```go
env, err := types.NewResolver(map[string]types.Type{
    "User": types.RecordOf(map[string]types.Type{"name": types.StringType}),
})
if err != nil {
    return err
}
tree, err := ast.Parse("([] : Array<User>).name")
if err != nil {
    return err
}
program, err := tree.CompileWithTypes(types.NeverType, nil, env)
if err != nil {
    return err
}
fmt.Println(program.Type()) // Array<String>
```

Ascription checks assignability without converting the value. A JSON
`{"@type":"User"}` expression evaluates to the descriptor bound to `User` and
has static type `Type`. Serializing the compiled program preserves the alias.

## Execution

The execution model from [Implementing the Jel AST in Go](../jel-ast-go.md) is
available through `Tree.Compile`, `Program.Type` and `Program.Eval`. It supports
Int (`int64`), String, Bool and null literals, references, Array/Record
construction, one-layer field projection, Array and Map filters and contextual
projections, `>=` for Int/String, logical operators, integer negation, type
ascriptions and type values. The original `ast.Type` alias and schema helpers
remain available. Evaluation validates declared inputs and requires every declared
external variable. See `ExampleTree_Compile` in `program_test.go`.

`Program.EvalContext` propagates cancellation to [store readers](../store/README.md).
Scalars, Arrays and Maps from `store/memory` and `store/generated` can be
supplied as inputs, external variables or Record fields. Use
`store.WrapScalar` or `store.Wrap` to adapt custom typed providers. Schema
validation leaves generators unevaluated. Each evaluated scalar reference
or field selection reads its Go value, so short-circuited operands skip reads.

Filters and projections on stored collections return in-memory
`store.Array[any]` or `store.Map[any, any]` results with the checked Jel
schema, preserving Map keys and Array order. Ordinary Go slice inputs still
produce `ast.Array`.

Other syntax can be read, generated, traversed and round-tripped, but compilation
reports an unsupported form. Map literals and calls, broader arithmetic, functions,
bindings and the broader algebra in [JEL](../jel.md) remain
future implementation work.

Compilation copies syntax before binding or checking. Programs are immutable
and support concurrent evaluation with independent frames. Callers must keep
schemas and input values immutable during use and must not edit a parsed tree
while it is being read or compiled.

Run `go test -race ./...` and `go vet ./...` from the module root. The test suite
also contains JSON and source round-trip fuzz targets.

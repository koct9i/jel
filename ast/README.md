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
unresolved syntax; built-in constructors have checked arities.

`NewTree` validates generated syntax. `Normalize` creates a canonical tree;
`Equal` compares canonical syntax while ignoring annotations. `Children` and
`Walk` traverse expression positions, and `TypeChildren` and `WalkType` traverse
the separate type grammar. Trees may share nodes but cannot contain cycles.
Nesting is limited to 512 syntax nodes along a branch.

The execution model from [Implementing the Jel AST in Go](../jel-ast-go.md) is
available through `Tree.Compile`, `Program.Type` and `Program.Eval`. It supports
Int (`int64`), String, Bool and null literals, references, Array/Record
construction, one-layer field projection, Array filters and contextual
projections, `>=` for Int/String, logical operators and integer negation.
`IntType`, `StringType`, `BoolType`, `NullType`, `ArrayOf` and `RecordOf` supply
host schemas. Evaluation validates declared inputs and requires every declared
external variable. See `ExampleTree_Compile` in `program_test.go`.

Other syntax can be read, generated, traversed and round-tripped, but compilation
reports an unsupported form. Map execution, broader arithmetic, functions,
bindings, type resolution and the broader algebra in [JEL](../jel.md) remain
future implementation work.

Compilation copies syntax before binding or checking. Programs are immutable
and support concurrent evaluation with independent frames. Callers must keep
schemas and input values immutable during use and must not edit a parsed tree
while it is being read or compiled.

Run `go test -race ./...` and `go vet ./...` from the module root. The test suite
also contains JSON and source round-trip fuzz targets.

# Jel expressions

Package `github.com/koct9i/jel/expr` implements the public syntax tree from
[Jel AST in JSON](../jel-ast.md), with concrete Go nodes shared by the source
parser and JSON reader.

```go
tree, err := expr.Parse(`users[age >= $minimum].name`)
if err != nil {
    return err
}
data, err := expr.EncodeJSON(tree)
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

The parser preserves each number's original spelling. Compilation treats
plain signed 64-bit integers as Int and rejects larger integer literals.
A decimal point, an exponent or the spelling `-0` selects Float. The
compiler rounds these literals to the nearest `float64` (ties to even)
and reports overflow. Serialized syntax retains the original spelling.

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
resolution rules. `expr.Type` aliases the `types.Type` interface. Schema maps
use `map[string]types.Type`.

`Expr.Type()` returns the expression's current runtime type. Compilation sets
types on a private copy and exposes the root's type through `Program.Type()`.
Hand-built nodes with a zero-value `Info` return nil before compilation.

`TypeExpr` extends `Expr`. Parsed type expressions have static type
`types.TypeType` even while `Resolved()` is still `types.UnresolvedType`.
Other parsed expressions start at `types.UnresolvedType`.
The same type node can appear as a value or as an annotation. For example,
`&expr.TypeName{Name: "Int"}` encodes as `{"@type":"Int"}` in a value position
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
tree, err := expr.Parse("([] : Array<User>).name")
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
Int (`int64`), Float (`float64`), String, Bool and null literals, references, Array/Record
construction, one-layer field projection, Array and Map filters and contextual
projections, scalar, Array and Map operators, type ascriptions and type values.
The original `expr.Type` alias and schema helpers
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
produce `expr.Array`.

### Operators

During checking, the compiler resolves each operator through the
[exec package](../exec/README.md) using the checked operand types.
The [planner](../jel-expression-planning.md) simplifies the checked tree,
chooses kernels and emits a fresh executable tree using the same `Expr` types.
Evaluation supplies values and callbacks to the chosen kernels. Source
locations, lexical scopes and the current item binding stay in `expr`.

Use `expr.Compiler{Types: resolver, Operations: registry, Provider: provider}`
and call `compiler.Compile(tree, input, names)` to customize resolution
and planning. Each field is optional. After emission the compiler offers selected
calls to the configured providers once per shared kernel. Every evaluation
shares one fresh `exec.Run` across the expression and reads its own inputs.

| Operands | Operators |
| --- | --- |
| Int or Float | `+`, `-`, `*`, `/`, `%`, unary `-` |
| Duration and Int | `*` in either order, `Duration / Int` |
| Int, Float or String | `<`, `<=`, `>`, `>=` |
| Int, Float, String, Bool or Null | `=`, `!=` |
| Bool | `not`, short-circuiting `and` and `or` |

Numeric operators accept matching types and mixed Int and Float pairs.
Two Int operands use checked 64-bit arithmetic with division truncated toward
zero. When either operand is Float, arithmetic converts any Int operand to
`float64` and returns Float. This conversion can round large integers.
Remainder follows the dividend's sign. Division or remainder by zero and
non-finite arithmetic results return errors.

Comparisons preserve the full precision of the Int operand. For example,
`9007199254740993 > 9007199254740992.0` is true. Comparisons with a host
NaN are false except for `!=`. Numeric promotion applies to operators only.
Type ascriptions still require assignability.

Arithmetic, comparisons and unary operators apply to one layer of an Array.
A scalar on either side applies to every element. Two Arrays must have equal
lengths and pair by position. Comparisons produce one Bool per position.
`and` and `or` take scalar operands, including inside filters and projections.
Use a projection to operate on nested Arrays.

Binary arithmetic and comparisons also apply to one layer of a stored Map.
For example, `$latency * 3` preserves the type `Map<Host, Duration>`,
including when the Map is empty. Duration scaling checks for overflow
and division truncates to whole nanoseconds. Two Maps must have equal key
schemas and exactly the same keys. Local execution materializes the result
as a typed in-memory Map. Comparisons produce a Bool per key.

```jel
7 / 2.0                          // 3.5
[1, 2, 3] * 0.5                  // [0.5, 1, 1.5]
10 - [1, 2, 3] * [3, 4, 5]       // [7, 2, -5]
[1, 2, 3, 4][$ % 2 = 0].($ * $)  // [4, 16]
["a", "z"] < "m"                 // [true, false]
[[1, 2], [3]].($ * 2)            // [[2, 4], [6]]
```

Try an expression from the module root with
`go run . '[1, 2, 3, 4][$ % 2 = 0].($ * $)'`.

### Inspecting and customizing a plan

`program.Root()` returns an inspection copy. On each node, `Original()` links
to caller-owned syntax, `Kernel()` returns a copy of the selected operation
when present, and `Metrics()` estimates the whole subtree. The input tree
stays unannotated. Program JSON preserves the original syntax even after
simplification or fusion.

```go
tree, err := expr.Parse("$map($map($, (*)(_, 2)), (+)(_, 1))")
if err != nil {
    return err
}
compiler := expr.Compiler{
    Planning: expr.PlanningSnapshot{
        Inputs: map[string]expr.Stats{
            "": {Items: expr.Estimate{Value: 1024, Source: expr.Observed}},
        },
    },
    Trace: func(d expr.Decision) {
        fmt.Println(d.Origin, d.Form, d.Selected, d.Reason)
    },
}
p, err := compiler.Compile(tree, types.ArrayOf(types.FloatType), nil)
if err != nil {
    return err
}
fmt.Println(p.Root().Kernel().Form, p.Cost().AllocBytes.Value) // ScaleShift 8192
```

The planner first folds literal short circuits such as `false and ...`.
It then compares equivalent kernels and larger matches at every checked
operation. A fused `Call` evaluates the remaining inputs once in argument
order. For `ScaleShift` these are the source and both right partials.
The built-in Float multiplication checks its result before adding the Int
offset. If a capture needs a stored scalar read, a representation check
selects the original two maps before evaluation. Checked Int arithmetic
keeps separate maps because the addition could fail first. The other
built-in fusion, `array.compare`, combines a pure left broadcast and a
total comparison against a literal.

Add physical rules with `Compiler.Rewrites`. A rule's `Pattern` can constrain
the resolved operator, baseline form, callable type, result type and nested
arguments. Type patterns share one set of `exec` bindings per match. Nested
patterns with omitted `Args` retain that subtree as an input. A non-nil
argument list covers an eager operation. `When` checks additional conditions.
Only a winning rewrite calls `Build`. Its implementation must preserve the
checked result, read order and errors. Lazy control flow, bindings and
item scopes stay separate. The planner can optimize their children.

`Compiler.Estimate` receives the checked occurrence, candidate form, estimated
invocations, result statistics and local cost. Return an adjusted local cost
without charging its inputs. The planner adds the chosen input costs once.
When both timings are available it minimizes `RunNS + SetupNS / ExpectedRuns`
with a default of one run. With no timing model it compares traversals,
allocations and relative work in that order. Ties keep the incumbent in
registration order. `Trace` reports each comparison, including candidates
that a larger match may later cover. Estimated bytes describe logical
collection payload. Unknown counts and exact empty results remain distinct.

This implementation uses native storage layouts and one environment per
resolved occurrence. Statistics never establish rewrite safety. The
[planning tests](planning_test.go) include an example time model and a
benchmark for combined and separate maps.

### Operator values and calls

Parenthesized strict binary operators are values. The AST keeps `(+)`,
`1 + 2` and `(+)(1, 2)` distinct. JSON uses `{"@operator":"+"}` for
the reference and `{"@blank":null}` for a complete argument slot. Use
`$._` for a field named `_`. Logical forms retain short-circuit behavior.

```jel
$add := (+);
$double := (*)(_, 2);
{
  mixed: $add(2, 3.5),
  total: $reduce([1, 2, 3], $add),
  scaled: $map([1.5, 3.5], $double)
}
```

Blocks allow sequential bindings at the top level, inside parentheses
and in function bodies. Names resolve lexically, including the built-ins.
An operator retains its identity across aliases. Each use can select a
different signature. An ascription such as
`(+) : Function<(Int, Int), Int>` restricts the callable to one signature.
Ordinary functions capture their lexical environment. Unannotated
parameters need a call or callback context that determines one signature.
For example, `$reduce([1, 2, 3], function($x, $y) { $x + $y })` infers Int
for both parameters.

A call with blanks evaluates the target and captures once. The next call
fills the blanks left to right. `$map` and `$reduce` bind the callback before
reading the Array. Reduction starts with the first value, proceeds left
to right and reports an error for an empty Array. An empty Array can
carry an element type through ascription, as in
`$map([] : Array<Float>, (*)(_, 2))`.

A supplied Map is callable by key and returns an Option, like
`$lookup($prices, $sku)`. Use `$zipWith($a, $b, "exact", (+))` for
a callback over aligned Map entries. Only exact alignment is supported.

`$typeOf` returns a runtime descriptor. `$signature` requires a selected
signature when a family is overloaded. `$describe` reports overloads,
rules, partial slots and selected properties. Unknown properties appear
as null. The CLI prints type descriptors as strings. The compiler's
`CallProvider` field configures [general call planning](../exec/README.md#first-class-calls).

Map literals, pipelines, Decimal arithmetic and the broader algebra in
[JEL](../jel.md) remain future implementation work.

Compilation copies syntax before binding or checking. Programs are immutable
and support concurrent evaluation with independent frames. Callers must keep
schemas and input values immutable during use and must not edit a parsed tree
while it is being read or compiled.

Run `go test -race ./...` and `go vet ./...` from the module root. The test suite
also contains JSON and source round-trip fuzz targets.

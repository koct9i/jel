# Jel expressions

Package `github.com/koct9i/jel/expr` implements the
[public JSON syntax tree](../jel.md#17-public-syntax-tree-in-json), with concrete
Go nodes shared by source, checked and lowered executable expressions.
Every node also implements the shared `lang.Expr` interface.

`expr.Expr` embeds the shared `lang.Expr` interface, which exposes `Origin()`,
`Type()`, subtree `Metrics()` and `Code()` inspection. Its additional
methods expose original syntax and annotation setters for other layers. Concrete
nodes keep the same representation when viewed through either interface.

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

`{"@builtin":"name"}` is an explicit builtin reference. It uses `Ref` with
`Builtin: true` and retains its binding under lexical shadowing. Named-call
compaction preserves this distinction. The compiler uses these references
when expanding intrinsic selections into ordinary lookup and call nodes.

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

`Format` preserves canonical syntax through parsing. `@type` values,
`@builtin` references, contextual parameters, `@guard` and zero-binding
`@block` nodes have only JSON spellings; formatting them
returns an error. Optional fields, refinements and generic declarations remain
outside the draft type grammar. Named generic type constructors remain
unresolved until compilation. Built-in constructors have checked arities.

`NewTree` validates generated syntax. `Normalize` creates a canonical tree;
`Equal` compares canonical syntax while ignoring annotations. `Children` and
`Walk` traverse expression positions, including the operands of type values.
Use `TypeChildren` and `WalkType` to inspect type syntax separately, including
annotations on declarations and ascriptions. Trees may share nodes but cannot contain cycles.
Nesting is limited to 512 syntax nodes along a branch.

## Structural methods and annotations

`expr` depends on `lang` and `types`. It owns syntax and structural annotations.
Compilation, lexical symbols, type resolution, rewrite rules, provider preparation
and runnable programs belong to [plan](../plan/README.md). There is no dependency
from `expr` to `plan` or the concrete execution engine.

`Clone` copies a complete tree, including declaration and ascription type syntax.
`Rebuild` copies one node with replacement operands in `Children` order. Both
retain immutable code metadata and `Original` links without following those links.

`SetOrigin`, `SetType`, `SetOriginal`, `SetCode` and `SetMetrics` update annotations
on a tree owned by the caller. `TypeExpr.SetResolved` records the runtime descriptor
denoted by type syntax. `Code()` returns an inspection copy. Treat descriptors and
supplied code as immutable. Hand-built nodes with zero-value `Info` have no type
annotation. Parsed expressions start with `types.UnresolvedType`, while parsed
type expressions have static type `types.TypeType`.

```go
tree, err := expr.Parse("1 + 2")
if err != nil {
    return err
}
program, err := plan.Compile(tree, types.NeverType, nil, exec.Registry{})
```

See the [compiler and execution guide](../plan/README.md#type-resolution) for type
resolution, evaluation, custom providers and rewrite rules.

## Executable syntax

Lowering uses ordinary `Call` nodes for intrinsic lookups, pure kernel
construction and invocation. A `Parameter` with `Context: true` also binds `$`;
its JSON declaration includes `"context": true`. At most one function parameter
can bind the context. Block declarations cannot bind it.

`Guard` encodes as `{"@guard":{"checks":[refs...],"then":expr,"else":expr}}`.
The checks inspect raw references for native Int values or partials with one
native Int capture. They never fetch stored scalars. Exactly one branch runs.
`Children`, `Walk`, `Rebuild` and `Clone` include checks and both branches.

In type syntax, `Partial<Target, _, Captured, ...>` describes the target and
ordered argument slots. `_` is valid only as a partial slot. Program JSON
contains resolved parameter types and named kernel applications, allowing the
same node vocabulary to represent source and executable programs.

Operator-bearing nodes (`Unary`, `Binary`, `Logical` and `OperatorRef`) retain
`lang.Op` descriptor pointers. Text readers resolve source spellings through
the language index. The JSON codec maps syntax tags to the declared pointers,
including its reserved logical tags. Writers preserve the public syntax
without serializing runtime descriptors. Cloning retains these
immutable pointers.

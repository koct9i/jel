# Jel expressions

Package `github.com/koct9i/jel/expr` implements the
[public JSON syntax tree](../jel.md#17-public-syntax-tree-in-json), with concrete
Go nodes shared by source, checked and lowered executable expressions.
Selected implementations are represented by that same syntax, with no separate
code annotation.
Every node also implements the shared `lang.Expr` interface.

`expr.Expr` embeds the shared `lang.Expr` interface, which exposes `Origin()`,
`Type()` and subtree `Metrics()`. Its additional
methods expose original syntax and annotation setters for other layers. Concrete
nodes keep the same representation when viewed through either interface.

```go
tree, err := expr.Parse(`.users[.age >= $minimum].name`)
if err != nil {
    return err
}
data, err := expr.EncodeJSON(tree)
// {".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}
```

`DecodeJSON` reads the full draft JSON syntax: literals, Lists, Records, Maps,
references, operators, paths, projections, applications, pipelines, Tuples, functions,
blocks and type expressions. It validates operand shapes and binding positions
without resolving names. Duplicate keys are errors in every object, including
quoted data. Errors contain source line/column coordinates or JSON Pointer
fragments.

`EncodeJSON` produces canonical JSON, combining paths and left-associated
pipelines, preferring named calls and escaping operator-shaped Records.
`literal` expands into constant nodes without interpreting its contents.
Record member order is insignificant; argument, binding and Map entry order
are preserved. `Tree` also implements `json.Marshaler` and `json.Unmarshaler`.
Go's `json.Marshal` may HTML-escape operator characters; use `EncodeJSON` for
readable canonical bytes.

Bare names are builtin references. `map` and `int` use `Ref` with
`Builtin: true`, encoded as `"map"` or `"int"`.
JSON Str literals use `{"str":"value"}`; the language's text type is
named `str`. Path labels, declaration names and other metadata remain plain
strings. Source literals keep their ordinary quoted spelling, such as `"value"`.
JSON form names are fixed bare keys, including `type`, `func`, `map` and
`record`. Single-field Records using a reserved key are escaped with `record`.
`$name` remains lexical; `.name` reads the current input or collection item.
These bindings remain distinct under lexical
shadowing and JSON loading.
Builtin constants `true`, `false`, `null` and `none` use the same resolution
path and retain compact literal JSON encodings.

The parser preserves each number's original spelling. Compilation treats
plain signed 64-bit integers as Int and rejects larger integer literals.
A decimal point, an exponent or the spelling `-0` selects Float. The
compiler rounds these literals to the nearest `float64` (ties to even)
and reports overflow. Serialized syntax retains the original spelling.

`Parse` accepts the expression syntax illustrated in the drafts. Precedence runs
from paths, filters and calls through prefix negation (`-`, `not`), multiplicative
arithmetic, additive arithmetic, comparisons, `and`, `or`, ascription and
pipelines, in that order. Strings use JSON quoting; arbitrary field labels can be written as
`."two words"`. A leading dot starts a context field; a dot
after an expression continues that expression's path. Line and block comments
are accepted. A directly signed numeric
token such as `-1` is a literal; `-(1)` is a unary operation. Grouping parentheses
disappear from the tree.

Maps use `map {key: value}`, with expression keys. Parenthesize a type-ascribed
key, as in `map {($key : int): $value}`. Values retain ordinary expression syntax.
Map, List and Tuple literals accept optional trailing commas, including before
a closing delimiter on a new line. Formatting omits optional trailing commas
and retains the required comma in a singleton Tuple such as `(value,)`.

`Format` preserves canonical syntax through parsing and uses `.name` for current
context fields. Contextual parameters, `guard` and zero-binding
`block` nodes have only JSON spellings; formatting them
returns an error. Optional fields, refinements and generic declarations remain
outside the draft type grammar. Named generic type constructors remain
unresolved until compilation. Built-in constructors have checked arities.

`type<T>` is a first-class type value, encoded as `{"type":...}`. A known
type value is callable with one value argument: `int(value)` and
`list<int>(value)` are checked casts, equivalent to `value ~> int` and
`value ~> list<int>`. Named types are ordinary builtin values, regardless of
capitalization; parameterized descriptors such as `list<int>` are also values.
Calling the meta-type performs reflection: `type(3)` yields `int`, while
`type(int)` and `type(type)` yield `type`. Explicit literals use `type<T>`;
for example, `type<{a: int}>` is a record descriptor, whereas `type({a: int})`
reflects a record containing a type value. A pipeline target `x ~> type`
remains a checked cast; `x ~> type()` performs reflection.
`type<T>` remains available for structural descriptors and names that conflict
with grammar keywords. Lexical aliases work too: `$T := int; $T(value)`.
The singleton types use `null` and `none` in type syntax. Their descriptors
are `type<null>` and `type<none>` in expressions; the bare names remain values.
Use `.int(value)` or `.type(value)` to call current context fields. Type calls
require a compile-time type value and do not accept blank arguments.
`opt<T>()` is the zero-argument exception: it constructs absence. Bare `opt`
is an inferred constructor; `opt(value)` chooses the checked payload type.
An Opt value uses the same Call node: `x()` unwraps or errors on absence, while
`x(default)` supplies a lazy fallback. Compilation lowers the fallback to an
explicit guard whose unused branch stays unevaluated, including after JSON loading.

`NewTree` validates generated syntax. `Normalize` creates a canonical tree;
`Equal` compares canonical syntax while ignoring annotations. `Children` and
`Walk` traverse expression positions, including the operands of type values.
Use `TypeChildren` and `WalkType` to inspect type syntax separately, including
annotations on declarations and ascriptions. Trees may share nodes but cannot contain cycles.
Nesting is limited to 512 syntax nodes along a branch.

## Structural methods and annotations

`expr` depends on `lang` and `types`. It owns syntax and structural annotations.
Compilation, type resolution and rewrite rules belong to [plan](../plan/README.md).
Preparation, runtime lexical bindings and runnable programs belong to
[exec](../exec/README.md). Runtime descriptors and host value containers belong
to `types`. There is no dependency from `expr` to these higher layers or the
concrete intrinsic registry.

`Clone` copies a complete tree, including declaration and ascription type syntax.
`Rebuild` copies one node with replacement operands in `Children` order. Both
retain immutable type descriptors and `Original` links without following those links.

`SetOrigin`, `SetType`, `SetOriginal` and `SetMetrics` update annotations
on a tree owned by the caller. `TypeExpr.SetResolved` records the runtime descriptor
denoted by type syntax. Treat runtime descriptors as immutable. Hand-built nodes with zero-value `Info` have no type
annotation. Parsed expressions start with `types.UnresolvedType`, while parsed
type expressions have static type `types.TypeType`.

```go
tree, err := expr.Parse("1 + 2")
if err != nil {
    return err
}
program, err := plan.Compile(tree, nil, nil, code.Registry{})
```

See the [compiler and execution guide](../plan/README.md#type-resolution) for type
resolution, evaluation, custom providers and rewrite rules.

## Executable syntax

`Call{Callee: ..., Args: ...}` represents the generic `()` operator, declared
as `lang.OpCall`. A Str callee selects a named intrinsic, a Type callee
performs a checked cast (or reflection for `type`), and a function, operator or
Map or Opt callee uses its application contract. For example, `"Add"(1, 2)` has JSON
`{"()":[{"str":"Add"},1,2]}`. All forms use the same node and operand order.

An intrinsic name must be a nonempty compile-time Str. A leading type
expression in its arguments selects the result, as in
`"Add"(type<int>, 1, 2)` or `{"()":[{"str":"Add"},{"type":"int"},1,2]}`.
The selector is used only for matching; the remaining arguments are evaluated
and passed once from left to right. Static argument types and the optional
result type match the registry signature exactly. Include the result selector
before a type-valued first kernel argument. Type arguments to other callees
remain ordinary arguments. Blanks are invalid in named intrinsic calls.
`Call.Intrinsic()` separates literal names, selectors and kernel arguments;
`Children` visits the callee followed by all arguments, including selectors.

Lowering uses Str callees for named intrinsic applications and pure kernel
construction. Generated calls retain their result selectors, so complete
signatures survive JSON loading. Calls through lexical functions, returned
kernel functions and explicit registry lookups use the same `Call` node.
A `Parameter` with `Context: true` also binds `$`;
its JSON declaration includes `"context": true`. At most one function parameter
can bind the context. Block declarations cannot bind it.

`Guard` encodes as
`{"guard":{"predicate":"name","checks":[refs...],"then":expr,"else":expr}}`.
The mandatory predicate names an intrinsic whose parameters match the checked
references and whose result is Bool. Execution passes the raw binding values to
that predicate and evaluates exactly one branch. The builtin predicate
`jel.guard.nativeInt.v1` recognizes native Int values and partials with one
native Int capture, without fetching stored scalars. Other backends can register
their own predicates. `Children`, `Walk`, `Rebuild` and `Clone` include checks
and both branches.

In type syntax, `partial<Target, _, Captured, ...>` describes the target and
ordered argument slots. `_` is valid only as a partial slot. Program JSON
contains resolved parameter types and named kernel applications, allowing the
same node vocabulary to represent source and executable programs.

Operator-bearing nodes (`Unary`, `Binary`, `Logical` and `OperatorRef`) retain
`lang.Op` descriptor pointers. Text readers resolve source spellings through
the language index. The JSON codec maps syntax tags to the declared pointers,
including its reserved logical tags. Writers preserve the public syntax
without serializing runtime descriptors. Cloning retains these
immutable pointers.

`DescribeType(t, resolver, origin)` constructs portable type-value syntax for
compiler and backend expression generation. Nominal and operator declarations
use names from the same resolver environment used when loading the expression.


## Tuples and typed pipelines

`TupleExpr{Items: ...}` is a fixed positional product, distinct from a List.
`(1, "a")` encodes as `{"tuple":[1,{"str":"a"}]}`. A singleton uses `(1,)`; `()` is
an empty Tuple and supplies an empty intrinsic argument list. Tuple construction evaluates
items once in order.

`Pipeline.Stages` contains expression operands: ordinary calls, nonempty
intrinsic names, type values or references to compile-time values. Calls receive the preceding value as
their first argument. A Str target spreads a Tuple's elements into the
named intrinsic's arguments. A type target performs a checked cast or supplies
an expected type for inference:

```jel
(1, 2) ~> "Add" ~> int
func($x) { $x } ~> func<int, int>
```

```json
{"~>":[{"tuple":[1,2]},{"str":"Add"},{"type":"int"}]}
```

A type immediately following an intrinsic target participates in result
overload matching before ambiguity is reported. When the result is already
determined, the compiler checks whether it admits the cast instead. Pipeline
type targets can omit the `type<...>` wrapper. Pipelines retain their source structure
through the codec; checking expands them into the executable expression core.

Pipeline targets may reference lexical constants containing a Str or Type.
Targets whose values depend on runtime inputs cannot select an intrinsic or
supply a static cast type.

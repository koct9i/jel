# Jel expression planning

`github.com/koct9i/jel/plan` matches checked expression trees, estimates the
cost of equivalent implementations and emits serializable executable expressions.
Its generic planner uses runtime types and [language contracts](../lang/README.md).
`Compiler` additionally uses [expr](../expr/README.md) for Jel syntax, lexical
binding and checking. It accepts the intrinsic registry through shared contracts.
Its convenience execution API delegates preparation and evaluation to
[exec](../exec/README.md).

`Planner[E]` accepts expressions through the `Expression` constraint, which
embeds `lang.Expr` and requires comparability for occurrence identity. A
`Tree[E]` adapter supplies the language-specific structure and construction
rules.

The shared `lang.Expr` methods expose origin, runtime type and total subtree
metrics. `Node.Metrics` supplies local cost. `Node.Implementation` retains the
checked expression candidate and its local facts for the planning session.

| Adapter method | Responsibility |
| --- | --- |
| `Describe` | Expose children, baseline expression candidates, eager arguments, scope identities and known statistics |
| `Simplify` | Apply proven reductions to an occurrence with simplified children |
| `Rebuild` | Copy an occurrence with planned children, an implementation candidate and cumulative metrics |
| `Replace` | Construct a fused application from its remaining inputs |

`Planner.Implementations` accepts a `lang.Implementations`. It supplies equivalent
implementations and fusion capabilities independently of signature resolution.

The planner owns traversal, type and expression matching, local choice
comparison and emission. The adapter owns lexical symbols, short-circuit
semantics, item scopes and source references. `Node.Flow` describes expected
child invocation counts. Binding keys identify lexical declarations, and
`ResultChild` forwards a selected child's statistics. Each session copies
its initial bindings and discards its caches after emission.

A `Rule[E]` describes a connected expression pattern, local structural
metrics, an optional legality test and an expression selector. Repeated
type variables share one set of bindings within a match. Nested patterns
with omitted arguments retain the whole subtree as an input. A larger
match can cover operations that already have cheaper implementations of
their own. Its cost includes only the uncovered inputs. `Select` runs for a
winning rule and returns a `lang.Implementation` containing its expression. Optional `Emit` constructs a custom replacement.

`Snapshot`, `Stats` and `Estimate` describe expected input sizes, provenance
and anticipated program reuse. An unknown count differs from exact zero.
`Cost` keeps calls, element operations, memory traffic, allocations and
preparation time separate. A host model can adjust each candidate's local
cost through `Planner.Estimate`. The planner adds input costs once and
compares amortized time when available. Structural metrics provide the
fallback policy through `plan.CompareMetrics`. Ties retain the incumbent in registration order.

`Planner.Trace` receives each comparison and its reason. A comparison may
later be covered by a larger match. Only the final choices are emitted.
Provider preparation follows selection and visits executable expressions,
including unary, contextual, field and logical operations.

`Compiler` applies this machinery to `expr.Expr`. Configure it with
`[]plan.Rule[expr.Expr]`, `plan.Candidate[expr.Expr]`, `plan.Snapshot`, `plan.Cost`
and `plan.Decision`. `Compile(tree, input, names, registry)` is the convenience
entry point. `CompileWithTypes` also accepts a host type resolver.

`Implementation.ElementOps` and `Rule.ElementOps` describe operations per visited element.
Zero uses the default of one. Cost estimation uses this metadata independently
of implementation names.

The general design, including future layouts and environments, is in
[implementation design](../impl.md#7-expression-planning-and-optimization).

## Type resolution

The [types package](../types/README.md) owns the runtime descriptors and
resolution rules. Use its descriptors directly; schema maps use
`map[string]types.Type`.

`Expr.Type()` returns the expression's current runtime type. Compilation sets
types on a private copy and exposes the root's type through `Program.Type()`.
Hand-built nodes with a zero-value `Info` return nil before compilation.

`TypeExpr` extends `Expr`. Parsed type expressions have static type
`types.TypeType` even while `Resolved()` is still `types.UnresolvedType`.
Other parsed expressions start at `types.UnresolvedType`.
The same type node can appear as a value or as an annotation. For example,
`&expr.TypeName{Name: "int"}` encodes as `{"type":"int"}` in a value position
and as `"int"` in `Ascription.TypeExpr`.

`plan.ResolveType` returns a separate tree of type nodes, each linked to its
runtime descriptor. On success, `node.Resolved().Valid()` is true for every
node in that copy. Resolution also works on a parameter or binding annotation
outside the enclosing expression.

`plan.Compile` uses the built-in type names. `plan.CompileWithTypes` accepts a
resolver for additional names. Both take an operation registry and require
non-nil external types. A nil input schema leaves `$` unbound.
Supply `code.Registry{}` for the built-in operations.
Pass nil to leave `$` unbound, or `types.NullType` to bind it to a
Jel null. A nil map of external names means no external variables.

In this example an alias supplies the element schema for an empty List.

```go
env, err := types.NewResolver(map[string]types.Type{
    "User": types.RecordOf(map[string]types.Type{"name": types.StrType}),
})
if err != nil {
    return err
}
tree, err := expr.Parse("([] : list<User>).name")
if err != nil {
    return err
}
program, err := plan.CompileWithTypes(tree, nil, nil, env, code.Registry{})
if err != nil {
    return err
}
fmt.Println(program.Type()) // list<str>
```

Ascription checks assignability without converting the value. A JSON
`{"type":"User"}` expression evaluates to the descriptor bound to `User` and
has static type `type`. Serializing the compiled program preserves the alias.

## Execution

The [compilation and evaluation model](../impl.md#4-expressions-and-compilation)
is available through `plan.Compile`, `Program.Type` and `Program.Eval`. It supports
Int (`int64`), Float (`float64`), Str, Bool, null and None values,
references, List/Tuple/Record/Map construction, one-layer field projection,
List and Map filters and contextual projections, scalar and collection operators,
type ascriptions and type values. Evaluation validates declared inputs and
requires every declared external variable. See `ExampleCompile` in
`program_test.go`.

`Compiler.Plan(tree, input, names)` resolves, checks, optimizes and lowers source
into a `Plan`. It never invokes kernel constructors or providers. A plan owns its
executable expression, schemas, finite intrinsic snapshot and planning diagnostics.
`Plan.Prepare(provider)` delegates to `exec.Prepare` and returns a runnable
`Program`. `Compiler.Compile` composes these stages using `Compiler.Provider`.
The `Program` wrapper adds `Cost()` and `SourceJSON()` to `exec.Program`;
lexical frames, constructor evaluation and expression execution belong to `exec`.

`Compiler.Load` validates an already executable expression and binds its concrete
intrinsic contracts without rerunning rewrite selection or constructors. Call
`Prepare` separately to obtain a runnable program. `Plan.Environment()` also
allows preparing `Plan.Root()` directly through `exec`.

`Program.EvalContext` propagates cancellation to [store readers](../store/README.md).
Scalars, Lists and Maps from `store/memory` and `store/generated` can be
supplied as inputs, external variables or Record fields. Use
`store.WrapScalar` or `store.Wrap` to adapt custom typed providers. Schema
validation leaves generators unevaluated. Each evaluated scalar reference
or field selection reads its Go value, so short-circuited operands skip reads.

Filters and projections on stored collections return in-memory
`store.List[any]` or `store.Map[any, any]` results with the checked Jel
schema, preserving Map keys and List order. Ordinary Go slice inputs still
produce `types.List`.

### Operators

During checking, the compiler resolves each operator through a
[language registry](../lang/README.md) using the checked operand types.
`plan.Compiler` uses `expr` structures, `lang` contracts and the generic planner.
Checking consumes `lang.Resolver`, and planning consumes `lang.Implementations`.
The caller supplies the concrete execution engine.
The [planner](../impl.md#7-expression-planning-and-optimization) simplifies the checked tree,
chooses code and emits a fresh executable tree using the same `Expr` types.
Evaluation supplies values and callbacks to the chosen code. Source
locations are retained on expressions. Compiler symbols stay private to `plan`;
`exec` derives its own lexical bindings and invocation frames. Callable views
and capture guards become explicit expressions.

Use `plan.Compiler{Types: resolver, Operations: registry, Provider: provider}`
and call `compiler.Compile(tree, input, names)` to customize resolution
and planning. `Operations` is required. The other fields are optional. After emission the compiler offers selected
calls to the configured provider during preparation, once per shared selected
implementation expression. Every evaluation shares one fresh `lang.Run` across
the expression and reads its own inputs.

| Operands | Operators |
| --- | --- |
| Int or Float | `+`, `-`, `*`, `/`, `%`, unary `-` |
| Duration and Int | `*` in either order, `duration / int` |
| Int, Float or Str | `<`, `<=`, `>`, `>=` |
| Int, Float, Str, Bool, Null, None or Type | `==`, `!=` |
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

Arithmetic, comparisons and unary operators apply to one layer of a List.
A scalar on either side applies to every element. Two Lists must have equal
lengths and pair by position. Comparisons produce one Bool per position.
`and` and `or` take scalar operands, including inside filters and projections.
Use a projection to operate on nested Lists.

Binary arithmetic and comparisons also apply to one layer of a stored Map.
For example, `$latency * 3` preserves the type `map<Host, duration>`,
including when the Map is empty. Duration scaling checks for overflow
and division truncates to whole nanoseconds. Two Maps must have equal key
schemas and exactly the same keys. Local execution materializes the result
as a typed in-memory Map. Comparisons produce a Bool per key.

```jel
7 / 2.0                          // 3.5
[1, 2, 3] * 0.5                  // [0.5, 1, 1.5]
10 - [1, 2, 3] * [3, 4, 5]       // [7, 2, -5]
[1, 2, 3, 4][$ % 2 == 0].($ * $) // [4, 16]
["a", "z"] < "m"                 // [true, false]
[[1, 2], [3]].($ * 2)            // [[2, 4], [6]]
```

Try an expression from the module root with
`go run . '[1, 2, 3, 4][$ % 2 == 0].($ * $)'`.

### Executable expressions

Compilation checks and optimizes source operations, then lowers them to named
intrinsic applications. All applications use `expr.Call` and `lang.OpCall` (`()`):
`"Add"(1, 2)` serializes as `{"()":[{"str":"Add"},1,2]}`. Its tail argument types
select a registry entry at compilation; evaluation passes only those arguments
to the prepared function, once in order. No runtime overload search occurs.
Native overloads have names such as `Add`.
Constructors describe parameterized implementations with explicit child kernel
functions and immutable parameters. The name and complete function signature
identify each entry; constructors bind the requested implementation without
cost selection. An optional second operand supplies the result type:
`{"()":[{"str":"Add"},{"type":"int"},1,2]}`. This selector completes the signature
without becoming a kernel argument. Generated calls retain it explicitly,
including for parameterized constructors. Type callees perform checked casts
(or reflection for `type`); callees that are callable values invoke constructor results,
lexical functions, operators, Maps and Opts. `intr` still exposes function values
through explicit name/signature lookups.

A kernel function takes the current callable first, followed by the operation's
arguments. Non-callable forms, such as field selection and unary minus, use
null in the callable position. Callable views use `jel.bind.v1`. Deferred
logical operands become zero-parameter functions; filter and projection bodies
become functions with one contextual parameter. Inferred function parameter
types are retained explicitly, so loading does not need source inference.

`expr.Guard` names a predicate intrinsic, raw binding checks and both execution
branches. The executor invokes that predicate with the raw bindings. The native
Int capture predicate is implemented under `code/value` and never fetches a
stored scalar.
Preparation visits both branches and binds providers once per shared selected
kernel. Constructor inputs describe code; invocation inputs remain fresh on
every evaluation. Selected kernels, signatures and children are visible in
the expression tree; programs retain no native binding annotations.

```go
wire, err := json.Marshal(program)
if err != nil {
    return err
}
tree, err := expr.DecodeJSON(wire)
if err != nil {
    return err
}
loaded, err := compiler.Load(tree, inputSchema, externalSchemas)
if err != nil {
    return err
}
program, err := loaded.Prepare(compiler.Provider)
```

Loading requires the same intrinsic contracts and type environment. Nominal
schemas retain their identity through resolver declarations; generated aliases
are derived from the supplied schemas and registry. Source locations retained
by explicit `jel.at.v1` adapters also survive loading. Repeated serialization
and loading preserves executable JSON and selected implementations.

### Inspecting and customizing a plan

`program.Root()` returns an inspection copy. On each node, `Original()` links
to caller-owned syntax, and `Metrics()` estimates the whole subtree.
Inspect intrinsic names, types and operands to see selected implementations. The input tree
stays unannotated. `json.Marshal(program)` encodes the lowered executable
expression, including selected kernels and fallback branches.
`program.SourceJSON()` returns the original canonical syntax.

```go
tree, err := expr.Parse("map(map($, (*)(_, 2)), (+)(_, 1))")
if err != nil {
    return err
}
compiler := plan.Compiler{
    Operations: code.Registry{},
    Planning: plan.Snapshot{
        Inputs: map[string]plan.Stats{
            "": {Items: plan.Estimate{Value: 1024, Source: plan.Observed}},
        },
    },
    Trace: func(d plan.Decision) {
        fmt.Println(d.Origin, d.Form, d.Selected, d.Reason)
    },
}
p, err := compiler.Compile(tree, types.ListOf(types.FloatType), nil)
if err != nil {
    return err
}
fmt.Println(p.Cost().AllocBytes.Value) // 8192
// Walk p.Root() to inspect the selected intrinsic applications.
```

The planner first folds literal short circuits such as `false and ...`.
It then compares equivalent code and larger matches at every checked
operation. A fused `Call` evaluates the remaining inputs once in argument
order. For `ScaleShift` these are the source and both right partials.
The built-in Float multiplication checks its result before adding the Int
offset. If a capture needs a stored scalar read, a representation check
selects the original two maps before evaluation. Checked Int arithmetic
keeps separate maps because the addition could fail first. The other
built-in fusion, `list.compare`, combines a pure left broadcast and a
total comparison against a literal.

Add physical rules with `Compiler.Rewrites`. A rule's `Pattern` can constrain
the resolved operator, baseline form, callable type, result type and nested
arguments. Type patterns share one set of `lang` bindings per match. Nested
patterns with omitted `Args` retain that subtree as an input. A non-nil
argument list covers an eager operation. `When` checks additional conditions.
Only a winning rewrite calls `Select`, returning a `lang.Implementation`
whose `Expr` is the complete selected function expression.
`code.NamedImplementation` builds a native intrinsic candidate for custom
rewrites; other backends can construct their own expressions. Register custom entries with `Registry.WithIntrinsics`. The
named implementation must preserve the checked result, read order and errors. Lazy control flow, bindings and
item scopes stay separate. The planner can optimize their children.

`Compiler.Estimate` accepts `plan.Candidate[expr.Expr]` and returns `plan.Cost`.
It receives the checked occurrence, candidate form, estimated
invocations, result statistics and local cost. Return an adjusted local cost
without charging its inputs. The planner adds the chosen input costs once.
When both timings are available it minimizes `RunNS + SetupNS / ExpectedRuns`
with a default of one run. With no timing model it compares traversals,
allocations and relative work in that order. Ties keep the incumbent in
registration order. `Trace` reports each comparison, including candidates
that a larger match may later cover. Estimated bytes describe logical
collection payload. Unknown counts and exact empty results remain distinct.

Planning configuration and immutable plans live in `plan`. Preparation and
runnable expression programs live in `exec`. Syntax nodes and structural
annotations live in `expr`.

This implementation uses native storage layouts and one environment per
resolved occurrence. Statistics never establish rewrite safety. The
[planning tests](planning_test.go) include an example time model and a
benchmark for combined and separate maps. `BenchmarkKernelSelection` compares
generic and specialized map/reduce evaluation, including JSON-loaded plans.

### Operator values and calls

Parenthesized strict binary operators are values. The AST keeps `(+)`,
`1 + 2` and `(+)(1, 2)` distinct. JSON uses `{"operator":"+"}` for
the reference and `{"blank":null}` for a complete argument slot. Use
`._` for a field named `_`. Logical forms retain short-circuit behavior.

```jel
$add := (+);
$double := (*)(_, 2);
{
  mixed: $add(2, 3.5),
  total: reduce([1, 2, 3], $add),
  scaled: map([1.5, 3.5], $double)
}
```

Blocks allow sequential bindings at the top level, inside parentheses
and in function bodies. Names resolve lexically, including the built-ins.
An operator retains its identity across aliases. Each use can select a
different signature. An ascription such as
`(+) : func<(int, int), int>` restricts the callable to one signature.
Ordinary functions capture their lexical environment. Unannotated
parameters need a call or callback context that determines one signature.
For example, `reduce([1, 2, 3], func($x, $y) { $x + $y })` infers Int
for both parameters.

A call with blanks evaluates the target and captures once. The next call
fills the blanks left to right. `map` and `reduce` bind the callback before
reading the List. Reduction starts with the first value, proceeds left
to right and reports an error for an empty List. An empty List can
carry an element type through ascription, as in
`map([] : list<float>, (*)(_, 2))`.

A supplied Map is callable by key and returns an Opt, like
`lookup($prices, $sku)`. An Opt is callable in turn: `$prices($sku)()` strictly
unwraps the price and `$prices($sku)(0)` supplies a lazy default. The receiver
runs once; only the selected payload or default is read. Explicit function
views use ordinary eager arguments. Use `zipWith($a, $b, "exact", (+))` for
a callback over aligned Map entries. Only exact alignment is supported.

`intr` is the registry's immutable Map of concrete functions, keyed by
`{name: str, signature: type}`. `require(intr, key)` selects a present
entry and checks a literal signature key against the registry. Its resulting
type is the selected function descriptor. Ordinary `intr(key)` and
`lookup(intr, key)` return an Opt of that function type.

```jel
intr("Add")(1, 2)
(intr("Add") : func<(int, int), int>)(1, 2)
```

The first form infers the key from static argument types; the second supplies
the complete signature explicitly. An ambiguous choice is an error. Checking
expands these forms into ordinary calls and strict Map lookup with a literal
signature key, then lowers direct applications to calls with Str callees.
`Program.Root()` exposes the executable tree for JSON encoding and recompilation.
Generated builtin references preserve binding even if
local variables shadow `intr` or `require`. The source tree remains untouched.

`type` returns a runtime descriptor. `signature` requires a selected
signature when a family is overloaded. `describe` reports overloads,
rules, partial slots and selected properties. Unknown properties appear
as null. The CLI prints type descriptors as strings. The compiler's
`Provider` field configures expression-based function preparation.

Decimal arithmetic and the broader algebra in
[JEL](../jel.md) remain future implementation work.

Compilation copies syntax before binding or checking. Programs are immutable
and support concurrent evaluation with independent frames. Callers must keep
schemas and input values immutable during use and must not edit a parsed tree
while it is being read or compiled.

Run `go test -race ./...` and `go vet ./...` from the module root. The test suite
also contains JSON and source round-trip fuzz targets.


`Provider.Prepare(expression, local)` receives a copy of a selected executable
expression and its local `FuncValue`. Return an equivalent function with
the same signature, an acceptance flag and an error. Returning false retains
the local function. The one provider interface covers native, higher-order,
unary, logical, field and contextual operations. Preparation shares results by
expression identity and visits both sides of a guard, without reading runtime
inputs. Invalid accepted functions fail compilation. Programs retain only
lexical bindings, prepared constants and selected intrinsic functions.


### Typed pipelines

Bare names bind to immutable builtin values, independently of input fields and
lexical declarations. `map` is the builtin operator, `int` is a Type value,
and `true` is a Bool constant. `$map` may refer to a lexical variable, while
`.map` is a field in the current input or item. Unknown
bare names never fall back to input fields. Filters and projections change `$`, preserving the
builtin namespace. Type descriptors supplied by `Compiler.Types` are also
available as values through this namespace.

A call stage prepends the preceding value to its written arguments. The input
runs before the stage's callee and arguments. A nonempty Str target invokes
an intrinsic using a Tuple's elements as its positional arguments:

```jel
(1, 2) ~> "Add"
(1, 2) ~> "Add" ~> int
[1, 2, 3] ~> reduce((+))
```

A type target validates a cast or supplies missing input type information.
For example, `func($x){$x} ~> func<int,int>` infers the parameter type.
A type immediately after an intrinsic name supplies a result hint, so result
overloads are resolved before reporting ambiguity. If no exact result overload
exists, an independently determined result may still admit the cast; for
example, `(1,2) ~> "Add" ~> number` selects Int addition and widens its result.
An impossible cast or unresolved signature remains a compilation error.

Widening follows assignability, and compatible narrowing validates the runtime
value. Optional construction additionally wraps a compatible bare payload. `any ~> int` can fail at
runtime; `int ~> str` and `int ~> float` have no default cast. Existing
callable specialization remains available. Registries can register explicit
`Cast` signatures for additional conversions. This differs from `:`, which
checks assignability without permitting runtime narrowing.

A compile-time type value is also callable: `int(value)` is equivalent to
`value ~> int`, and `list<int>(value)` uses the same cast and inference path.
The meta-type is the reflection case: `type(3)` returns `int`, and `type(int)`
returns `type`. Checking lowers effectful arguments to the ordinary `TypeOf`
intrinsic; it reflects pure literal arguments directly without evaluating a
kernel. Every argument still evaluates once, and its errors propagate.
`x ~> type` retains checked-cast semantics; `x ~> type()` reflects its input.
Singleton descriptors use explicit type literals in expressions, for example
`type<null>(value)` or `value ~> type<none>`. Bare `null` and `none` are values.
Named descriptors are directly available as values: `$T := int; $T(value)`.
`type<T>` explicitly embeds type syntax, including structural descriptors and
names that conflict with grammar keywords. Type calls require one value argument
and reject blanks; `opt<T>()` constructs absence without an argument. They can infer unannotated function parameters and disambiguate
intrinsic results, for example `str("test.result"(1))`. Checking expands
casts into the same ascriptions, callable views or `Cast` intrinsics used by
pipeline casts. Runtime-dependent type values cannot select a static cast;
compilation never invokes a kernel to discover a type-valued callee.

Expected schemas recurse through List, Tuple, Record and Map literals, including
callable children. They also reach function results, typed call arguments,
mapped callbacks, block results and deferred lexical aliases:

```jel
{xs: []} : {xs:list<int>}
list<func<int,int>>([func($x){$x}, (+)(_,1)])
func<int,list<int>>(func($x){[]})
$xs := [[]]; $xs : list<list<int>>
```

Closed Records and Tuples require the same fields and arity. A resolved binding
keeps its first inferred schema. A unique finite intrinsic signature can supply
nested argument context; ambiguity remains an error. An unused deferred value
is still checked. No data kernel or stored read runs to infer these types.

Lowering emits inferred parameter and declaration types. It retains constructor
and result ascriptions where the checked schema cannot be reconstructed from
the lowered children, including empty Maps. Repeated `Plan`/`Load` cycles
preserve both the type and executable JSON. The
[conversion table](../jel.md#135-operators-and-conversion) distinguishes inference,
representation checks, callable views and the explicitly supported Opt wrapping
from unsupported numeric, Str and element coercions.

`opt(value)` infers its checked payload type. `opt<T>(value)` supplies that type
and can infer closure parameters or empty collection schemas. `opt<T>()` and
`opt<T>(none)` construct absence. The inferred builtin and typed constructor
share the runtime conversion logic under `code/value`. These data kernels are
ordinary intrinsics and run during evaluation.

An Opt call with a default lowers to an explicit binding and guard using
`jel.guard.optPresent.v1`; the present branch invokes the strict
`jel.code.opt.call.v1` function and the absent branch evaluates the default.
The guard and both branches survive JSON loading. No optional evaluation
instructions or implicit fallback functions are stored outside the expression.

Checking expands pipelines to calls with Str callees, ascriptions and
lexical bindings. Literal Tuples become argument lists directly. General Tuple expressions are bound
once, then `TupleAt` intrinsics read their elements in order. `()` supplies no
arguments; `(null,)` supplies one null argument. All checked intrinsic calls
retain explicit result selectors in executable JSON, including inferred ones.

Lexical constants holding Str or Type values can also be pipeline targets.
Runtime names or type descriptors cannot supply static matching information;
compilation rejects them without reading values.

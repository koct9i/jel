# Jel implementation design

Implementation design draft · updated 1 January 2027 · Go 1.27.

This document collects the Go architecture, runtime types, storage model, operation code, callable matching and expression planner. [Jel language design](jel.md) defines the language semantics and public syntax. Package READMEs provide usage examples for the current APIs.

## Contents

- [1. Architecture and lifecycle](#1-architecture-and-lifecycle)
- [2. Runtime types](#2-runtime-types)
- [3. Value storage](#3-value-storage)
- [4. Expressions and compilation](#4-expressions-and-compilation)
- [5. Operation code](#5-operation-code)
- [6. Callable matching and binding](#6-callable-matching-and-binding)
- [7. Expression planning and optimization](#7-expression-planning-and-optimization)
- [8. Implementation roadmap](#8-implementation-roadmap)
- [A. Worked interpreter](#a-worked-interpreter)

## 1. Architecture and lifecycle

The implementation uses Go 1.27 and separates syntax, runtime types, storage and execution. The language contracts and public JSON representation are defined in [the language design](jel.md).

| Package | Responsibility |
| --- | --- |
| [`types`](types/README.md) | Runtime descriptors, name resolution, assignability and host schema validation |
| [`store`](store/README.md) | Generic scalar and collection interfaces, in-memory storage and generated values |
| [`lang`](lang/README.md) | Operation definitions, expression candidates, execution contracts and callable values |
| [`code`](code/README.md) | Intrinsic registry, native declarations, signature binding and expression emission |
| `code/scalar`, `code/collection`, `code/call`, `code/value` | Intrinsic implementations and composition constructors |
| [`exec`](exec/README.md) | Executable expression preparation, lexical frames and evaluation |
| [`plan`](plan/README.md) | Source binding, checking, optimization and serializable plans |
| [`expr`](expr/README.md) | Source and JSON syntax, node structure, annotations, traversal and copying |
| [`jel.go`](jel.go) | Command-line evaluation of a program supplied as arguments |

`types` depends on the Go standard library. `store` and `lang` use the runtime descriptors. `types.OperatorType` owns immutable operator declaration and syntax metadata: name, source spelling, arity, precedence, evaluation convention and callable/builtin flags. `lang` declares built-in descriptor instances and holds separate indexes by name, source spelling and lexical builtin name. `lang.Op` aliases `*types.OperatorType`; built-in variables, AST operations, checked code and execution APIs carry these pointers directly. Every index references the same declared pointer; type checking, syntax and reflection share it. Text and JSON codecs resolve names, source spellings and syntax tags at their boundaries. Operator equality follows descriptor identity; aliases reuse pointers. Type keys preserve that declaration identity. `code` owns registry resolution and emits `expr` nodes through its compiler adapter. Its subpackages implement kernels using shared language contracts, types and storage. `exec` prepares executable expressions against finite intrinsic snapshots and evaluates them using invocation-local frames. Intrinsic subpackages import neither `code` nor `exec`. `expr` uses `lang` and `types` for syntax and annotations. `plan` uses the contracts through a generic tree adapter, and its Jel compiler uses `expr` structures. The caller supplies the operation registry to `plan.Compiler`. `expr` and generic planning algorithms depend on shared contracts. The compiler convenience API delegates preparation to `exec`; neither it nor `exec` imports the concrete registry. The CLI supplies `code.Registry{}` for built-in execution.

| Stage | Input | Result |
| --- | --- | --- |
| Parse or decode | Source text or JSON syntax | A syntax tree with source locations |
| Resolve | Syntax, input schema and external names | A private copy with bound lexical symbols |
| Check | Bound expressions and runtime descriptors | Types and valid function-expression candidates |
| Simplify | A checked tree and proven conditions | An equivalent checked tree |
| Plan | Checked operations, rewrite rules and estimates | A choice of implementation for each required subtree |
| Lower | Winning choices | A serializable expression with named intrinsic calls |
| Prepare | Intrinsic constructors and optional providers | Bound executable function values |
| Evaluate | A frozen program and current input values | A value or an evaluation error |

A parsed tree can be compiled repeatedly against different environments. Compilation annotates private copies. `Compiler.Plan` stops after lowering; `Compiler.Load` checks an executable tree without rewrite selection. Both return immutable plans without invoking constructors or providers. `Plan.Prepare` delegates to `exec.Prepare`; `Compiler.Compile` combines planning and preparation. Each evaluation owns its frames and `lang.Run`, so one prepared program can run concurrently with independent inputs.

The following chapters collect the implementation design. Code and planner excerpts describe mechanisms and proposed extensions. The package usage guides document the current exported APIs. [Appendix A](#a-worked-interpreter) preserves a complete small interpreter that illustrates the tree lifecycle in isolation.

## 2. Runtime types

The `types.Type` interface represents a runtime type descriptor. Concrete types such as `*types.Int`, `*types.ListType` and `*types.FuncType` identify exact Jel types. Generic mixins share descriptor operations, validation and assignment rules. Constructors initialize the receiver binding used by those mixins.

Runtime type descriptors and type arguments are non-nil. A nil descriptor is a programming error and may panic. The optional input schema in compiler and executor environments uses nil to leave `$` unbound. Compiler states have explicit descriptors. `types.UnresolvedType` represents pending resolution and `types.InvalidType` represents a failed lookup or absent type property. Both fail `Valid()` and `Check()`. Jel `any`, `none` and `null` are valid types. Absence is assignable to `opt<T>`; null is an ordinary pointer value.

The zero value of `types.Resolver` knows built-in names. A host resolver adds checked declarations and transparent aliases. Each nominal declaration has its own identity even when another declaration has the same name and Go representation. Structural equality and assignability preserve that identity.

Assignability combines equality, source-specific assignment and destination-specific acceptance. Shared mixins implement covariance for element containers, invariant Map keys, covariant Map values and contravariant function inputs. Union and intersection rules remain conservative. Ascription validates a contract without inserting a value conversion.

`TypeExpr` belongs to the expression package and retains source type syntax. Its expression type is `type`, while `Resolved()` identifies the descriptor denoted by that syntax. Resolution returns a fresh syntax tree linked to descriptors. Runtime type descriptors reject ordinary JSON serialization, which cannot preserve declaration identity. Exchange type syntax through the public AST instead.

Type values are valid Map keys. `MetaType.Keyable` admits the descriptor values,
and `types.KeyID` supplies an exact identity encoding consistent with
`Type.Equal`. The encoding includes descriptor kinds, ordered arguments, Record
field labels, order-independent union/intersection members, operator identities
and process-local nominal declaration identities. It is not a portable type
format. Storage uses this encoding for lookup, duplicate detection and exact
support alignment, including descriptors nested inside Record or Tuple keys.

`types.Native[T]` pairs a descriptor with its Go representation for typed native declarations. Host validation accepts concrete values and declared storage views. It validates the schema of a generated value without fetching its payload. The [runtime types guide](types/README.md) documents the constructors, callable descriptors and host representations.

## 3. Value storage

Execution obtains values through the generic interfaces in `store`. `Scalar[V]` provides a typed read. `Collection[K, V]` provides a schema and entry traversal. `List[V]` adds positional access and lookup, and `Map[K, V]` supplies key lookup. Optional interfaces expose known size and key enumeration.

The Go type parameters describe representations. Each value also carries a Jel `types.Type`, including empty collections. Typed loops use those Go representations directly. `store.Wrap` and `store.WrapScalar` provide untyped access for consumers handling different schemas while preserving the original type descriptor.

`store/memory` stores values in memory. Its constructors copy the outer containers and validate their contents. `store/generated` computes scalar or collection contents on demand. Generated Lists have a declared length and an index callback. Generated Maps retain a finite key set and compute values by key. Traversal, lookup and repeated reads use the same declared schema.

Every read receives a context. Iteration stops on cancellation, error or an early break. Generators execute synchronously, validate returned values and support repeatable concurrent reads. Materialization saves one collection layer while retaining nested storage values. Payload ownership stays with the caller and requires immutability during evaluation.

Key equality follows the Jel key schema. Records compare fields by name, Tuples preserve position, nominal identities stay distinct and timestamps compare by instant. Exact Map alignment validates complete key supports before a result can hide a mismatch. Generated Maps can expose keys without computing their values.

These interfaces provide the storage boundary for future database and API adapters. The [storage guide](store/README.md) documents the current in-memory and generated backends, options, wrappers and ownership rules.

## 4. Expressions and compilation

The source parser and JSON decoder construct the same concrete `Expr` types. `Children` and `Walk` follow expression positions. Type annotations have their own traversal through `TypeChildren` and `WalkType`. Syntax validation detects cycles, duplicate object keys, invalid operand shapes and illegal binding positions before resolution.

A common embedded `Info` records origin, current type, original syntax and estimated subtree metrics. `Expr.Type()` exposes the current runtime descriptor. Annotation setters let the owning layer update type, origin, metrics and source links on private copies. `Expr.Original()` links a compiled occurrence to the caller's syntax wherever available. Runtime evaluation never follows that link.

`lang.Expr` provides the shared read-only methods `Origin()`, `Type()` and `Metrics()`. Metrics describe the whole executable subtree. Selected implementations are ordinary expressions, with no separate code annotation. `expr.Expr` embeds that interface and adds source links and structural annotation setters. The planner's `Expression` constraint embeds `lang.Expr` with comparability for occurrence identity. Its adapter supplies local costs and an expression candidate for implementation lookup. Tree traversal and construction remain in the adapter, allowing other expression representations to use the same planner.

Resolution copies each occurrence and binds references to lexical symbols. Functions, blocks, filters and projections retain their scope rules when rebuilt. Checking resolves type annotations, infers callable inputs where a call supplies them, and produces valid expression candidates. Strict infix operations and explicit calls through an operator value use the same resolver. Short-circuit operators and item callbacks retain control over evaluation.

`plan.Compiler` configures types, operations, rewrite rules, planning estimates and providers. `Compiler.Planning` supplies input statistics and expected program reuse. `Compiler.Estimate` adjusts the local cost of each candidate. `Compiler.Trace` receives comparisons between alternatives, including estimates and the reason for selection. A compilation owns its checker and planner caches. The expression checker consumes `lang.Resolver` and the planner consumes `lang.Implementations`, with both supplied by the same session. `Compiler.Operations` is an explicit `lang.Registry` dependency. The convenience function accepts that dependency as its last argument, as in `plan.Compile(tree, input, names, code.Registry{})`.

The generic `plan.Planner[E]` owns matching, cost propagation and selection.
Its result is lowered to the executable expression vocabulary: values,
references, construction, lexical functions and bindings, partial construction,
guards, ascriptions, intrinsic calls and ordinary function calls. Every selected
operation has a named intrinsic reference. `Program.Root()` returns an inspection
copy of this tree, and program JSON encodes that same executable tree. Source syntax is
available separately through `Program.SourceJSON()`. Programs retain no native
binding records. Selected names, signatures, child functions and fallback
behavior are visible in the executable expression tree.

Source pipelines accept call, Str and type targets. A Str target
spreads a Tuple into an intrinsic call. A type target supplies an expected
type to inference and checks the resulting cast. For
`(1,2) ~> "Add" ~> int`, the result type participates in matching before
the intrinsic is selected. `plan/pipeline.go` expands these forms before
optimization. Literal Tuples become argument lists; general Tuple producers
are bound once and read with typed `TupleAt` applications. Checked narrowing
uses a `Cast` intrinsic, while widening and callable specialization reuse
ascription and callable views. Optional construction also uses `Cast` to wrap
bare payloads; the inferred `opt` builtin uses the same conversion builder.
No operand is evaluated to infer its type.

`plan/expected.go` shares recursive construction checking across Lists, Tuples,
Records and Maps. Expected schemas flow through function parameters and results,
ordinary call arguments, mapped callback results, blocks and pending lexical
bindings. Per-child callable views use the same lowering path in each container.
Tuple arity and closed Record fields are checked before their children. An
unconstrained empty List synthesizes `list<any>`; an empty Map needs context.
Bindings awaiting context are resolved at their first use, then retain that
schema. Unused bindings are still checked. Finite intrinsic signatures may
supply aggregate context only after unambiguous selection.

Lowering preserves these contracts in public expression syntax. Inferred
parameter and declaration types are explicit. A construction or function result
gets an ascription when its checked type differs from the type reconstructible
from its lowered children. Empty Maps also retain their schema this way.
Checking and lowering share construction synthesis rules, so repeated JSON
loading neither loses inferred schemas nor accumulates redundant ascriptions.
Deferred Opt receivers still lower defaults through the lazy guard path.

Conversion selection belongs to `code/value`, with the supported behavior and
intentional rejections listed in the [language conversion rules](jel.md#135-operators-and-conversion).
Compatible casts validate representations, while Opt construction can add one
presence layer. Containers do not recursively convert elements. Native
structures validate their contents; stored collections validate their schemas
without data reads. Nominal descriptors retain their identities; no default
conversion reinterprets a known base or different nominal type. Registered
`Cast` entries can define additional explicit conversions.

Known type values are callable with one value argument. `opt<T>()` supplies the
absence literal as its implicit argument. `int(value)` and
`$T := type<int>; $T(value)` use the same checked cast and expected-type
inference as `value ~> int`. `plan/call.go` expands these calls through the
pipeline cast helper; there is no separate runtime type-call operation.
`plan/constant.go` recognizes immutable literals and lexical constants without
executing applications. Runtime-dependent type callees and blank arguments
are rejected during checking. `type<T>` is the general text spelling of a
type value. Named types are ordinary builtin values and need no capitalization
rule. Bare names use `expr.Ref{Builtin: true}`; `.name` uses
`expr.Field` over the current context reference. The builtin value table holds
functions, type descriptors and literal constants under the same contract.
Constant recognition also preserves Bool simplification and planning facts.

The meta-type is named `type`. Its unary call reflects the argument instead
of casting it: `type(3)` is `int`, and `type(int)` is `type`. Checking folds
reflection of pure literals into portable type syntax; other arguments remain
eager operands of a `TypeOf` intrinsic. That kernel returns the selected
argument schema and performs no collection traversal. Arguments and their
errors are preserved without running ordinary kernels during compilation.
The language has no separate `typeOf` or `typeType` builtin. `type<T>` is the
explicit literal form; `x ~> type` retains checked-cast semantics.

`expr.Call` represents the generic operator `()` (`lang.OpCall`). Its callee
can be a compile-time Str naming an intrinsic, a known Type value, or a
callable value such as a function, operator, Map or Opt. Str callees must be
nonempty. Their optional leading type-expression argument selects the result;
the remaining arguments are eager kernel inputs. Other callees receive type
arguments normally. All callees and operands remain ordinary expression children.
For example, `{"()":[{"str":"Add"},1,2]}` selects `Add` by the static types `(int, int)`
and passes only `1, 2`. The checker matches exact argument types and rejects
ambiguous results unless a result selector or ascription supplies the result type.
For example, `{"()":[{"str":"Add"},{"type":"int"},1,2]}` selects the complete signature
while still passing only `1, 2`. Names bypass
lexical bindings. Preparation stores the selected function separately from a
constant result; execution performs no registry lookup or overload selection.
Arguments run once from left to right and stop at the first error.

First-class intrinsic function references use strict lookup by name and complete
function signature. Parameterized implementations call named constructors using
Str callees, passing child kernel functions and immutable specialization data.
For example, a List broadcast constructor receives its selected scalar
kernel. Its returned function accepts the current callable followed by the
operation's arguments. Native operator adapters preserve evaluation of dynamic
callees before their arguments. Constructor names, signatures and child
expressions fully describe the selected implementation; no Go function pointer
or opaque serialized Code object is part of the expression.

The registry can bind a requested concrete intrinsic constructor through
`lang.IntrinsicResolver`. Compilation collects those concrete entries in a
finite immutable program-local `intr` snapshot. Loading the expression binds
the same named entries and constructors, without repeating cost selection.
Preparation evaluates only declared pure kernel constructors and binds
providers at executable call sites. Constructor inputs are code and immutable
metadata, never invocation values or stored scalar reads.

Deferred logical operands and collection bodies become lexical functions.
A function parameter with `context: true` also binds `$`, preserving nested
filter and projection scopes without inventing a capturable source name.
`guard` names an intrinsic predicate and contains raw reference checks, a fast
expression and a fallback expression. The predicate receives raw bindings and
returns Bool. The native Int capture check lives in `code/value` and does not
fetch stored scalars. Both
branches are ordinary traversable expressions, including during preparation.
Named location adapters retain fused-kernel error attribution.

Rewrite rules select a named kernel or constructor instead of returning an
anonymous Go implementation. A host rewrite therefore registers its intrinsic
contract, and the emitted reference can be loaded with the same registry.
Type syntax includes `partial<Target, _, Captured, ...>` for these signatures;
blanks remain invalid outside partial slots. Deterministic private aliases for
nominal declarations reachable from the supplied schemas allow generated type
references to be reconstructed in the same input environment.

A program validates its declared input and external values before evaluation. References and field selections fetch stored scalars when evaluated. Lists and Maps can remain storage-backed until an operation reads them. Each call evaluates eager arguments once in source order. Partial application evaluates and captures the supplied arguments once. A frame supplies fresh bindings and callable captures on every run.

The planner folds literal short circuits, compares generic and specialized map
or reduction code, and recognizes larger fusion patterns. `ScaleShift` combines
the standard Float multiply-by-Int and add-Int maps while preserving both
rounding points. An explicit guard chooses the original two maps when
constructing a capture would fetch a stored scalar. `list.compare` combines a
pure left broadcast with a total comparison against a literal. Checked integer
maps retain separate traversals when interleaving could change the first error.

Source files follow their responsibilities. Expression nodes and traversal cover
both source and lowered forms. `plan/compiler.go` coordinates binding, checking
and optimization; `plan/lower.go` emits the intrinsic tree. `plan/program.go`
exposes immutable plans and composes preparation through `exec`. `exec/prepare.go`
binds lexical references and prepares constructors and providers;
`exec/program.go` evaluates the executable vocabulary. Its private state contains
only derived bindings and prepared values. Selected kernels, callable views and
fallback guards remain explicit in the expression. `code` owns declarations,
family binding and private facts establishing optimization legality. Its
subpackages implement intrinsic bodies. `exec.Executor` also invokes standalone
`lang.FuncValue` values through the same invocation contract. Execution depends
on neither planner caches nor native binding records.

The planner currently uses native layouts and one lexical environment per resolved occurrence. It distinguishes missing statistics from exact zero and propagates expected invocation counts through filters, projections and short circuits. The general environment, layout and provider costing model is developed in [expression planning](#7-expression-planning-and-optimization).

Run `go test ./...`, `go test -race ./...` and `go vet ./...` from the module root. The expression tests cover source and JSON round trips, plan shape, overlapping matches, reused captures, generated reads, exact mixed comparisons and source error locations. `go test ./plan -run '^$' -bench '^BenchmarkScaleShift$'` compares fused and separate maps across List sizes. See the [compiler guide](plan/README.md) for the public compiler and evaluator APIs.

## 5. Operation code

The `code` package implements native signature resolution and emits function
expressions through `lang.Checker`. `lang.Implementation` pairs such an expression
with local planning facts. Its signature is derived from the expression's type.
The compiler selects and lowers those expressions; execution consumes ordinary
functions through shared contracts.

### 5.1 Native declarations and bindings

`code.Overload` and the typed `Binary`/`BinaryE` adapters declare exact binary
implementations. `Arithmetic` expands the four ordered Int/Float signatures;
`Scale` expands both operand orders for symmetric operations on distinct types.
Hosts can add declarations to a fresh `code.Builtins()` table and snapshot it
with `code.NewRegistry`. Duplicate input signatures for an operator are errors.

`code.Binding` is a registry-local resolution record with one ordered argument
list, one child list and one generic `lang.CallFunc`. It also carries its callable
and result types, explicit intrinsic `Name`, diagnostic `Form`, routing, laws
and cost facts. Native declarations are adapted with `code.Native`; their names
come directly from `op.Name()`. The binding graph never becomes an expression
annotation or a runtime function backlink. `Func` and `View` detach plain
`lang.FuncValue` values.

`code.Lookup` and `Registry.Lookup` return `lang.FuncValue` directly for unary,
binary and higher-arity operations. `Registry.Resolve` and session-local
`Checker.Resolve` expose native bindings to extension builders. Use language
symbols from `lang` and descriptors and value containers from `types`; `code`
and `expr` do not forward those APIs.

### 5.2 Intrinsic registry

`intr` is a finite immutable builtin Map keyed by
`{name: str, signature: type}`. Values have schema `any`, with an exact function
type on each entry. The key includes both argument and result types. Type keys
use semantic equality and preserve nominal and operator declaration identity.
Duplicate complete keys are errors. Literal-key lookup refines the result to
its exact function descriptor.

`lang.IntrinsicSource` exposes the Map. `WithIntrinsics` adds concrete functions;
`WithFamilies` adds explicitly named signature binders. `BindIntrinsic` first
checks concrete entries, then invokes the registered family for that name and
validates the returned name, signature and function. A name never encodes an
implicit constructor-discovery protocol.

Native scalar entries use operator names such as `Add`. Parameterized operations
use explicit names such as `Cast`, `TupleAt`, `jel.code.list.left.v1` and
`jel.code.ScaleList.v1`. `Form` is an inspection label, never a source for
reconstructing an intrinsic name. Different applicable implementations of the
same signature require different intrinsic names.

`"Add"(1, 2)` uses static argument types to select an entry. An optional leading
result type completes the key: `"Add"(type<int>, 1, 2)`. It is not a runtime
argument. First-class intrinsic values use strict lookup through
`require(intr, {name: "Add", signature: func<(int,int),int>})`.

### 5.3 Parameterized kernels and constructors

A family binds types and supplies a concrete function without evaluating runtime
inputs. Pure constructors are marked `lang.Intrinsic.Factory`. They receive
explicit child functions and immutable parameters, returning a function with a
checked complete signature. They must not invoke children or read runtime inputs.

For example, a List broadcast constructor receives its selected scalar kernel.
`MapEach` receives a callback kernel; `ScaleList` and `ShiftList` receive the
underlying scalar kernel directly. `SumInt` and `ProductInt` reuse argument
storage while traversing. The expression describes the selected children, so
loading preserves kernel choices and honors supplied child functions.

The registry lives in `code`; kernel bodies and constructors live under
`code/scalar`, `code/collection`, `code/call` and `code/value`. These subpackages
import neither the registry nor the executor. Their inputs are checked schemas,
plain functions and immutable data. The native capture predicate is also a
kernel under `code/value`, leaving guard execution independent of Go scalar
representations.

### 5.4 Numeric policy and collection lifting

`int` uses `int64`; `float` uses `float64`. Each declaration supplies an exact
signature. The checker performs no search for chains of casts.

| Operands | Arithmetic | Comparison |
| --- | --- | --- |
| Int, Int | Checked Int | Int comparison |
| Int, Float | Float, promote left | Exact mixed comparison |
| Float, Int | Float, promote right | Exact mixed comparison |
| Float, Float | Float | Floating-point comparison |

Mixed arithmetic can round an Int converted to Float. Mixed comparisons retain
integer precision. With `a = 9007199254740993` and `b = 9007199254740992.0`,
`a > b` is true while `a - b` is `0.0`; rewriting comparison as subtraction
changes the result. NaN is unordered; comparisons are false except `!=`.
Int overflow, division by zero and non-finite arithmetic results are errors.
Duration scaling and division also check their declared numeric contracts.

`LiftExact` permits one collection layer after scalar resolution. Broadcast
preserves List positions or Map keys and reads the scalar operand once. Two
Lists require equal lengths; two Maps require equal key schemas and exact key
supports. Empty inputs retain the bound result schema. Further implicit lifting
is disabled while resolving the child kernel. Traversal belongs to
`code/collection`; numeric policy stays in scalar kernels.

Scalar Type equality uses `types.Type.Equal`, including nominal and operator
identity. `value == none` tests absence, including on `opt<T>`; present null
is distinct. Map construction checks semantic key duplicates. Heterogeneous
values infer `any`; expected Map types supply key/value checking and callback
specialization. Empty Maps require a type annotation or an expected Map schema.
Empty Lists infer `list<any>` and specialize from their context. The absence
literal has type `none`. Sets use null payloads: `set<K>` is `map<K, null>`.

## 6. Callable matching and binding

A callable can be an operator, function, Map, Opt or partial. Static matching uses
`lang` patterns and runtime `types` descriptors. Invocation uses the same
`lang.CallFunc` contract for all of them.

### 6.1 Semantic resolution

Create one `code.Checker` per resolution session. Its caches use semantic type
equality, ordered argument types and lifting permission. No callable values or
captures enter those caches. Strict infix operations and calls through an
operator value use the same resolver. `ResolveAs` validates the expected result
on both fresh resolutions and cache hits.

Exact native signatures take priority. `CallRule` candidates use explicit exact,
structural, generic and dynamic tiers. Each match has fresh `lang.Bindings`;
repeated variables require equal types. `Any()` matches any descriptor, while
`Exact(types.AnyType)` matches the descriptor `any`. Only `Blank()` matches an
empty partial slot.

Constraints request child calls after enough types are known and may bind
variables through their results. Children reach the builder in declaration
order. Cycles and constraints with no source of input types are errors. Multiple
successful candidates in the best tier are ambiguous; cost cannot resolve them.

### 6.2 Implementation alternatives

A semantic rule may declare physical `code.Implementation` alternatives. Their
argument patterns refine the same checked signature, and their builders receive
copies of the resolved binding. Each alternative supplies an explicit intrinsic
name, diagnostic form and local costs. Applicable names must be unique, including
from the semantic baseline.

`Resolve` returns the baseline. `Candidates` lists it and equivalent alternatives
in declaration order. The expression planner chooses among them per occurrence,
possibly selecting a larger fusion. Proven laws and private native provenance
establish legality. Statistics affect price only. No choice is repeated during
loading or evaluation.

### 6.3 Partials and callable views

A partial descriptor retains its target and ordered slots. Binding composes
nested routes into argument/capture indexes. Constructing the partial evaluates
the target and captures once; later invocation fills blanks left to right using
the current callable value. Runtime captures remain invocation-local.

Function-expression candidates take the current callable first, then operation
arguments. Non-callable syntax uses null in that first position. `jel.bind.v1`
creates a callable view from an unbound kernel and actual value. A function
value contains its signature and implementation, with no compiler or native
binding backlink. Public reflection describes declarations and types without
traversing captures.

An Opt accepts zero or one argument. Strict calling returns its payload or
errors on absence. A source default is checked against the payload type and
lowers to a binding and `guard` using `jel.guard.optPresent.v1`; the present
branch strictly calls the Opt and the absent branch evaluates the default.
This preserves single evaluation, lexical context and skipped reads using the
existing expression vocabulary. Optional construction and invocation kernels
live in `code/value`, and registry binding stays in `code`.

### 6.4 Planning, loading and preparation

`Compiler.Plan` resolves, checks, optimizes and lowers to a `plan.Plan`. Static
constructor recognition proves that operands are immutable and records the
result signature; it never calls a constructor or provider. The plan contains
the executable expression, declaration environment, finite intrinsic snapshot
and planning diagnostics.

`Compiler.Load` checks the executable vocabulary, resolves its types and binds
the named contracts without rewrite selection. Call `Plan.Prepare(provider)`
or `exec.Prepare(plan.Root(), plan.Environment())` separately. Preparation binds
lexical references, evaluates declared pure constructors, checks returned
functions and applies providers once per shared selected expression. Both guard
branches are prepared. Loading and preparation need no source operator matching
or serialized Go implementation.

`exec.Program` owns prepared values, lexical frames, schema validation and
evaluation. `plan.Program` embeds it and adds planning diagnostics. The convenience
`Compiler.Compile` composes Plan and Prepare. The standalone `exec.New` accepts
an already prepared function, and generic `exec.LookupWith` accepts any registry
with the required lookup method. `exec` imports neither `code` nor `plan`.

Each invocation validates declared schemas, creates fresh frames and shares one
`lang.Run` through nested calls. Stored scalar reads occur only when evaluated;
skipped branches skip reads. Eager arguments run once from left to right. Guards
resolve their explicitly named Bool predicate and pass raw bindings to it.

The [registry guide](code/README.md), [execution guide](exec/README.md) and
[planner guide](plan/README.md) document the current APIs and extension examples.

## 7. Expression planning and optimization

The planner takes a checked `Expr` tree and chooses implementations. Lowering turns the result into an executable `Expr` tree with named intrinsic calls. The compiler can replace a subtree with one kernel call, retain its selected implementation or prepare it through a Store provider. Program JSON serializes the executable tree. Original source remains separately available for diagnostics and through `SourceJSON`.

**The checker decides what an expression means. The planner chooses how to run it.** A checked call already has a resolved operation, signature and valid local implementation. Every alternative must implement that same contract.

The Go excerpts describe interfaces and algorithms. They use the preceding chapters’ types and omit routine constructors and error plumbing.

The implemented `plan` package owns `Planner[E]`, `Pattern`, `Rule[E]`, `Snapshot`, `Stats`, `Cost` and decision traces. Its `Tree[E]` adapter provides node descriptions, simplification and rebuilding. The Jel adapter in `plan` retains lexical scopes and capture guards while preserving source links on `expr` nodes. Matching and pricing operate on immutable checked occurrences. Only winning rewrites select replacement expressions; execution preparation follows lowering. Per-element work comes from `Implementation.ElementOps` or `Rule.ElementOps`, independently of form names.

The planning sketches develop environments, requested layouts and provider costs beyond the current native-layout planner. Their `Call(kernel, ...)` denotes ordinary application through a complete intrinsic key. The [compilation overview](#4-expressions-and-compilation) describes the implemented APIs and fusion rules.

### 7.1 One expression, two execution trees

Assume `$x` is an `list<float>` and `$a` and `$b` are `int` parameters.

```jel
map(map($x, (*)(_, $a)), (+)(_, $b))
```

The checker resolves both calls to the built-in `MapEach`. The two callbacks bind to `Mul(float, int) → float` and `Add(float, int) → float`. For `$x = [1.5, 3.5]`, `$a = 2` and `$b = 1`, both plans must produce `[4.0,8.0]`.

| Tree | Expression in internal notation |
|---|---|
| Checked | `MapEach(MapEach(x, mul), add)` |
| Separate vector code | `Call(Shift, map, Call(Scale, map, x, mul), add)` |
| Fused vector code | `Call(ScaleShift, map, x, mul, add)` |

Here `mul` and `add` stand for the two partial expressions. They remain inputs to the chosen code. Their captures come from the current evaluation, so changing `$a` or `$b` does not require replanning.

The fused plan reads the input once and skips the intermediate List. The two arithmetic operations still have their original rounding points.

### 7.2 What the pass owns

```go
type Pass interface {
    Rewrite(p *Planner, root Expr) (Expr, error)
}

type Planner struct {
    Registry *Registry
    Snapshot *PlanningSnapshot
    Rules    []Rule

    Facts   map[*Info]Properties
    Stats   map[StatsKey]Stats
    Choices map[PlanKey]*Choice
}
```

Create one planner per compilation. Its snapshot fixes provider capabilities, available statistics, calibration data and anticipated program reuse for that session. A compiled program can outlive the snapshot. Its correctness must hold for every input allowed by the checked types.

| Stage | Reads | Returns |
|---|---|---|
| Check | Bound AST and type environment | Checked tree with resolved signatures and local code |
| Simplify | Checked tree and semantic properties | Equivalent checked tree |
| Plan | Simplified tree, statistics and code registry | Best available implementation for each requested subtree |
| Emit | Winning choices | Planned tree with named kernel recipes |
| Lower | Planned tree | Serializable expressions with intrinsic calls |
| Prepare | Lowered tree | Provider bindings and prepared function values |

All stages use the same concrete expression family, including Tuple construction. Lowering emits calls and function values, with explicit guards for fallback behavior. The JSON codec encodes source and executable forms. References, literals and lexical bindings retain their node types.

The compiler calls `Plan` after checking and freezes the returned root into the program. Each simplification pass receives the root returned by the preceding pass.

```go
func (p *Planner) Plan(root Expr, passes ...Pass) (Expr, error) {
    for _, pass := range passes {
        next, err := pass.Rewrite(p, root)
        if err != nil {
            return nil, err
        }
        root = next
    }
    q := Request{E: root, Env: p.Snapshot.Root, Want: LayoutNative}
    return p.best(q).emit(), nil
}
```

`LayoutNative` requests the normal runtime representation of the checked result. A planner with no additional rules still produces an executable program using the local implementations.

#### Rebuilding an expression

Treat checked nodes as immutable. Visit children in their binding scopes and rebuild a parent only when a child changes. Preserve its origin and bound symbols. Revalidate the operation and type of each newly constructed node before returning it.

A simplification pass can replace a conditional with its selected arm when the condition is a Bool literal and the arm has the required result type. It must preserve any conversion introduced by checking. It must also leave errors in unreachable branches unobserved.

Run each simplification pass once in a declared order. Revisit a replacement in the same pass only if the rule decreases a defined measure, such as node count. Keep equivalent physical implementations for the planning stage.

### 7.3 Facts, estimates and work

Use properties to check legality, statistics to estimate input and output sizes, and costs to compare implementations.

#### Semantic properties

```go
type Properties struct {
    Pure, Deterministic, Total bool
    Free                      []*Symbol
}
```

Derive properties bottom-up from checked contracts and children. `Total` means the expression cannot raise a Jel error for inputs in its contract. Each flag requires proof. For a higher-order call, distinguish constructing a callback from invoking its body.

Cache these facts by `e.info()`, the address of the embedded `Info`. This identity is local to the checked tree. A new node has a fresh address. Reusing an unchanged subtree preserves its cached facts.

#### Result statistics

```go
type Source uint8

const (
    Unknown Source = iota
    Heuristic
    Observed
    Provider
    Exact
)

type Estimate struct {
    Value  float64
    Source Source
}

type Stats struct {
    Items     Estimate // members per collection result
    ItemBytes Estimate // mean payload size per member
    TrueRatio Estimate // fraction of Bool results that are true
}

type StatsKey struct {
    Node *Info
    Env  *Environment
}
```

`Environment` is an immutable description of the current bindings, input population and expected invocation count per program run. Intern equivalent environments within a session. A predicate evaluated after a filter may see a very different population from the same predicate on the original input.

| Expression | Result estimate | Child evaluation |
|---|---|---|
| `MapEach(xs, f)` | Same item count as `xs` | Construct `f` once and invoke it once per item |
| `Filter(xs, p)` | Input count × estimated true ratio of `p` | Evaluate `p` in the item scope |
| `And(a, b)` | Use a conditional estimate for `b` if available | Evaluate `b` only where `a` is true |
| Exact Map addition | Same support as either input on success | Validate equal supports unless already proven |

For example, filtering 100,000 users at an estimated 20% match rate invokes the predicate 100,000 times and projects about 20,000 names. A scalar predicate returns one Bool on each invocation.

An empty input and an unknown size are distinct. Propagate unknowns through estimates unless a known fact determines the answer. Preserve the provenance of derived values in the explanation. Statistics can guide a choice but cannot prove type safety, exact key alignment or absence of errors.

#### Execution cost

```go
type Cost struct {
    Calls, ElementOps       Estimate
    ReadBytes, WrittenBytes Estimate
    AllocBytes, RemoteBytes Estimate
    SetupNS, RunNS          Estimate
}
```

Each `lang.Implementation` supplies its **local** cost, excluding evaluation of its input expressions. `SetupNS` is paid once when preparing a plan. The remaining fields describe one program run under the requested environment, including expected invocation counts. `Calls` counts invocations and `ElementOps` counts scalar work inside them.

Keep the metrics separate. Fusion often saves memory traffic, predicate ordering changes invocation counts, and provider execution introduces transfers. A model can estimate time from these counters or use a measured performance curve. Avoid charging the same work through both routes. Total allocated bytes and peak live memory are different quantities.

### 7.4 Matching checked expressions

A physical rule recognizes a connected part of the tree and offers an implementation. Its **inputs** are the expressions that remain to be evaluated below the match.

```go
type Request struct {
    E    Expr
    Env  *Environment
    Want Layout
}

type PlanKey struct {
    StatsKey
    Want Layout
}

type Rule interface {
    Match(p *Planner, q Request) (Offer, bool)
}

type Offer struct {
    Rule   string
    Inputs []Request
    Local  Cost
    Emit   func(inputs []Expr) Expr
}
```

`Want` describes the representation the parent can consume, such as a dense Float array or a scalar value. Code requiring dense storage must request it from its child. Include packing or conversion work in the offer if needed. A rule can decline when the required representation is unavailable.

Index rules by resolved root operation and arity. Within a rule, use ordinary Go destructuring helpers. Reuse the type matcher from code resolution for signature constraints. A local function named `$map` must not match the built-in.

#### Example rule

```go
type FuseScaleShift struct{}

func (FuseScaleShift) Match(p *Planner, q Request) (Offer, bool) {
    inner, add, ok := matchMapRight(q.E, Add)
    if !ok {
        return Offer{}, false
    }
    x, mul, ok := matchMapRight(inner, Mul)
    if !ok || !p.safeToFuse(inner, mul, add) {
        return Offer{}, false
    }
    return p.offer(q, ScaleShiftF64I64, x, mul, add)
}
```

`matchMapRight(e, op)` requires a resolved `MapEach` over a List and a callback of type `partial<operator<op>, _, int>`. It returns the List expression and the original callback expression. It checks slot order even for seemingly commutative operators. It can recognize a reference to a typed partial without inspecting its captured value.

`safeToFuse` checks the change in evaluation order. The original expression finishes the first map before constructing `add`. The fused call constructs `add` before iterating. For the first implementation, require pure, deterministic, total callbacks and callback construction, with no observable effects in the removed traversal. Reject a match if interleaving could change which error appears first.

`p.offer` verifies the exact child signatures, rounding rules, requested output layout and code availability. It builds input requests for `x`, `mul` and `add`, estimates local work and supplies a named kernel recipe for the eventual call. A missing specialization simply removes that candidate.

The same matcher supports three independent rules. Each row describes exactly which inputs the chosen code receives.

| Recognized tree | Code | Inputs left to plan |
|---|---|---|
| `MapEach(xs, mul)` | `Scale` | `xs`, `mul` |
| `MapEach(ys, add)` | `Shift` | `ys`, `add` |
| `MapEach(MapEach(xs, mul), add)` | `ScaleShift` | `xs`, `mul`, `add` |

### 7.5 Choosing between overlapping matches

A child may already have a vector implementation when a parent discovers a larger fusion. Keep matching against the simplified tree until selection finishes. For each request, compare the ordinary one-node implementation with every legal rule rooted there.

```go
type Choice struct {
    Offer    Offer
    Children []*Choice
    Total    Cost
}

func (p *Planner) best(q Request) *Choice {
    key := q.key() // node identity, environment and required layout
    if c, ok := p.Choices[key]; ok {
        return c
    }

    best := p.price(p.baseline(q))
    for _, rule := range p.rulesFor(q.E) {
        offer, ok := rule.Match(p, q)
        if !ok {
            continue
        }
        candidate := p.price(offer)
        if p.better(candidate, best) {
            best = candidate
        }
    }
    p.Choices[key] = best
    return best
}

func (p *Planner) price(o Offer) *Choice {
    c := &Choice{Offer: o, Total: o.Local}
    for _, input := range o.Inputs {
        child := p.best(input)
        c.Children = append(c.Children, child)
        c.Total = c.Total.Plus(child.Total)
    }
    return c
}
```

The baseline preserves the checked local implementation and requests plans for its direct children. For a literal or reference it returns the original leaf. For a conditional it rebuilds a conditional with planned branches. Each branch request carries its expected invocation count. `Plus` adds these already weighted costs without multiplying by branch probabilities again.

The planner accepts only requests with a feasible baseline. Every recursive request descends to a strict subtree, so the search terminates.

The fused offer covers both `MapEach` nodes. Its input requests skip the inner map entirely. Charging the previously selected `Scale` plan as well would count work that the fused code removes.

With a fixed number of rules, bounded pattern depth and one environment and layout per node, planning takes linear time in tree size. More generally, count distinct requests and the offers examined for each. This dynamic program assumes additive costs and a tree. For an explicit `let` binding, charge its producer once and price references as reads. Keep cross-binding fusion out of the first implementation.

#### Decision policy

For a calibrated time model and `R ≥ 1` expected runs, minimize the following estimate.

```text
time per run = RunNS + SetupNS / R
gain         = time before − time after
```

Compare alternatives under the same environment and output requirements. Keep the incumbent on a tie. Visit rules in stable registration order. If either estimate is unknown, retain the baseline unless the pass has a defined comparison using known metrics. For instance, a fusion rule may compare bytes directly when element work, setup and layout costs are known to be equivalent.

### 7.6 Worked estimate

Assume dense eight-byte Float elements, separate fresh output buffers and no other consumer of the intermediate. Both plans read the same callback captures. The following counts cover only the two maps and exclude their common inputs.

| Metric for N elements | Scale then Shift | ScaleShift |
|---|---:|---:|
| Vector code calls | 2 | 1 |
| Element operations | 2N | 2N |
| Payload bytes read | 16N | 8N |
| Payload bytes written | 16N | 8N |
| Payload bytes allocated | 16N | 8N |

For a million elements the fused plan saves **16 MB of logical memory traffic** and **8 MB of allocations**. Cache behavior determines how much physical memory traffic changes.

For illustration, suppose the separate implementations take `100 + 4N` ns per run and the fused code takes `100 + 2N` ns plus 600 ns of one-time setup. These coefficients are invented to show the decision boundary. A real registry would use benchmarks.

| N | Expected runs | Separate, ns/run | Fused, ns/run | Choice |
|---:|---:|---:|---:|---|
| 128 | 1 | 612 | 956 | Separate |
| 300 | 1 | 1,300 | 1,300 | Separate on tie |
| 1,024 | 1 | 4,196 | 2,748 | Fused |
| 128 | 10 | 612 | 416 | Fused |

The break-even size is `300 / R` elements. For a single run, keep the separate code through 300 elements. At 301 elements, the fused plan starts to win under this model.

### 7.7 Assigning execution code

Only winning rewrites invoke `Rule.Select`. It returns a `lang.Implementation`
containing the complete selected function expression. `Rule.Emit` may construct
a custom replacement while preserving type, origin and total metrics. The
planner validates candidate signatures and propagates selection errors. Host
rewrites register named functions through `Registry.WithIntrinsics`;
`code.NamedImplementation` constructs a native candidate when useful.

Func expressions accept the current callable first, then the operation's
ordered arguments. Non-callable forms use null in the first position. Lowering
emits `jel.bind.v1` when a callable view needs a value from the current evaluation.
The returned ordinary function carries no compiler or native binding backlink.

Named intrinsic and constructor applications use `expr.Call` with Str
callees. Func-value lookups and invocation of constructed functions use
the same node with callees that are callable values. Preparation evaluates
declared pure constructors with static inputs, then offers their resulting whole functions to the single
`Provider.Prepare(expression, local)` contract. Providers receive copies of
actual executable expressions and must preserve the function signature. Child
function descriptions are not prepared separately from a selected composite.
Preparation is shared by expression identity across source-location adapters.
Errors and invalid accepted functions prevent publication of the program.

Evaluation keeps frames and `lang.Run` local to each invocation. It evaluates
eager arguments once, left to right, then invokes the prepared function. The
fused implementation reads the two `PartialValue` captures once and applies
the checked multiply and add in order for every element. Both original rounding
points remain observable. No overload search occurs in the loop.

Logical right operands become zero-parameter functions. Filters and projections
receive a one-parameter function whose contextual parameter also binds `$`.
Guards explicitly name a predicate and contain raw reference checks, a fast branch and a fallback.
Both branches participate in traversal and preparation. A location adapter
retains the origin of an absorbed operation when required for diagnostics.

#### Store providers

A provider may offer an equivalent function for the selected expression. It must support the bound operations, capture routing, key alignment and error behavior. Price preparation, transfer and any local conversion. A provider decline during preparation leaves the selected local implementation available. Propagate an execution failure once the provider starts running.

For example, pushing down `lookup($a + $b, "x")` still requires validating the complete supports of both Maps. A mismatch at another key must remain observable.

### 7.8 Invalidation, diagnostics and tests

Rebuilt nodes acquire new `Info` identities. Reuse structural facts for untouched children. Reuse statistics only under the same environment and choices only under the same layout as well. If the registry, model or statistics snapshot changes, start a new planning session. Discard the planner’s caches after emission.

Collect optional elapsed time and row counts per execution site outside the immutable tree. Feed aggregated observations into a future planning snapshot. A measurement of the fused code describes the whole fused region.

For an explanation, record the matched rule, origin, estimates, input assumptions and the reason each alternative won or lost. A compact trace for the example could read as follows.

```text
MapEach   list<float>   items=1024 (provider estimate)   runs=1
  Shift(Scale(x, mul), add)    4196 ns   allocated=16384 B
  ScaleShift(x, mul, add)      2748 ns   allocated=8192 B   selected
  estimated saving             1448 ns   traffic saved=16384 B
```

Compare the planned program with the checked local evaluator for both results and observable errors. Test the plan shape separately so that silently disabling every optimization cannot pass the suite.

| Case | Expected behavior |
|---|---|
| Empty List and unknown length | Exact zero stays distinct from missing statistics |
| Two executions with different captures | Same implementation reads the current values each time |
| Shadowed `$map` or reversed partial slots | The scale-and-shift rule declines |
| A later element fails in the first map and an earlier element fails in the second | Preserve the first map’s error |
| A failing expression in a skipped branch | The branch stays unevaluated |
| Parent fusion competes with a specialized child | Compare both full costs and charge the winning region once |
| Same predicate under different filters | Separate statistics for each population |
| Mixed comparison near 2⁵³ or a Map support mismatch | Preserve the checked result or error under local and provider execution |
| Missing fused code, unknown costs or tied estimates | Retain a valid baseline |

**First implementation.** Start with one simplification pass, baseline selection, two implementations of single maps and the fused rule above. Add an explanation trace before calibrating costs. Benchmark across List sizes and reuse counts, then use those measurements to replace the example coefficients.

## 8. Implementation roadmap

1. Implement core typed values, immutable bindings, Records, Lists, options and predictable navigation.
2. Implement finite Maps, stable key equality, lookup, construction, mapping, filtering and structural equality.
3. Implement fixed named dimension schemas, exact/inner/outer/left/right alignment, explicit broadcasting, grouping and reduction.
4. Add ordering guarantees, coordinate capability contracts, windows and exact natural joins.
5. Unify callable application, composition, slicing, pointwise functions and sampling.
6. Add reified type descriptors, reflection, capability-constrained generics and explicit schema validation.
7. Extend the library with temporal, numerical and approximate matching operations; test all domain policies and type guarantees.
8. Formalize the grammar and conformance suite before promising compatibility or stability.

The implementation sequence is a suggestion, not a commitment. Type representation and key-schema identity need early architectural work even if their full reflective APIs arrive later.

## A. Worked interpreter

This self-contained Go example illustrates parsing, lexical binding, checking and evaluation. It uses a simplified private type model. The runtime packages described above provide the full implementation interfaces.

The source parser and JSON decoder build the same concrete Go nodes. Each node knows how to resolve its references, check its type and evaluate itself. Generics handle the parts that repeat across those passes. The language rules stay in the node methods.

The running example returns the names of users who meet a minimum age.

```jel
.users[.age >= $minimum].name
```

```json
{".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}
```

With users Ada (18), Bo (16) and Cy (25), the result is `["Ada","Cy"]` at a minimum of 18 and `["Cy"]` at 21. The same compiled program handles both inputs.

### A.1 Design and scope

| Stage | Reads | Produces |
|---|---|---|
| Parse or decode | Source tokens or JSON operands | A `Tree` of syntax nodes with source locations |
| Resolve | A tree and a lexical scope | A fresh tree of the same Go types with references bound to symbols |
| Check | Bound nodes and declared types | Inferred types, a comparison implementation and projection decisions |
| Evaluate | A checked `Program` and a fresh frame | A value or an evaluation error |

The parsed tree can be compiled against several environments. Resolution copies each occurrence as it binds names. This combines cloning and binding in one traversal. Checking annotates only the private copy. Evaluation reads the frozen program and keeps all per-run state in frames.

**How to read the code.** The Go blocks in this appendix form one example program in document order. [Section A.9](#a9-running-and-testing-the-example) gives a command to extract it. It implements a small subset of Jel covering references, context, nonnegative decimal literals that fit in `int64`, field access, List filters, projection and `>=`. The surrounding design explains where other Jel forms fit.

The example uses [Go 1.27 generic methods](https://go.dev/doc/go1.27#language) on a concrete `Pair` type. The `Expr` interface has ordinary methods. For Go 1.18 through 1.26, move `Pair.Map` to a package function `mapPair[A, B any](p Pair[A], f func(A) (B, error))` returning `(Pair[B], error)` and change calls from `p.Map(fn)` to `mapPair(p, fn)`.

### A.2 Concrete nodes and reusable operations

A Go type identifies the **shape of an expression**. Its Jel type becomes known during checking. The operands of a comparison can have different Go node types, and the same syntax can be checked against different Jel schemas. For this reason the common interface is simply `Expr`.

```go
package main

import (
    "bytes"
    "encoding/json"
    "fmt"
    "strconv"
    "strings"
    "text/scanner"
    "unicode"
)

type Value = any
type Record map[string]Value
type List []Value

type Type struct {
    name   string
    fields map[string]*Type
    elem   *Type
}

var (
    tInt    = &Type{name: "int"}
    tStr = &Type{name: "str"}
    tBool   = &Type{name: "bool"}
)

func listOf(t *Type) *Type {
    return &Type{name: "list<" + t.name + ">", elem: t}
}

type Expr interface {
    info() *Info
    resolve(Scope) (Expr, error)
    check() (*Type, error)
    eval(*Frame) (Value, error)
}

type Info struct {
    origin string
    typ    *Type
}

func (i *Info) info() *Info { return i }

func at[N Expr](origin string, n N) N {
    n.info().origin = origin
    return n
}

type Int struct {
    Info
    N int64
}

type Ref struct {
    Info
    Name string // Empty means the current context ($).
    sym  *Symbol
}

type Field struct {
    Info
    Base Expr
    Name string
    many bool
}

type Binary struct {
    Info
    Pair[Expr]
    Op   string
    impl BinaryFunc
}

type Filter struct {
    Info
    Base, Predicate Expr
    item *Symbol
}
```

Keep the expression fields and semantic annotations distinguishable. For instance, `Binary.Op` belongs to the source program, while `Binary.impl` depends on the operand types. A JSON writer emits the operator and its two syntax operands. It omits `impl`, symbols, inferred types and locations.

#### Where generics save code

`at` returns the concrete pointer it receives. The same helper initializes a `*Field` or a `*Filter` without forcing the caller to recover the pointer from an interface.

`Pair.Map` runs one fallible operation on two operands, left to right. It stops at the first error. Each pass supplies its own operation and result type.

```go
type Pair[T any] struct {
    Left, Right T
}

func (p Pair[T]) Map[R any](fn func(T) (R, error)) (Pair[R], error) {
    l, err := fn(p.Left)
    if err != nil {
        return Pair[R]{}, err
    }
    r, err := fn(p.Right)
    if err != nil {
        return Pair[R]{}, err
    }
    return Pair[R]{l, r}, nil
}

func field(pos string, base Expr, name string) *Field {
    return at(pos, &Field{Base: base, Name: name})
}

func currentField(pos, name string) *Field {
    return field(pos, at(pos, &Ref{}), name)
}

func binary(pos, op string, args Pair[Expr]) *Binary {
    return at(pos, &Binary{Pair: args, Op: op})
}

func filter(pos string, args Pair[Expr]) *Filter {
    return at(pos, &Filter{Base: args.Left, Predicate: args.Right})
}
```

| Use of `Pair.Map` | Input | Output |
|---|---|---|
| Decode two JSON operands | `Pair[wire]` | `Pair[Expr]` |
| Resolve a comparison | `Pair[Expr]` | `Pair[Expr]` with bound references |
| Check its operands | `Pair[Expr]` | `Pair[*Type]` |
| Evaluate its operands | `Pair[Expr]` | `Pair[Value]` |

A filter’s second child needs a different scope and runs once per member. The decoder can reuse `Pair.Map` for its operands. The resolver and evaluator must handle the children separately.

### A.3 Constructing nodes from source

The example uses `text/scanner` for tokenization and a small recursive-descent grammar. Field access and filtering bind more tightly than the comparison. A full Pratt parser can use the same constructors in its prefix and continuation handlers.

```text
expr  = path [ ">=" path ]
path  = atom { "." identifier | "[" expr "]" }
atom  = "." identifier | "$" [ identifier ] | integer | "(" expr ")"
```

The full parser turns a bare name into a builtin `Ref`. This reduced example
implements explicit context paths and lexical references only: `.age`
selects the current item, and `$minimum` is lexical. It rejects bare
builtin names rather than treating them as input fields. The parser needs no
knowledge of the user's schema.

```go
type Tree struct{ root Expr }

type parser struct {
    s   scanner.Scanner
    tok rune
    err error
}

func (p *parser) next() { p.tok = p.s.Scan() }

func (p *parser) pos() string {
    return fmt.Sprintf("%d:%d", p.s.Line, p.s.Column)
}

func Parse(src string) (*Tree, error) {
    p := new(parser)
    p.s.Init(strings.NewReader(src))
    p.s.Mode = scanner.ScanIdents | scanner.ScanInts
    p.s.Error = func(s *scanner.Scanner, msg string) {
        if p.err == nil {
            p.err = fmt.Errorf("%s: %s", p.pos(), msg)
        }
    }
    p.next()
    root, err := p.expr()
    if p.err != nil {
        return nil, p.err
    }
    if err != nil {
        return nil, err
    }
    if p.tok != scanner.EOF {
        return nil, fmt.Errorf("%s: unexpected %q", p.pos(), p.s.TokenText())
    }
    return &Tree{root}, nil
}

func (p *parser) expr() (Expr, error) {
    left, err := p.path()
    if err != nil || p.tok != '>' || p.s.Peek() != '=' {
        return left, err
    }
    pos := p.pos()
    p.next() // =
    p.next() // first token of the right operand
    right, err := p.path()
    if err != nil {
        return nil, err
    }
    return binary(pos, ">=", Pair[Expr]{left, right}), nil
}
```

#### Building the path

Start with one atom. Each suffix wraps the tree built so far. A bracket opens a nested expression, so the comparison belongs to the predicate and `.name` applies to the complete filter.

```go
func (p *parser) path() (Expr, error) {
    pos, text := p.pos(), p.s.TokenText()
    var x Expr
    switch p.tok {
    case scanner.Ident:
        return nil, fmt.Errorf("%s: builtin %q is outside this reduced example", pos, text)
    case '.':
        p.next()
        if p.tok != scanner.Ident {
            return nil, fmt.Errorf("%s: expected field", p.pos())
        }
        x = currentField(pos, p.s.TokenText())
        p.next()
    case '$':
        p.next()
        name := ""
        if p.tok == scanner.Ident {
            name = p.s.TokenText()
            p.next()
        }
        x = at(pos, &Ref{Name: name})
    case scanner.Int:
        n, err := strconv.ParseInt(text, 10, 64)
        if err != nil {
            return nil, fmt.Errorf("%s: %w", pos, err)
        }
        x = at(pos, &Int{N: n})
        p.next()
    case '(':
        p.next()
        inner, err := p.expr()
        if err != nil {
            return nil, err
        }
        if p.tok != ')' {
            return nil, fmt.Errorf("%s: expected )", p.pos())
        }
        x = inner
        p.next()
    default:
        return nil, fmt.Errorf("%s: expected expression", pos)
    }
    for {
        pos = p.pos()
        switch p.tok {
        case '.':
            p.next()
            if p.tok != scanner.Ident {
                return nil, fmt.Errorf("%s: expected field", p.pos())
            }
            x = field(pos, x, p.s.TokenText())
            p.next()
        case '[':
            p.next()
            pred, err := p.expr()
            if err != nil {
                return nil, err
            }
            if p.tok != ']' {
                return nil, fmt.Errorf("%s: expected ]", p.pos())
            }
            x = filter(pos, Pair[Expr]{x, pred})
            p.next()
        default:
            return x, nil
        }
    }
}
```

### A.4 Constructing the same nodes from JSON

The JSON reader dispatches on the single operator key. It checks arity and payload shape before constructing the node. It reads a field label as a string and a base as an expression, even when both occur in the same JSON array.

| Jel | JSON | Constructor result |
|---|---|---|
| `.age` | `{".":"age"}` | `Field(Ref(""), "age")` |
| `$minimum` | `{"$":"minimum"}` | `Ref("minimum")` |
| `$` | `{"$":null}` | `Ref("")` |
| `age >= 18` | `{">=":[{".":"age"},18]}` | `Binary(">=", Field(Ref(""), "age"), Int(18))` |
| `.users[.active]` | `{"[]":[{".":"users"},{".":"active"}]}` | `Filter(currentField("users"), currentField("active"))` |

A `wire` value carries a raw JSON fragment and its diagnostic path. The decoder reads the operator key as a token so that a second key, including a duplicate, cannot overwrite the first. The initial `json.Valid` check covers the entire document. Each nested fragment then comes from a validated payload.

```go
type wire struct {
    raw  json.RawMessage
    path string
}

func DecodeJSON(data []byte) (*Tree, error) {
    if !json.Valid(data) {
        return nil, fmt.Errorf("invalid JSON")
    }
    root, err := decode(wire{data, "#"})
    if err != nil {
        return nil, err
    }
    return &Tree{root}, nil
}

func ident(s string) bool {
    for i, r := range s {
        if r != '_' && !unicode.IsLetter(r) && !(i > 0 && unicode.IsDigit(r)) {
            return false
        }
    }
    return s != ""
}
```

#### Reading an operator

A compact path may have several labels. Decode the first operand once, then wrap it in a `Field` for every subsequent label. For `[]` and `>=`, both payload elements are expressions.

```go
func decode(w wire) (Expr, error) {
    raw := bytes.TrimSpace(w.raw)
    pos := w.path
    if len(raw) == 0 {
        return nil, fmt.Errorf("%s: missing expression", pos)
    }
    if raw[0] != '{' {
        n, err := strconv.ParseInt(string(raw), 10, 64)
        if err != nil || n < 0 || raw[0] == '-' {
            return nil, fmt.Errorf("%s: expected operator or nonnegative integer literal", pos)
        }
        return at(pos, &Int{N: n}), nil
    }

    d := json.NewDecoder(bytes.NewReader(raw))
    if _, err := d.Token(); err != nil {
        return nil, err
    }
    key, err := d.Token()
    op, ok := key.(string)
    if err != nil || !ok {
        return nil, fmt.Errorf("%s: expected operator key", pos)
    }
    var payload json.RawMessage
    if err := d.Decode(&payload); err != nil {
        return nil, err
    }
    if d.More() {
        return nil, fmt.Errorf("%s: expected exactly one key", pos)
    }
    pos += "/" + op

    var name string
    if op == "$" {
        if string(payload) == "null" {
            return at(pos, &Ref{}), nil
        }
        if json.Unmarshal(payload, &name) != nil || !ident(name) {
            return nil, fmt.Errorf("%s: invalid variable name", pos)
        }
        return at(pos, &Ref{Name: name}), nil
    }
    if op == "." && json.Unmarshal(payload, &name) == nil && ident(name) {
        return currentField(pos, name), nil
    }

    var args []json.RawMessage
    if json.Unmarshal(payload, &args) != nil || len(args) < 2 {
        return nil, fmt.Errorf("%s: expected at least two operands", pos)
    }
    if op == "." {
        base, err := decode(wire{args[0], pos + "/0"})
        if err != nil {
            return nil, err
        }
        for i, rawName := range args[1:] {
            loc := fmt.Sprintf("%s/%d", pos, i+1)
            var label string
            if json.Unmarshal(rawName, &label) != nil || !ident(label) {
                return nil, fmt.Errorf("%s: expected field name", loc)
            }
            base = field(loc, base, label)
        }
        return base, nil
    }
    if (op != "[]" && op != ">=") || len(args) != 2 {
        return nil, fmt.Errorf("%s: unsupported operator or wrong arity", pos)
    }
    inputs := Pair[wire]{wire{args[0], pos + "/0"}, wire{args[1], pos + "/1"}}
    operands, err := inputs.Map(decode)
    if err != nil {
        return nil, err
    }
    if op == "[]" {
        return filter(pos, operands), nil
    }
    return binary(pos, op, operands), nil
}
```

Both readers now produce the following shape. The empty reference name represents `$`. The two empty references will bind to different symbols.

```text
Field(
  Filter(
    Field(Ref(""), "users"),
    Binary(">=", Field(Ref(""), "age"), Ref("minimum"))
  ),
  "name"
)
```

The full JSON grammar also accepts ordinary Records, Lists, other literals and special forms. Add its object classification rule **before** dispatching on a single reserved key. Under `literal`, construct constant data recursively without dispatching on any operator. Under `record`, interpret the field values as expressions. The [public JSON syntax](jel.md#17-public-syntax-tree-in-json) defines those forms.

### A.5 Name resolution

A symbol represents a declaration. Each reference points to that symbol. Its runtime value lives in an evaluation frame. The root scope provides the input context and external names, and a filter introduces a new context only for its predicate.

| Occurrence | Binding | Type in this example |
|---|---|---|
| Implicit `$` in `users` | Root context | `Root` |
| Current `$` in `.age` | Filter item | `User` |
| `$minimum` | External symbol | `int` |
| `name` after the filter | Field label on the filtered result | Projected to `list<str>` |

The resolver handles lexical names and context references. It leaves Record field lookup to the checker, which knows the base type.

```go
type Symbol struct {
    name string
    typ  *Type
}

type Scope struct {
    current *Symbol
    names   map[string]*Symbol
}

func (n *Int) resolve(s Scope) (Expr, error) {
    return at(n.origin, &Int{N: n.N}), nil
}

func (n *Ref) resolve(s Scope) (Expr, error) {
    sym := s.current
    if n.Name != "" {
        sym = s.names[n.Name]
    }
    if sym == nil {
        return nil, fmt.Errorf("%s: undefined $%s", n.origin, n.Name)
    }
    return at(n.origin, &Ref{Name: n.Name, sym: sym}), nil
}

func (n *Field) resolve(s Scope) (Expr, error) {
    base, err := n.Base.resolve(s)
    if err != nil {
        return nil, err
    }
    return field(n.origin, base, n.Name), nil
}

func (n *Binary) resolve(s Scope) (Expr, error) {
    pair, err := n.Pair.Map(func(e Expr) (Expr, error) {
        return e.resolve(s)
    })
    if err != nil {
        return nil, err
    }
    return binary(n.origin, n.Op, pair), nil
}

func (n *Filter) resolve(s Scope) (Expr, error) {
    base, err := n.Base.resolve(s)
    if err != nil {
        return nil, err
    }
    item := &Symbol{name: "$"}
    s.current = item // Scope is a local copy. The external name map is read-only.
    pred, err := n.Predicate.resolve(s)
    if err != nil {
        return nil, err
    }
    out := filter(n.origin, Pair[Expr]{base, pred})
    out.item = item
    return out, nil
}
```

The new item symbol has no type yet. The checker must first discover the element type of the filter's input. When adding blocks or functions, create a child lexical scope for local declarations instead of writing to a shared name map.

### A.6 Type checking and operator selection

The checker traverses the bound tree and stores the result type on each node. A filter checks its input before assigning the item type and checking the predicate. A field projection inspects at most one collection layer.

The scalar adapter converts a typed Go comparison into a common runtime function. Go checks the native function signature. Jel chooses the overload using its own type descriptors. The same Go representation could later support several nominal Jel types.

```go
type BinaryFunc func(Value, Value) (Value, error)

func adapt[A, B, R any](fn func(A, B) R) BinaryFunc {
    return func(x, y Value) (Value, error) {
        a, okA := x.(A)
        b, okB := y.(B)
        if !okA || !okB {
            return nil, fmt.Errorf("unexpected operand representations %T and %T", x, y)
        }
        return fn(a, b), nil
    }
}

func check(e Expr) (*Type, error) {
    t, err := e.check()
    if err != nil {
        return nil, err
    }
    e.info().typ = t
    return t, nil
}

func (n *Int) check() (*Type, error) { return tInt, nil }

func (n *Ref) check() (*Type, error) {
    if n.sym.typ == nil {
        return nil, fmt.Errorf("%s: missing type for %s", n.origin, n.sym.name)
    }
    return n.sym.typ, nil
}

func (n *Field) check() (*Type, error) {
    base, err := check(n.Base)
    if err != nil {
        return nil, err
    }
    n.many = base.elem != nil
    if n.many {
        base = base.elem
    }
    result := base.fields[n.Name]
    if result == nil {
        return nil, fmt.Errorf("%s: %s has no field %q", n.origin, base.name, n.Name)
    }
    if n.many {
        return listOf(result), nil
    }
    return result, nil
}
```

#### Choosing the comparison

The comparison passes the same check function to both children. The filter below it uses a different sequence because the predicate depends on the type of the input.

```go
func (n *Binary) check() (*Type, error) {
    args, err := n.Pair.Map(check)
    if err != nil {
        return nil, err
    }
    switch {
    case n.Op == ">=" && args.Left == tInt && args.Right == tInt:
        n.impl = adapt(func(a, b int64) bool { return a >= b })
    case n.Op == ">=" && args.Left == tStr && args.Right == tStr:
        n.impl = adapt(func(a, b string) bool { return a >= b })
    default:
        return nil, fmt.Errorf("%s: unsupported %s %s %s",
            n.origin, args.Left.name, n.Op, args.Right.name)
    }
    return tBool, nil
}

func (n *Filter) check() (*Type, error) {
    base, err := check(n.Base)
    if err != nil {
        return nil, err
    }
    if base.elem == nil {
        return nil, fmt.Errorf("%s: filter requires a list", n.origin)
    }
    n.item.typ = base.elem
    pred, err := check(n.Predicate)
    if err != nil {
        return nil, err
    }
    if pred != tBool {
        return nil, fmt.Errorf("%s: predicate must be bool, got %s",
            n.Predicate.info().origin, pred.name)
    }
    return base, nil
}
```

The result of checking `.users[.age >= $minimum].name` is `list<str>` even for an empty input. Only the three shared primitive descriptors use pointer identity for equality in this example. A general checker needs structural equality for composite types and declared identity for nominal types.

### A.7 Evaluation

A frame associates a symbol with a value for one invocation. The filter extends the frame for each item. A reference walks outward by symbol identity, so a nested filter cannot accidentally capture an unrelated variable with the same spelling.

```go
type Frame struct {
    parent *Frame
    sym    *Symbol
    value  Value
}

func (n *Int) eval(f *Frame) (Value, error) { return n.N, nil }

func (n *Ref) eval(f *Frame) (Value, error) {
    for f != nil {
        if f.sym == n.sym {
            return f.value, nil
        }
        f = f.parent
    }
    return nil, fmt.Errorf("%s: no value for $%s", n.origin, n.Name)
}

func (n *Field) eval(f *Frame) (Value, error) {
    base, err := n.Base.eval(f)
    if err != nil {
        return nil, err
    }
    get := func(v Value) (Value, error) {
        r, ok := v.(Record)
        if !ok {
            return nil, fmt.Errorf("%s: expected record, got %T", n.origin, v)
        }
        x, found := r[n.Name]
        if !found {
            return nil, fmt.Errorf("%s: missing field %q", n.origin, n.Name)
        }
        return x, nil
    }
    if !n.many {
        return get(base)
    }
    items, ok := base.(List)
    if !ok {
        return nil, fmt.Errorf("%s: expected list, got %T", n.origin, base)
    }
    out := make(List, len(items))
    for i, item := range items {
        out[i], err = get(item)
        if err != nil {
            return nil, err
        }
    }
    return out, nil
}
```

#### Evaluating the predicate

With a minimum of 18, the Ada frame binds the item symbol to Ada’s Record. The age reference reads 18 from that frame, while the minimum reference finds 18 in the enclosing frame. The comparison succeeds and the filter appends the original Record.

```go
func (n *Binary) eval(f *Frame) (Value, error) {
    args, err := n.Pair.Map(func(e Expr) (Value, error) {
        return e.eval(f)
    })
    if err != nil {
        return nil, err
    }
    return n.impl(args.Left, args.Right)
}

func (n *Filter) eval(f *Frame) (Value, error) {
    base, err := n.Base.eval(f)
    if err != nil {
        return nil, err
    }
    items, ok := base.(List)
    if !ok {
        return nil, fmt.Errorf("%s: expected list, got %T", n.origin, base)
    }
    out := make(List, 0, len(items))
    for _, item := range items {
        inner := &Frame{parent: f, sym: n.item, value: item}
        result, err := n.Predicate.eval(inner)
        if err != nil {
            return nil, err
        }
        keep, ok := result.(bool)
        if !ok {
            return nil, fmt.Errorf("%s: predicate returned %T", n.origin, result)
        }
        if keep {
            out = append(out, item)
        }
    }
    return out, nil
}
```

`Pair.Map` is appropriate for the eager comparison. Short-circuit operators must decide whether to visit the right operand after evaluating the left one. Keep that decision in a separate logical node.

### A.8 Public lifecycle and example driver

`Tree.Compile` returns a program only after resolution and checking succeed. A failed compilation discards the private copy. `Program.Eval` creates fresh bindings on every call. This example treats every declared external variable as a required input. The host supplies immutable schemas and values that match their declarations. A production JSON input boundary should validate data against that schema before evaluation.

```go
type Program struct {
    root  Expr
    scope Scope
}

func (t *Tree) Compile(input *Type, names map[string]*Type) (*Program, error) {
    s := Scope{
        current: &Symbol{name: "$", typ: input},
        names:   make(map[string]*Symbol),
    }
    for name, typ := range names {
        s.names[name] = &Symbol{name: name, typ: typ}
    }
    root, err := t.root.resolve(s)
    if err != nil {
        return nil, err
    }
    if _, err := check(root); err != nil {
        return nil, err
    }
    return &Program{root, s}, nil
}

func (p *Program) Type() *Type { return p.root.info().typ }

func (p *Program) Eval(input Value, vars Record) (Value, error) {
    f := &Frame{sym: p.scope.current, value: input}
    for name, sym := range p.scope.names {
        v, ok := vars[name]
        if !ok {
            return nil, fmt.Errorf("missing value for $%s", name)
        }
        f = &Frame{parent: f, sym: sym, value: v}
    }
    return p.root.eval(f)
}
```

#### Running both readers against the same data

The example driver uses `must` to stop on an unexpected error. Parser, checker and evaluator methods return errors to their caller.

```go
func must[T any](v T, err error) T {
    if err != nil {
        panic(err)
    }
    return v
}

func main() {
    src := ".users[.age >= $minimum].name"
    data := `{".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}`
    source := must(Parse(src))
    decoded := must(DecodeJSON([]byte(data)))

    user := &Type{name: "User", fields: map[string]*Type{
        "age": tInt, "name": tStr,
    }}
    root := &Type{name: "Root", fields: map[string]*Type{
        "users": listOf(user),
    }}
    names := map[string]*Type{"minimum": tInt}
    input := Record{"users": List{
        Record{"name": "Ada", "age": int64(18)},
        Record{"name": "Bo", "age": int64(16)},
        Record{"name": "Cy", "age": int64(25)},
    }}

    want := []string{`["Ada","Cy"]`, `["Cy"]`, `[]`}
    for _, tree := range []*Tree{source, decoded} {
        program := must(tree.Compile(root, names))
        if program.Type().name != "list<str>" {
            panic("unexpected result type")
        }
        fmt.Println(program.Type().name)
        for i, minimum := range []int64{18, 21, 30} {
            result := must(program.Eval(input, Record{"minimum": minimum}))
            got := string(must(json.Marshal(result)))
            if got != want[i] {
                panic(fmt.Sprintf("minimum %d: got %s, want %s", minimum, got, want[i]))
            }
            fmt.Println(minimum, got)
        }
    }
}
```

### A.9 Running and testing the example

The extracted example compiles and produces the expected output with Go 1.27. Its driver checks that the source parser and JSON decoder produce the same output type and values.

From the directory containing `impl.md`, extract only this appendix's Go blocks into a temporary directory. The program uses only the Go standard library.

```sh
workdir=$(mktemp -d)
awk '/^## A[.] Worked interpreter$/ { example=1; next } example && /^```go$/ { emit=1; next } /^```$/ { emit=0 } emit' impl.md > "$workdir/main.go"
go run "$workdir/main.go"
```

The driver checks the output type and compares each result with the expected JSON. A successful run should print the following lines, first for the source parser and then for the JSON decoder.

```text
list<str>
18 ["Ada","Cy"]
21 ["Cy"]
30 []
list<str>
18 ["Ada","Cy"]
21 ["Cy"]
30 []
```

The three thresholds exercise the inclusive comparison, preservation of a singleton List and preservation of an empty List. They also reveal accidental reuse of a previous evaluation's bindings.

#### Additional cases for a conformance suite

| Case | Expected behavior |
|---|---|
| Parse `.users[.age >= 18].name` and decode the corresponding JSON with the number `18` | Both select Ada and Cy without an external variable. |
| Decode `{">=":[1]}` | Reject the missing operand during decoding. |
| Decode `{"$":"x","$":"y"}` | Reject the duplicate key before binding. |
| Compile the running example without declaring `minimum` | Resolution reports an undefined variable. |
| Declare `minimum` as `str` | Checking rejects `int >= str`. |
| Compile `.users[.age].name` | Checking rejects an integer predicate. |
| Compile `.users[.age >= $minimum].missing` | Checking reports an unknown field on `User`. |
| Declare `minimum` but omit its runtime value | Evaluation reports the missing input. |
| Compile twice from the same tree with different declarations | A failed second compilation leaves the first program usable. |

When the encoder is added, compare canonical JSON from both readers before and after compilation. Equality should ignore source coordinates and semantic annotations. This catches structural differences that identical sample results might hide.

### A.10 Extending the implementation

| Feature | Reusable mechanism | Rule specific to Jel |
|---|---|---|
| Calls and List literals | A fallible `List[T].map` analogous to `Pair.Map` | Preserve argument order and check callable signatures. A named call and general application construct the same `Call`. |
| Blocks and functions | A typed parameter or binding list | Introduce names in lexical order. Capture frames for closures. |
| Map literals | A list of key and value pairs | Check key capabilities and report collisions using Jel key equality. |
| Projection on Maps | A projection strategy selected by the checker | Retain keys and traversal guarantees when transforming values. |
| Arithmetic on Maps | Adapt scalar implementations and select a lifting strategy | Validate compatible key schemas statically. Check exact support at evaluation time. |
| Pipelines | An ordered list of call stages | Account for the incoming argument before checking each stage's arity. |
| Type expressions | A separate syntax family for types | Resolve nominal identities before choosing overloads. |

Keep node methods together by family in one Go package. A practical first split is `expr.go`, `parse.go`, `decode.go`, `reference.go`, `navigation.go`, `operator.go` and `program.go`. Move native type descriptors and host integration into supporting packages when their APIs settle.

The key ownership rule is simple. **The tree owns syntax, the program owns checked symbols and operations, and each evaluation owns its frames.** That separation keeps the same node definitions useful for two input formats, repeated compilation and concurrent execution.

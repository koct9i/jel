# Jel intrinsic registry

`github.com/koct9i/jel/code` owns native declarations, signature matching,
implementation choices and the adapter that emits executable
[expressions](../expr/README.md). It implements the shared
[language contracts](../lang/README.md). The caller supplies a registry to
[plan](../plan/README.md); [exec](../exec/README.md) prepares and evaluates the
resulting expression without importing this package.

Intrinsic bodies live in subpackages:

| Package | Implementations |
| --- | --- |
| `code/scalar` | Checked arithmetic, comparisons, unary operations and short circuits |
| `code/collection` | Traversal, projection, alignment, map/reduce and fused kernels |
| `code/call` | Application, partial routing and composition constructors |
| `code/value` | Checked casts, Opt construction and calls, reflection, Tuple access and guard predicates |

These subpackages depend on language contracts, types and storage. They import
neither the registry nor the executor. Their builders receive checked schemas,
plain child functions and immutable parameters.

```go
fn, err := code.Lookup(lang.OpMul, types.ListOf(types.IntType), types.IntType)
if err != nil {
    return err
}
scale, err := exec.New(fn)
if err != nil {
    return err
}
result, err := scale.Eval(ctx, types.List{int64(2), int64(3)}, int64(10))
if err != nil {
    return err
}
fmt.Println(result) // [20 30]
```

`Lookup` and `Registry.Lookup` return a prepared `lang.FuncValue`. They support
unary, binary and higher-arity builtins, including `describe`, `signature` and
`zipWith`. `LookupField` returns a function for a Record field or one-layer
collection projection. `exec.New` invokes these functions; `exec.LookupWith`
combines lookup through a supplied registry with executor construction.

Operations use `lang.Op`, a pointer to an immutable `types.OperatorType`.
Registry tables use `map[lang.Op]code.Operation`. Aliases reuse the declared
pointer. Separately declared operators remain distinct even when their names
match. Name and complete function signature identify a serialized intrinsic;
duplicate keys are rejected.

Callers supply values conforming to the selected schemas. Validate external
values with `Type.Validate`. Kernels accept [stored values](../store/README.md)
and pass the invocation context to reads and callbacks. For contextual lookup,
`OpFilter` and `OpProject` take a collection schema and callback result schema;
the second runtime operand is `func(any) (any, error)`. Logical lookup accepts
a right Bool or a deferred `func() (any, error)`.

## Binary code

`Binding` is an immutable registry-local resolution result. It records the
callable, ordered `Args`, `Result`, intrinsic `Name`, diagnostic `Form`, children,
routing, laws and local cost facts. A single `Apply` function handles invocation.
`Child()` returns the first child when present. `Clone()` makes an inspection
copy. `Func()` and `View(target, signature)` detach ordinary `lang.FuncValue`
values without retaining the binding graph.

```go
host := types.Nominal("Host", types.StrType)
latency := types.MapOf(host, types.DurationType)
binding, err := (code.Registry{}).Resolve(lang.OpMul, latency, types.IntType)
if err != nil {
    return err
}
fmt.Println(binding.Name, binding.Form, binding.Child().Form)
// jel.code.map.left.v1 map.left native
```

`Registry.Resolve` creates a fresh checker. Reuse `Registry.Checker()` to share
resolution caches within one compilation. Binary resolution tries exact native
declarations, then semantic rules, then permitted lifting. Errors stop resolution;
multiple matches in the winning tier are ambiguous. `ResolveAs` also checks the
required result, including on cache hits. No input values enter these caches.

`LiftExact` permits one List or Map layer. Broadcast preserves List positions or
Map keys and evaluates the scalar operand once. Two Lists require equal lengths;
two Maps require equal key schemas and complete key supports. The child resolves
with further lifting disabled. Numeric promotion and checked arithmetic stay in
the scalar declarations, independently of collection traversal.

## Adding operations

`Builtins()` returns fresh declarations. `NewRegistry` snapshots the table and
rejects duplicate input signatures for an operator, even if results differ.
A zero-value registry uses the builtins.

```go
label := types.StrNative.Nominal("Label")
ops := code.Builtins()
add := ops[lang.OpAdd]
add.Overloads = append(add.Overloads, code.Binary(label, types.StrNative, label,
    func(name, suffix string) string { return name + suffix }))
ops[lang.OpAdd] = add
registry, err := code.NewRegistry(ops)
if err != nil {
    return err
}
fn, err := registry.Lookup(lang.OpAdd, label.Type(), types.StrType)
```

`Overload`, `BinaryFunc`, `Binary` and `BinaryE` are native declaration adapters.
`Native(op, form, overload)` converts one binary declaration to a `Binding`;
its intrinsic name is always `op.Name()`. `Arithmetic` expands the four ordered
Int/Float signatures. `Scale` expands both operand orders for distinct types
with symmetric semantics. Their `E` variants accept fallible functions.

### Declaring rules

Pass `CallRule` values after the operation table to `NewRegistry`. Each rule
has a name, explicit tier, callable and ordered argument patterns, optional
call constraints, and a builder receiving resolved children in constraint order.
Use pattern constructors from `lang`, such as `Exact`, `OperatorPattern`, `Var`,
`Any`, `Blank`, `List` and `Map`. Repeated variables require semantic type equality,
including nominal identity. Only `Blank()` matches a partial's empty slot;
`Exact(types.AnyType)` matches the actual Jel type `any`.

The checker tries exact, structural, generic and explicit dynamic tiers in order.
Constraints wait for known input types and can bind variables through child
results. Cycles and constraints without enough input types are errors. A winning
builder supplies an explicit intrinsic `Name`. `Form` describes the choice in
traces and inspection; it does not identify a callable for loading.

### Choosing an implementation

A rule may offer equivalent `Implementation` alternatives with explicit names,
argument patterns, local `Metrics` and builders. Builders receive an inspection
copy of the semantic binding and must preserve its signature and behavior.
Applicable alternatives must have distinct intrinsic names, including from the
baseline. Cost cannot resolve semantic ambiguity.

`Checker.Resolve` returns the semantic baseline. `Checker.Candidates` includes
that baseline and matching alternatives in declaration order. The planner chooses
per occurrence. `MapEach` offers `ScaleList` and `ShiftList`; `Reduce` offers
`SumInt` and `ProductInt`. Fusion also requires proven semantic properties and
native provenance; estimates never establish safety.

`Registry.NewChecker(resolver)` implements `lang.Checker`. It emits
`lang.Implementation` records containing complete function expressions and local
cost facts. Native binding caches and fusion provenance remain private to this
session. `lang.FuncValue` contains no checker or native binding backlink.

## Intrinsics

`Registry.Intrinsics()` exposes a finite immutable Map keyed by
`{name: str, signature: type}`. Values have heterogeneous schema `any`, with an
exact function descriptor on each entry. Native overload names come directly
from `op.Name()`, for example `Add`.

`WithIntrinsics(lang.Intrinsic{...})` returns a registry with additional concrete
entries. It rejects empty names, invalid signatures, missing implementations
and duplicate keys. `WithFamilies(code.Family{Name: ..., Bind: ...})` registers
an explicit binder for a name whose concrete signatures are derived from types.
`BindIntrinsic(name, signature)` first checks concrete entries, then that name's
family, validating its result. Names are never parsed to discover constructors.

Jel exposes the concrete Map as `intr`. `require(intr, key)` is strict lookup;
`intr(key)` and `lookup(intr, key)` return Opts. A literal signature key
refines the result to its exact function type. Source `"Add"(1, 2)` selects by
static argument types. An optional leading result type selects the complete
signature: `"Add"(type<int>, 1, 2)`. The selector is not passed to the function.

Parameterized implementations use explicit named constructor families:

| Constructor | Inputs |
| --- | --- |
| `jel.code.operator.v1` | Native function |
| `jel.code.list.left.v1`, `jel.code.map.zipExact.v1` | Selected element kernel |
| `jel.code.partial.v1` | Selected target kernel |
| `jel.code.MapEach.v1` | Callback kernel |
| `jel.code.ScaleList.v1`, `jel.code.ShiftList.v1` | Scalar kernel |
| `jel.code.Reduce.v1`, `jel.code.SumInt.v1` | Reduction kernel |
| `jel.code.ScaleShift.v1`, `jel.code.list.compare.v1` | Two scalar functions and inner origin |
| `jel.code.field.v1` | Field label |
| `jel.bind.v1` | Unbound kernel and callable value |
| `jel.at.v1` | Source origin and kernel function |
| `jel.code.checked.v1` | Kernel whose result must satisfy the output descriptor |

Set `Intrinsic.Factory: true` for a pure constructor returning a Func. It may
compose supplied child functions and immutable specialization data. It must not
invoke children or read runtime inputs. Planning records its expression and
concrete contract; `exec.Prepare` evaluates static constructors once and offers
selected functions to `lang.Provider`. Evaluation invokes the prepared functions.

Custom rules and rewrites register every emitted intrinsic or family explicitly.
Generated calls retain result selectors, child function expressions and immutable
parameters. Loading binds the same names and signatures without cost selection
or a serialized Go function. `Cast`, `Opt`, `TypeOf`, `TupleAt` and guard predicates
are ordinary parameterized kernels. Casts validate compatible narrowing and wrap
optional payloads at runtime;
Tuple access checks the index and selected element type. The
`jel.guard.nativeInt.v1` predicate inspects raw bindings without fetching stored
scalars. Its representation-specific logic lives in `code/value`.

`code/value` selects a conversion without evaluating data. Equal or assignable
representations are preserved; compatible narrowing validates the result, and
Opt construction can wrap a compatible payload. Native structural values are
validated recursively, while stored collection checks use their schemas without
enumeration. These checks do not convert individual container elements. Numeric
and Str coercions require an explicit `Cast` registration. The compiler supplies
expected types and callable views before selecting a runtime conversion; it
does not execute it. See the [conversion rules](../jel.md#135-operators-and-conversion).

`Opt` implements the inferred `opt(value)` constructor using the same conversion
rules as `opt<T>(value)`. `jel.code.opt.call.v1` constructs a function whose first
parameter is the Opt receiver; no default strictly unwraps, while one supplied
value is the fallback. Source defaults are lazy: the compiler emits a binding
and `jel.guard.optPresent.v1` around strict unwrapping and the fallback expression.
The kernel registry accepts ordinary evaluated arguments from native callers.

# Jel intrinsic registry

`github.com/koct9i/jel/code` owns the native registry, operation declarations,
signature matching and the adapter that emits executable `expr` nodes.
Supply `code.Registry{}` when creating an expression compiler. The registry
binds immutable kernels; [exec](../exec/README.md) provides the evaluation API.
Both use the shared contracts in [lang](../lang/README.md).

Intrinsic implementations live in subpackages:

| Package | Implementations |
| --- | --- |
| `code/scalar` | Checked arithmetic, comparisons, unary operations and short circuits |
| `code/collection` | List and Map traversal, projection, alignment, map/reduce and fused kernels |
| `code/call` | Function application, partial routing and composition constructors |
| `code/value` | Checked casts, type reflection and Tuple access |

The subpackages depend on shared language contracts, runtime types and storage.
They do not import the registry or executor. The registry supplies checked
schemas and child functions to their builders. Execution consumes the resulting
`lang.FuncValue` without selecting an overload during evaluation.

```go
kernel, err := code.Lookup(lang.OpMul, types.ListOf(types.IntType), types.IntType)
if err != nil {
    return err
}
scale, err := exec.New(kernel.Func())
if err != nil {
    return err
}
result, err := scale.Eval(ctx, types.List{int64(2), int64(3)}, int64(10))
if err != nil {
    return err
}
fmt.Println(result) // [20 30]
```

`code.Op` aliases `lang.Op`, a pointer to `types.OperatorType`. Operation tables
use `map[code.Op]code.Operation`; `Resolve`, `Lookup` and operator patterns take
descriptors. Registry and rule indexes use descriptor pointers directly. Aliases reuse the
same descriptor; a different declaration with the same name is a different
operator. Duplicate intrinsic name/signature keys are rejected.

`Lookup` checks the schemas and binds an implementation. For example,
unary and binary `-` differ by arity. The two operand types distinguish
scalar subtraction, broadcasting on either side, positional subtraction
of two Lists and subtraction of two Maps by key.
Mixed Int and Float arithmetic returns Float in either operand order.
Mixed comparisons return Bool and preserve the integer's precision.
See the [operator list](../plan/README.md#operators) for supported types.

Callers supply values that conform to the lookup schemas. Validate external
input with `Type.Validate` at the application boundary. The executor accepts
[stored values](../store/README.md) and passes its context to readers.
The following table describes the operands supplied to that executor.

| Operation | Lookup | Arguments to `Eval` after the context |
| --- | --- | --- |
| Arithmetic, comparison, `not` | `Lookup(op, operandTypes...)` | Operand values in source order |
| `and`, `or` | `Lookup(op, types.BoolType, types.BoolType)` | Left value and either a right value or a deferred `func() (any, error)` |
| Field | `LookupField(baseType, name)` | Record or collection of Records |
| Filter | `Lookup(lang.OpFilter, baseType, types.BoolType)` | Collection and a predicate of type `func(any) (any, error)` returning a Bool |
| Projection | `Lookup(lang.OpProject, baseType, bodyType)` | Collection and a `func(any) (any, error)` returning a value of `bodyType` |

`ItemType` gives the schema of the callback argument. A filter retains the
original items that pass its predicate. A projection replaces each item
and preserves positions or Map keys. A logical executor calls a deferred
right operand only when its value is needed.

## Binary code

The native registration API uses a registry-local `code.Code` binding
with the operation, input and result types, form and implementation. This is
a native extension-builder input and cache record; it is not part of `lang`,
expression annotations, runtime function metadata or serialized programs.
`Executor.Code()` returns an inspection copy. Code for a collection
binds its `Child` once, even for empty input.

```go
host := types.Nominal("Host", types.StrType)
latency := types.MapOf(host, types.DurationType)
kernel, err := code.Lookup(lang.OpMul, latency, types.IntType)
if err != nil {
    return err
}
k := kernel.Code()
fmt.Println(k.Form, k.Child.Form, kernel.Type()) // map.left native map<Host, duration>
```

`Registry.Resolve` resolves any callable type and argument list in a fresh
checker. Reuse `Registry.Checker()` for several resolutions that should share
cached code. Binary resolution first looks for an exact pair of Jel types, then tries
the operation's rules on the complete operands. Each rule can decline
with `nil, nil`, return a code object or report a diagnostic. An error stops
resolution. Multiple matches are an error.

If no declaration matches, `LiftExact` permits one List or Map layer.
`map.left` and `map.right` preserve keys and evaluate the other operand
once. `map.zipExact` requires equal key types at binding and equal key
sets at evaluation. Lists use the corresponding forms with positional
alignment. The child operation resolves with further lifting disabled.

## Adding operations

`code.Builtins()` returns fresh declarations. `NewRegistry` snapshots a
complete table and rejects duplicate input pairs for the same operator,
even when the result types differ. A zero-value registry uses the built-ins.

```go
label := types.StrNative.Nominal("Label")
ops := code.Builtins()
add := ops[code.OpAdd]
add.Overloads = append(add.Overloads, code.Binary(label, types.StrNative, label,
    func(name, suffix string) string { return name + suffix }))
ops[code.OpAdd] = add
reg, err := code.NewRegistry(ops)
if err != nil {
    return err
}
kernel, err := reg.Lookup(lang.OpAdd, label.Type(), types.StrType)
```

`Binary` and `BinaryE` tie the Go function signature to typed handles.
`Arithmetic` expands four ordered Int and Float signatures. `Scale`
expands two operand orders for distinct types with symmetric semantics.
Use `ArithmeticE` or `ScaleE` for functions that can fail. `slices.Concat`
concatenates overload lists. Hosts can also supply `Rule` functions to
derive a result schema from both operand types during checking.

The compiler uses the single `lang.Provider.Prepare` contract. Providers receive
executable expressions and ordinary functions; native binding records never
cross that boundary. `exec.Executor.EvalRun` lets related calls share the current evaluation's
`lang.Run` and context.

## First-class calls

The [callable matching design](../impl.md#6-callable-matching-and-binding)
extends binary code to functions, operator values, Maps and partials. Create a checker per
compilation. Its cache uses semantic type equality, ordered arguments and
lift permission. An infix operation and a call through its operator value
use the same resolver.

```go
checker := code.Registry{}.Checker()
mul := code.OperatorValue{Op: code.OpMul}
double, err := checker.Partial(mul.Type(), types.BlankType, types.IntType)
if err != nil {
    return err
}
k, err := checker.Resolve(double, types.FloatType)
if err != nil {
    return err
}
v := code.PartialValue{Schema: double, Target: mul, Captures: []any{int64(2)}}
result, err := k.Invoke(&code.Run{Context: ctx}, v, 3.5) // 7.0
```

`ResolveAs` additionally checks the required result, including on a
cache hit. `Code.Route` supplies an argument or capture index for
each slot. Nested partials compose routes with captures numbered from
the outermost partial inward. The compiler emits that composition as explicit
function expressions. Providers inspect the expression and its signature;
the selected function receives the actual callee on every invocation.
`Registry.Describe` exposes types and declarations without captures.

### Declaring rules

Pass `code.CallRule` values after the binary table to `NewRegistry`.
Each rule has a name, an explicit tier, a callable pattern, ordered argument
patterns, optional constraints and a builder. The built-in higher-order
rules are included in each registry.

Use the [pattern helpers](../lang/pattern.go), also available through `code`, with
`Exact`, `OperatorPattern`, `Var`, `Any`, `Blank` and constructor patterns.
Only `Blank()` matches a partial's empty slot. `Exact(types.AnyType)`
matches the Jel type Any. Each candidate
gets fresh bindings. A repeated variable requires equal types, including
nominal identity. Constraints wait for known input types and may bind
new variables through the child result. The builder receives the children
in declaration order.

The checker tries exact, structural, generic and explicit dynamic tiers
in order. Native signatures are exact and binary parameterized rules
are structural. Duplicate exact signatures fail during construction.
Multiple successful matches in the winning tier are ambiguous. The
checker rejects cycles and constraints with no remaining source of
input types. See [higher.go](higher.go) for the mapping, reduction and
Map lookup rules.

### Choosing an implementation

A `CallRule` may list equivalent `Implementation` values. Each has a form,
ordered argument patterns, local `Metrics` and a builder that receives the
bound rule with its resolved callback code. The argument patterns refine
the signature using fresh bindings. The builder must preserve the signature
and semantics. Only the winning semantic rule contributes implementations.
A lower cost cannot resolve an ambiguous overload.

`Checker.Resolve` returns the valid semantic baseline. `Checker.Candidates`
lists that rule followed by equivalent implementations in declaration order.
Signature resolution performs no cost ranking. The planner selects among
these implementations under the current cost model. Treat every returned code as immutable.
`MapEach` offers `ScaleList` and `ShiftList` for multiplication and addition
with a captured right Int. `Reduce` offers `SumInt` and `ProductInt`.
The [expression planner](../plan/README.md)
compares these choices with larger matches and can use different costs for
different occurrences of the same signature.

`Registry.NewChecker(resolver)` returns an adapter implementing `lang.Resolver`
and `lang.Implementations`. Its results are `lang.Implementation` values with
complete executable expressions and local cost facts. Signatures are derived
from those expressions. Native binding caches and fusion provenance remain
private to the registry session. The direct `Registry.Checker()` API remains
available for native extension builders.

## Intrinsics

`Registry.Intrinsics()` returns an immutable Map of concrete callable entries,
keyed by `{name: str, signature: type}`. Every native binary overload is
included under `op.Name()`, such as `Add`; the function descriptor
distinguishes overloads. The
Map's value schema is `any`, and each entry carries its exact function type.

`registry.WithIntrinsics(entries...)` returns an independent registry extended
with `code.Intrinsic{Name: ..., Func: ...}` entries. It rejects empty names,
invalid function signatures, missing implementations and duplicate complete
keys. A parameterized operation can be bound first and registered through
`code.View(target, signature)`. Registry construction never evaluates a kernel.

Jel exposes this Map as `intr`. `require(intr, key)` performs strict lookup;
`intr(key)` and `lookup(intr, key)` retain optional lookup. The checker
refines literal signature keys to exact callable types. Source
`"Add"(1, 2)` selects the Int overload and expands into a
named intrinsic call after checking. A result type operand or signature ascription resolves otherwise
ambiguous result overloads. Argument values are evaluated only when the
selected function is called.

`Registry.BindIntrinsic(name, signature)` binds concrete entries for
parameterized kernel and constructor families. `Checker` implements the same `lang.IntrinsicResolver`
contract and reuses its resolution session. Binding chooses the requested name
and full signature; it performs no cost ranking. Constructors compose ordinary child functions supplied in the expression,
without inspecting function backlinks or reselecting their implementations.

| Constructor | Arguments before invocation |
| --- | --- |
| `jel.code.operator.v1` | Native function |
| `jel.code.list.left.v1`, `jel.code.map.zipExact.v1` | Selected element kernel |
| `jel.code.partial.v1` | Selected target kernel |
| `jel.code.MapEach.v1`, `jel.code.ScaleList.v1` | Selected callback kernel |
| `jel.code.Reduce.v1`, `jel.code.SumInt.v1` | Selected reduction kernel |
| `jel.code.ScaleShift.v1`, `jel.code.list.compare.v1` | First scalar function, second scalar function and inner origin |
| `jel.code.field.v1` | Field label |
| `jel.bind.v1` | Unbound kernel and callable value |
| `jel.at.v1` | Source origin and kernel function |
| `jel.code.checked.v1` | Kernel whose result must satisfy the output descriptor |

Other resolved forms follow `jel.code.<Form>.v1`. Every concrete signature is
an independent Map key. The selected expression contains all child functions
and immutable parameters. The compiler serializes named constructor calls, strict registry
lookups for function values and ordinary calls of constructor results. Optional
result type operands preserve complete signatures when loading JSON. A custom
native rule is emitted with its selected name. Custom planner rewrites return
an expression candidate from `Select`; register its named implementations
with `WithIntrinsics`.

Set `Intrinsic.Factory: true` for a pure constructor that returns a Func.
It may compose child functions and immutable specialization data, but must not invoke
children or read runtime inputs. Preparation can evaluate such constructors
once. Ordinary kernels execute only during evaluation.

`Cast` and `TupleAt` are ordinary parameterized intrinsic families, not
constructors. `Cast` takes one value and uses the signature's result as its
checked target type. The default registry supports representation-preserving
widening and compatible narrowing, including narrowing from Any and unions.
Disjoint types are rejected at binding; runtime narrowing validates the value.
A concrete registered `Cast` signature can supply an additional conversion.

`TupleAt` takes a Tuple and an Int index. Its result signature must name one
of the Tuple's element types, and invocation validates the index and selected
element type. It reads a stored scalar only when that element is requested.
The compiler uses it to spread a Tuple without reevaluating its producer.

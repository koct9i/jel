# Jel operation execution

`github.com/koct9i/jel/exec` selects an operation from its descriptor and
[operand types](../types/README.md). The same executor can run concurrently
on different values. Shared descriptors and interfaces live in
[lang](../lang/README.md). Expressions and the [planner](../plan/README.md)
depend on those contracts. The concrete engine has no dependency on AST
nodes or evaluation frames. Supply `exec.Registry{}` explicitly when creating
an expression compiler.

```go
scale, err := exec.Lookup(exec.OpMul, types.ArrayOf(types.IntType), types.IntType)
if err != nil {
    return err
}
fmt.Println(scale.Type()) // Array<Int>
result, err := scale.Eval(ctx, types.Array{int64(2), int64(3)}, int64(10))
if err != nil {
    return err
}
fmt.Println(result) // [20 30]
```

`exec.Op` aliases `lang.Op`, a pointer to `types.OperatorType`. Operation tables
use `map[exec.Op]exec.Operation`; `Resolve`, `Lookup` and operator patterns take
descriptors. Registry and rule indexes use descriptor pointers directly. Aliases reuse the
same descriptor; a different declaration with the same name is a different
operator. Duplicate intrinsic name/signature keys are rejected.

`Lookup` checks the schemas and binds an implementation. For example,
unary and binary `-` differ by arity. The two operand types distinguish
scalar subtraction, broadcasting on either side, positional subtraction
of two Arrays and subtraction of two Maps by key.
Mixed Int and Float arithmetic returns Float in either operand order.
Mixed comparisons return Bool and preserve the integer's precision.
See the [operator list](../plan/README.md#operators) for supported types.

Callers supply values that conform to the lookup schemas. Validate external
input with `Type.Validate` at the application boundary. `Eval` accepts
[stored values](../store/README.md) and passes its context to readers.

| Operation | Lookup | Arguments to `Eval` after the context |
| --- | --- | --- |
| Arithmetic, comparison, `@not` | `Lookup(op, operandTypes...)` | Operand values in source order |
| `@and`, `@or` | `Lookup(op, types.BoolType, types.BoolType)` | Left value and either a right value or a deferred `func() (any, error)` |
| Field | `LookupField(baseType, name)` | Record or collection of Records |
| Filter | `Lookup(lang.OpFilter, baseType, types.BoolType)` | Collection and a predicate of type `func(any) (any, error)` returning a Bool |
| Projection | `Lookup(lang.OpProject, baseType, bodyType)` | Collection and a `func(any) (any, error)` returning a value of `bodyType` |

`ItemType` gives the schema of the callback argument. A filter retains the
original items that pass its predicate. A projection replaces each item
and preserves positions or Map keys. A logical executor calls a deferred
right operand only when its value is needed.

## Binary code

An eager binary executor retains a [Code descriptor](../impl.md#5-operation-code)
with the operation, input and result types, form and implementation.
`Executor.Code()` returns an inspection copy. Code for a collection
binds its `Child` once, even for empty input.

```go
host := types.Nominal("Host", types.StringType)
latency := types.MapOf(host, types.DurationType)
e, err := exec.Lookup(exec.OpMul, latency, types.IntType)
if err != nil {
    return err
}
k := e.Code()
fmt.Println(k.Form, k.Child.Form, e.Type()) // map.left native Map<Host, Duration>
```

`Registry.Resolve` resolves any callable type and argument list in a fresh
checker. Reuse `Registry.Checker()` for several resolutions that should share
cached code. Binary resolution first looks for an exact pair of Jel types, then tries
the operation's rules on the complete operands. Each rule can decline
with `nil, nil`, return a code object or report a diagnostic. An error stops
resolution. Multiple matches are an error.

If no declaration matches, `LiftExact` permits one Array or Map layer.
`map.left` and `map.right` preserve keys and evaluate the other operand
once. `map.zipExact` requires equal key types at binding and equal key
sets at evaluation. Arrays use the corresponding forms with positional
alignment. The child operation resolves with further lifting disabled.

## Adding operations

`exec.Builtins()` returns fresh declarations. `NewRegistry` snapshots a
complete table and rejects duplicate input pairs for the same operator,
even when the result types differ. A zero-value registry uses the built-ins.

```go
label := types.StringNative.Nominal("Label")
ops := exec.Builtins()
add := ops[exec.OpAdd]
add.Overloads = append(add.Overloads, exec.Binary(label, types.StringNative, label,
    func(name, suffix string) string { return name + suffix }))
ops[exec.OpAdd] = add
reg, err := exec.NewRegistry(ops)
if err != nil {
    return err
}
e, err := reg.Lookup(exec.OpAdd, label.Type(), types.StringType)
```

`Binary` and `BinaryE` tie the Go function signature to typed handles.
`Arithmetic` expands four ordered Int and Float signatures. `Scale`
expands two operand orders for distinct types with symmetric semantics.
Use `ArithmeticE` or `ScaleE` for functions that can fail. `slices.Concat`
concatenates overload lists. Hosts can also supply `Rule` functions to
derive a result schema from both operand types during checking.

`Executor.Plan` offers an inspection copy to a provider. Accept only when
the provider preserves all semantics, including numeric precision and
complete Map alignment. A declined operation runs locally. An accepted
operation propagates provider errors directly. Implementations must be
safe for concurrent use. `EvalRun` lets related calls share the current
evaluation's `Run` and context.

## First-class calls

The [callable matching design](../impl.md#6-callable-matching-and-binding)
extends binary code to functions, operator values, Maps and partials. Create a checker per
compilation. Its cache uses semantic type equality, ordered arguments and
lift permission. An infix operation and a call through its operator value
use the same resolver.

```go
checker := exec.Registry{}.Checker()
mul := exec.OperatorValue{Op: exec.OpMul}
double, err := checker.Partial(mul.Type(), types.BlankType, types.IntType)
if err != nil {
    return err
}
k, err := checker.Resolve(double, types.FloatType)
if err != nil {
    return err
}
v := exec.PartialValue{Schema: double, Target: mul, Captures: []any{int64(2)}}
result, err := k.Invoke(&exec.Run{Context: ctx}, v, 3.5) // 7.0
```

`ResolveAs` additionally checks the required result, including on a
cache hit. `Code.Route` supplies an argument or capture index for
each slot. Nested partials compose routes with captures numbered from
the outermost partial inward. A `CallProvider` can implement `PlanCall`
to inspect this route, the bound child and the constraint code in
`Children`. Its returned function receives the actual callee every time.
`Registry.Describe` exposes types and declarations without captures.

### Declaring rules

Pass `exec.CallRule` values after the binary table to `NewRegistry`.
Each rule has a name, an explicit tier, a callable pattern, ordered argument
patterns, optional constraints and a builder. The built-in higher-order
rules are included in each registry.

Use the [pattern helpers](../lang/pattern.go), also available through `exec`, with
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
`MapEach` offers `ScaleArray` and `ShiftArray` for multiplication and addition
with a captured right Int. `Reduce` offers `SumInt` and `ProductInt`.
The [expression planner](../plan/README.md)
compares these choices with larger matches and can use different costs for
different occurrences of the same signature.

`exec.Checker` implements both `lang.Resolver` and `lang.CodeSource`.
`Registry.NewChecker` returns their combined session interface for a compiler.
Fusion provenance is held privately by that session. Inspection copies expose
the checked operation and its laws while session facts remain in the engine.

## Intrinsics

`Registry.Intrinsics()` returns an immutable Map of concrete callable entries,
keyed by `{name: String, signature: Type}`. Every native binary overload is
included under `op.Name()`, such as `Add`; the function descriptor
distinguishes overloads. The
Map's value schema is `Any`, and each entry carries its exact function type.

`registry.WithIntrinsics(entries...)` returns an independent registry extended
with `exec.Intrinsic{Name: ..., Function: ...}` entries. It rejects empty names,
invalid function signatures, missing implementations and duplicate complete
keys. A parameterized operation can be bound first and registered through
`code.View(target, signature)`. Registry construction never evaluates a kernel.

Jel exposes this Map as `$intr`. `$require($intr, key)` performs strict lookup;
`$intr(key)` and `$lookup($intr, key)` retain optional lookup. The checker
refines literal signature keys to exact callable types. Source
`$intr("Add")(1, 2)` selects the Int overload and expands into a
full lookup-and-call expression. A signature ascription resolves otherwise
ambiguous result overloads. Argument values are evaluated only when the
selected function is called.

`Registry.BindIntrinsic(name, signature)` binds concrete constructor entries for
parameterized families. `Checker` implements the same `lang.IntrinsicResolver`
contract and reuses its resolution session. Binding chooses the requested name
and full signature; it performs no cost ranking. Constructors rebuild code with
the child implementations supplied in the expression.

| Constructor | Arguments before invocation |
| --- | --- |
| `jel.code.operator.v1` | Native function and implementation form |
| `jel.code.array.left.v1`, `jel.code.map.zipExact.v1` | Selected element kernel |
| `jel.code.partial.v1` | Selected target kernel |
| `jel.code.MapEach.v1`, `jel.code.ScaleArray.v1` | Selected callback kernel |
| `jel.code.Reduce.v1`, `jel.code.SumInt.v1` | Selected reduction kernel |
| `jel.code.ScaleShift.v1`, `jel.code.array.compare.v1` | Outer kernel, inner kernel and inner origin |
| `jel.code.field.v1` | Field label |
| `jel.bind.v1` | Unbound kernel and callable value |
| `jel.at.v1` | Source origin and kernel function |
| `jel.code.checked.v1` | Kernel whose result must satisfy the output descriptor |

Other resolved forms follow `jel.code.<Form>.v1`. Every concrete signature is
an independent Map key. `Code.Kernel` and `Code.Parameters` describe the binding
recipe; `Children` or `Child` retain its ordered child contracts. The compiler
serializes this recipe as ordinary lookup and call expressions. A custom
`CallRule` may assign its own kernel identity. Custom planner rewrites return a
`lang.Kernel` and register that implementation with `WithIntrinsics`.

Set `Intrinsic.Factory: true` for a pure constructor that returns a Function.
It may inspect child code and immutable specialization data, but must not invoke
children or read runtime inputs. Preparation can evaluate such constructors
once. Ordinary kernels execute only during evaluation.

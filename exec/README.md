# Jel execution

`github.com/koct9i/jel/exec` prepares and evaluates executable
[expressions](../expr/README.md) and ordinary `lang.FuncValue` values. It depends
on shared contracts, types and storage, with no dependency on the concrete
intrinsic registry or planner.

## Expression programs

`Prepare(root, Environment{...})` consumes a typed executable expression and a
finite snapshot of its concrete intrinsics. `Environment` supplies the input
schema, external name schemas, type resolver, intrinsic Map and optional
`lang.Provider`. A nil input schema leaves `$` unbound. External schemas must
be non-nil.

Preparation copies syntax, binds lexical references, resolves intrinsic calls
against the supplied snapshot and evaluates declared pure constructors with
static arguments. It validates returned functions and offers selected functions
to the provider. It performs no overload selection, optimization or family
binding. Source operators must already have been lowered by a compiler.

```go
planned, err := compiler.Plan(tree, inputSchema, externalSchemas)
if err != nil {
    return err
}
program, err := exec.Prepare(planned.Root(), planned.Environment())
if err != nil {
    return err
}
result, err := program.EvalContext(ctx, input, externalValues)
```

`Program.Root()` returns an inspection copy of the executable expression.
`json.Marshal(program)` encodes that expression, including selected intrinsic
names, complete signatures, child functions and fallback branches. Prepared
functions and lexical bindings are derived state and do not appear in JSON.
Loading decoded JSON first requires resolving its types and concrete intrinsic
contracts, for example through `plan.Compiler.Load`.

`Program.Eval` uses a background context; `EvalContext` propagates cancellation to
stored reads and callbacks. Both validate declared input and external schemas
without fetching generated values. Each invocation owns its frames and `lang.Run`.
Guards invoke their named predicate on raw bindings and evaluate exactly one
branch. The executor assigns no representation-specific meaning to the predicate.

## Standalone functions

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

`New` accepts any `lang.FuncValue` with a valid signature and implementation.
`Executor.Type()` returns its result type. `Eval` checks argument count and
cancellation. `EvalRun` shares an existing invocation's context with nested calls.
Callers supply values conforming to the bound argument schemas; use
`Type.Validate` at an external boundary.

`LookupWith(registry, op, types...)` combines a supplied registry's `Lookup`
method with `New`. Its structural interface keeps execution independent of
registry implementation. Use `code.LookupField` followed by `New` for fields.

Programs and executors can be reused concurrently when supplied functions,
providers and input values support concurrent evaluation. Intrinsic bodies live
under [code](../code/README.md); the [planner](../plan/README.md) selects and
serializes their use.

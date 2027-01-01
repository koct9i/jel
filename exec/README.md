# Jel execution

`github.com/koct9i/jel/exec` evaluates checked kernels and first-class
`lang.FuncValue` values. The [code package](../code/README.md) owns the
intrinsic registry, matching and binding; its subpackages implement kernels.
`exec` consumes those bindings through a small evaluation API.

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

`New` accepts any prepared `lang.FuncValue` with a valid signature and
implementation. `Executor.Type()` returns its result type. `Eval` checks the
argument count and cancellation before invoking the function. `EvalRun`
accepts an existing `lang.Run` so nested calls share the invocation context.
An executor can be reused concurrently when its supplied implementation and
inputs support concurrent evaluation.

For direct operation use, `Lookup(op, operandTypes...)` binds against
`code.Registry{}` and returns an executor. `LookupWith(registry, op, types...)`
uses a supplied registry, and `LookupField(baseType, name)` binds field access
or collection projection. These helpers delegate all matching to `code`.
`Executor.Code()` returns an optional inspection copy of the native binding
for these lookups; an executor created with `New` has no native binding.

Callers supply values conforming to the bound argument types. Use
`Type.Validate` for external inputs. Kernels accept [stored values](../store/README.md)
and pass the current context to scalar reads, traversal and callbacks.
Short-circuit kernels preserve deferred operands, and contextual kernels
invoke their callbacks for the current item.

For complete expression programs, [plan](../plan/README.md) owns compilation,
lexical frames and `Program.EvalContext`. Supply `code.Registry{}` to the
compiler. Both evaluation APIs use the shared contracts in
[lang](../lang/README.md); implementations and registry state stay under `code`.

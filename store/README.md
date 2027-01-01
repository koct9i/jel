# Jel value storage

`github.com/koct9i/jel/store` defines `Scalar[V]`, `Array[V]` and
`Map[K, V]`. The Go type parameters describe how keys and values are
represented. The `types.Type` schema describes their Jel types, including
for empty collections.
Both [memory](memory) and [generated](generated) use the same interfaces and
[host representations](../types/README.md#host-values).

## Scalars

```go
minimum, err := memory.NewScalar(types.IntType, int64(18))
if err != nil {
    return err
}
age, err := generated.NewScalar(types.IntType, func(ctx context.Context) (int64, error) {
    return 21, nil
})
if err != nil {
    return err
}
v, err := age.Get(ctx) // v has type int64.
```

Both constructors return a `store.Scalar[V]`. The memory store checks its
payload at construction. A generated scalar checks each result on demand.
Each `Get(ctx)` makes a fresh read. To use a scalar with a dynamic consumer,
`store.WrapScalar(minimum)` returns a `store.Scalar[any]` with the same schema.

Scalar schemas include Bool, Int, Float, Decimal, Number, String, Timestamp,
Duration, Null, Unit, Type and nominal types with a scalar representation.
Use `memory.NewScalar[any](types.NullType, nil)` for an explicit null.
Map keys must be concrete values so the store can index them at construction.

## Arrays

```go
schema := types.ArrayOf(types.IntType)
squares, err := generated.NewArray(schema, 1_000_000,
    func(ctx context.Context, i int) (int64, error) {
        return int64(i) * int64(i), nil
    })
if err != nil {
    return err
}
v, err := squares.At(ctx, 12) // Computes only 144. v has type int64.
```

`memory.NewArray(schema, []int64{0, 1, 4})` also returns a `store.Array[int64]`.
`At` takes a Go `int` and reports an out-of-bounds error. `Lookup` takes a Jel
Int (`int64`) and returns `None` for an absent index. Array entries have
consecutive zero-based `int64` keys.

## Maps

```go
schema := types.MapOf(types.StringType, types.IntType)
counts, err := memory.NewMap(schema, []store.Entry[string, int64]{
    {Key: "a", Value: 2},
    {Key: "b", Value: 0},
})
if err != nil {
    return err
}
result, err := counts.Lookup(ctx, "b")
if err != nil {
    return err
}
v, present := result.Get() // int64(0), true
```

`generated.NewMap(schema, keys, generate)` copies and indexes a finite
`[]K`. The callback has signature `func(context.Context, K) (V, error)`.
Missing keys, `Keys` and `Len` never invoke it. Both constructors return
`store.SizedMap[K, V]`. For a nil slice, supply the type arguments explicitly,
as in `memory.NewMap[string, int64](schema, nil)`.

`Lookup` returns a `store.Option[V]` and an error. The option distinguishes
a missing key from a present zero value. For a map of optional values,
`result.Get()` reports key presence and the returned option's `Get()` reports
payload presence. For example, `store.None[any]()` and `store.Some[any](nil)`
represent an absent payload and a present null.

The key schema determines identity. Record field order is immaterial, Tuple
order matters, and timestamps compare by instant at nanosecond precision.
Type-valued keys use descriptor equality, including structural equality and
nominal declaration identity. They also work inside Record and Tuple keys;
for example an intrinsic registry can use `{name: string, signature: type}`.
The Type descriptor itself must be a concrete value, like other Map keys.
Keys can be Records or Tuples even though Go cannot compare them directly.
Map construction rejects duplicate keys. Map traversal has no ordering
guarantee. Callers can safely retain or modify the key copies returned by
traversal.

For binary [Map operators](../exec/README.md#binary-code),
`memory.ZipExact` compares both key sets using the same equality rules
as Map lookup. Unequal sets return `memory.ErrSupportMismatch` (use
`errors.Is`). `store.Wrap` preserves key traversal for Maps, so generated
Maps can check alignment before computing any payloads. For sources
that expose only entries, alignment retains the entries from one pass.
The result is an in-memory Map with no guaranteed traversal order.

## Typed and untyped access

`store.Collection[K, V]` requires `type` and `Entries`. A storage implementation
can additionally support `store.Sized` or `store.Lookup[K, V]`. Each traversal
starts fresh and yields `store.Entry[K, V]` values.

```go
for entry, err := range counts.Entries(ctx) {
    if err != nil {
        return err
    }
    fmt.Println(entry.Key, entry.Value) // string and int64
}
```

Use `store.Wrap` when one consumer needs to handle different types. The
wrapper preserves the Jel schema and converts each entry to
`store.Entry[any, any]` on demand. Wrapping a generator performs no reads.

```go
collections := []store.Wrapper{store.Wrap(squares), store.Wrap(counts)}
for _, c := range collections {
    fmt.Println(c.Type())
    for entry, err := range c.Entries(ctx) {
        if err != nil {
            return err
        }
        fmt.Println(entry.Key, entry.Value)
        break
    }
}
```

`Wrapper.Lookup(ctx, key)` accepts `any` and returns a `store.Option[any]`
and an error. Use the source's Go key type, including `int64` for arrays.
An incompatible key or a source without lookup support returns an error.
The AST accepts both built-in backends directly. Wrap a custom typed
collection before passing it to the evaluator.

## Reading and ownership

Iteration stops on error, cancellation or an early break. Generators run
synchronously and check each result against the schema on access. They must
honor cancellation and produce repeatable results for concurrent readers.
Repeated reads recompute values. Use `memory.Materialize(ctx, collection)` to
save one collection layer in memory with the same Go key and value types.
Nested collections retain their storage.

Memory constructors copy the outer containers. Payloads are shared, so keep
them immutable. Stored scalars, collections and options reject implicit JSON encoding
to avoid losing keys, absence information or schema guarantees.

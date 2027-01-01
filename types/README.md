# Jel runtime types

`github.com/koct9i/jel/types` depends only on the Go standard library. It
defines runtime type descriptors, type name lookup, constructor application,
assignability and host schema validation. Type expression syntax belongs to
[expr](../expr/README.md). [plan](../plan/README.md#type-resolution) resolves that
syntax into runtime descriptors.

The text type is named `str` in Jel and uses Go `string` values. Its Go
descriptor and kind identifiers are `types.StrType` and `types.KindStr`.

Ordered collections use `list<T>` and callable signatures use `func<A, R>`.
Their Go APIs use `types.ListOf`, `types.ListType`, `types.FuncOf` and
`types.FuncType`.

Project identifiers follow the language names: use `List`, `Func`, `Str`,
`Int` and `Bool` consistently in descriptors, AST nodes, stores and kernel helpers.

Language names use lower camel case, including `int`, `list<int>` and
`map<str, int>`. The descriptors for null, none and type values are named
`null`, `none` and `type`. Bare `null` and `none` denote literal values;
`type<null>` and `type<none>` denote their descriptors in expressions.
Annotations and type arguments use `null` and `none` directly. These
spellings are shared by the resolver, descriptor display, serialized type
syntax and the exported Go type families. Nominal declarations and aliases
preserve their supplied names.

Use the `types.Type` interface directly for schema fields, arguments and
results. The concrete descriptor identifies the exact Jel type. For example,
`types.IntType` holds a `*types.Int`, `types.ListOf(types.IntType)` returns
a `*types.ListType`, and `types.FuncOf` returns a `*types.FuncType`
with `Argument()` and `Result()` methods. Unions and intersections may simplify
to a single member, so their constructors return `types.Type`.

Generic mixins share operations across descriptors. The assignment mixin
checks both schemas once and defaults to exact equality. Numeric scalars
add widening to `number`. List, Bag and Opt share element covariance.
Func arguments are contravariant and results are covariant.

Use the shared primitive descriptors and constructors to obtain initialized
descriptors. Copy the interface when passing a descriptor around. A zero
value of a concrete descriptor lacks the receiver binding that the
constructor establishes.

Every `types.Type` argument must be non-nil. Passing a nil interface or a typed nil
pointer is a programming error and panics. This includes type arguments,
record fields and resolver declarations. Empty collections such as
`RecordOf(nil)` are fine.

`t.Valid()` reports whether the entire schema passes `t.Check()`, including
nested types and Map keys. Use `Check()` for a diagnostic.

Two descriptors represent compiler states. They return false from
`Valid()` and cannot appear in a Jel schema.

* `types.UnresolvedType` marks a type that still needs resolution.
* `types.InvalidType` marks an absent type property, such as a missing Record
  field. `Resolver.Resolve` also returns it alongside an error on failure.

`any` accepts every value. `none` means absence and is assignable to every
`opt<T>`. `null` is a null pointer value, represented by Go `nil`; it remains
distinct from absence.

`opt<T>` holds an absent value or a present T. `types.OptOf` builds its descriptor;
`store.Opt[V]` carries host values. `types.NoneValue{}` is the absence literal.
A present null and an absent value remain distinct. `set<K>` is `map<K, null>`.
`types.OptView` exposes the presence flag and payload through `OptValue()`.

In source, `opt(value)` infers the payload schema and `opt<T>(value)` supplies it.
`opt<T>()` is shorthand for `opt<T>(none)`. An Opt value supports strict
unwrapping with `x()` and a lazy default with `x(default)`. Both calls return T;
strict unwrapping errors on absence. Explicit construction may wrap a bare T,
while assignability and ascription perform no wrapping.

The zero value of `types.Resolver` knows the built-ins. Use `NewResolver` to
register additional names. It checks and copies the declarations. A resolver
can be shared by concurrent compilations.

`Resolver.NameOf(t)` finds a deterministic name that resolves to an equal
descriptor in that environment. Compilers use it when emitting type values,
including nominal declarations whose display name differs from their alias.

```go
host := types.Nominal("infra.Host", types.StrType)
env, err := types.NewResolver(map[string]types.Type{
    "infra.Host": host,
    "Sample":     types.FloatType,
})
if err != nil {
    return err
}
sample, err := env.Resolve("Sample")
if err != nil {
    return err
}
key := types.RecordOf(map[string]types.Type{
    "host": host, "time": types.TimestampType,
})
series, err := env.Resolve("map", key, sample)
if err != nil {
    return err
}
fmt.Println(series) // map<{host: infra.Host, time: timestamp}, float>
```

Each call to `types.Nominal` creates a declaration, even if its name and representation
match an earlier declaration. To share identity, bind the same descriptor
under multiple names. Binding a name to an existing descriptor creates a
transparent alias. Built-in names are reserved.

Use `Resolve(name, args...)` for checked constructor application. Direct
constructors such as `ListOf` and `MapOf` build descriptors for Go callers.
Call `Check()` on a directly constructed schema to catch invalid arguments
and inadmissible keys. Compilation and `Validate` also check schemas.

| Form | Rule |
| --- | --- |
| `list`, `bag`, `opt` | One element type |
| `tuple` | One or more ordered types |
| `map` | A keyable key type and a value type |
| `set<K>` | Alias for `map<K, null>` |
| `func` or `->` | Argument type and result type |
| `RecordOf` | A closed set of named fields |
| `\|`, `&` | Two or more members in source syntax |

`Equal` compares structural types. Record field order is insignificant.
Unions and intersections flatten repeated operations and ignore duplicates
and order. `AssignableTo` checks whether a static guarantee suffices for the
destination. It allows `any` as the top type, `none` in `opt<T>`, and numeric
types under `number`. Absence is not assignable to an ordinary payload type. Record fields must match by name. Map keys are
invariant, Map values covariant and function arguments contravariant.
Union and intersection checks are conservative.

The initial key policy admits `bool`, `int`, `str`, `timestamp`, `duration`,
`null`, `type`, nominal types with keyable representations,
and Records and Tuples of keyable components. A Type key is a descriptor value: `list<float>` and
function descriptors can be keys even though List and function values cannot.

`types.KeyID(t)` returns an opaque process-local identity key for a checked
descriptor. Two keys are equal exactly when the descriptors are `Equal`.
Ordered arguments retain order, Record fields are compared by label, and union
and intersection member order is insignificant. Operator and nominal declarations remain distinct even when their names
and representations match. Aliases reuse the same descriptor. Key IDs are internal indexes, not a serialization format;
serialized type expressions resolve declarations through the supplied resolver.

## Callable descriptors

Use `func<K, opt<V>>` for a function that can return no value
for a key. A `map<K, V>` has the same lookup result and also supports
enumerating its entries.

`OperatorType` owns immutable declaration identity and syntax metadata.
`NewOperator(OperatorDefinition{...})` copies the definition into a fresh
declaration. Methods expose `Name()`, `Source()`, `Arity()`, `Precedence()`,
`Evaluation()`, `Callable()` and `Builtin()`. `OperatorOf(name)` declares a
callable operator with unspecified arity (`-1`) and no source spelling.

Operator equality follows descriptor identity. Aliases must reuse a descriptor;
constructing another descriptor with the same name creates a different operator.
Type keys preserve this distinction, including inside function signatures and
partial types. Names identify intrinsic entries and resolve type references;
source spellings belong to syntax. There is no separate string operator ID.

The evaluation conventions are `Eager`, `ShortCircuit`, `Contextual` and
`Annotation`. Builtin definitions require eager callable semantics and a
source name. [The lang package](../lang/README.md) declares the built-in
instances and indexes their names, source spellings and lexical builtin names.

`PartialOf(target, slots...)` preserves the target descriptor and the
location and type of each capture. Use `BlankType` for a missing argument.
A blank is invalid as a standalone schema.

`Signature(params, result)` builds a Func descriptor and
`Parameters()` recovers the positional types. Multiple parameters use
a Tuple and zero parameters use the empty Tuple. A single Tuple parameter
uses a one-slot Tuple to preserve arity. The [language contracts](../lang/README.md) supply the runtime operator,
partial and function values.

## Host values

`Native[T]` pairs a Jel descriptor with its Go representation for
[typed operations](../code/README.md#adding-operations). For example,
`types.IntNative.Type()` returns `types.IntType`. Calling
`id := types.IntNative.Nominal("ID")` creates a distinct declaration
with the same Go representation. Use `id.Type()` in schemas and `id`
in native operation declarations to share its identity.

`Validate` checks the supplied representation without coercion. A host
schema declaring a nominal type establishes its identity at the boundary.

| Jel type | Go representation |
| --- | --- |
| Bool, Int, Str | `bool`, `int64`, `string` |
| Float, Decimal | `float64`, a valid numeric `json.number` |
| Number | Any of the Int, Float or Decimal representations |
| Null, None | `nil`, `types.NoneValue{}` |
| Timestamp, Duration | `time.Time`, `time.duration` |
| Record | `types.Record` or `map[string]any` |
| List | `types.List`, `[]any` or a typed `store.List[V]` |
| Map | A typed `store.Map[K, V]` |
| Tuple, Opt | `types.Tuple`, `store.Opt[V]` |
| Type | A checked `types.Type` |

For [stored values](../store/README.md), validation checks the declared
schema without fetching data. `t.Scalar()` identifies scalar schemas,
including nominal types with a scalar representation. Built-in stores
supply a `types.ScalarView` or `types.CollectionView` automatically. Use
`store.WrapScalar` or `store.Wrap` to expose a custom typed provider to
validation. The provider guarantees that reads conform to its declared
schema. The Bag host representation remains open.
Runtime descriptors reject ordinary JSON serialization because it would lose
declaration identity. Use the AST to exchange type expressions.

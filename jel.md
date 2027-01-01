# Jel language design

Language design draft 0.1 · consolidated 27 December 2026.

Jel is a declarative, expression-oriented language for querying, transforming and computing over structured and multidimensional data.
It takes JSONata as its syntactic and compositional starting point, but replaces implicit sequence behavior with a more predictable value model, introduces a universal keyed collection called `map`, and makes types, dimensions and capabilities available to reflection.

Jel aims to unify hierarchical JSON navigation, relational transformations, indexed collections, time-series calculations and function composition within one algebra.
The language distinguishes data identity from traversal position, coordinate semantics from storage representation, and finite collections from general callable mappings.

This document consolidates the language design, operator values and public JSON syntax. [Implementation design](impl.md) describes the Go runtime, storage, code selection and expression planning.
Examples use provisional Jel syntax.
**MUST**, **MUST NOT**, **SHOULD** and **MAY** describe requirements or recommendations within the proposed design. The implementation covers a subset of these contracts.
Decisions identified as open in [section 18](#18-scope-and-open-design-decisions) are not settled.
Choices introduced to make this consolidated draft internally consistent are summarized there as well.

## Contents

- [1. Goals and principles](#1-goals-and-principles)
- [2. Value and type model](#2-value-and-type-model)
- [3. Expressions and navigation](#3-expressions-and-navigation)
- [4. Maps](#4-maps)
- [5. Dimensions and coordinate domains](#5-dimensions-and-coordinate-domains)
- [6. Unary Map algebra](#6-unary-map-algebra)
- [7. Key matching and alignment](#7-key-matching-and-alignment)
- [8. Broadcasting and multidimensional joins](#8-broadcasting-and-multidimensional-joins)
- [9. Ordering, sortedness and windows](#9-ordering-sortedness-and-windows)
- [10. Maps and functions](#10-maps-and-functions)
- [11. First-class operators and partial application](#11-first-class-operators-and-partial-application)
- [12. Time series and other specializations](#12-time-series-and-other-specializations)
- [13. Type checking and capabilities](#13-type-checking-and-capabilities)
- [14. Type reflection](#14-type-reflection)
- [15. Evaluation, errors and interoperability](#15-evaluation-errors-and-interoperability)
- [16. Illustrative syntax and algebraic laws](#16-illustrative-syntax-and-algebraic-laws)
- [17. Public syntax tree in JSON](#17-public-syntax-tree-in-json)
- [18. Scope and open design decisions](#18-scope-and-open-design-decisions)

## 1. Goals and principles

### 1.1 Motivation

| Existing model | Strength Jel wants to retain or generalize |
| --- | --- |
| JSONata | Compact path expressions, context-dependent evaluation, functional composition and JSON construction. |
| SQL | Filtering, grouping, aggregation, relational joins and declarative evaluation. |
| PromQL | Label-aware matching, dimensional aggregation and temporal operations. |
| Indexed data-frame and array systems | Coordinate alignment, broadcasting and computation on indexed data. |
| Functional languages | First-class functions, composition, partial application and generic abstractions. |

Jel is not intended to reproduce all of these languages. It should express their common operations through a small, coherent data model rather than add a separate query engine for each domain.

### 1.2 Design principles

- **Everything is an expression.** Expressions evaluate to values; those values can be composed with other expressions.
- **Preserve shape.** Empty, singleton and multi-element collections remain collections. Nesting and dimensionality change only through operations that explicitly express such changes.
- **Preserve identity.** Map operations match keys, not positions. Key transformations are separate from value transformations.
- **Be explicit about data loss and creation.** Dropping unmatched coordinates, inventing coordinates, resolving collisions, flattening and approximating values require a defined policy.
- **Prefer semantic types.** A timestamp is not merely an integer; two dimensions with the same representation need not be compatible.
- **Separate independent properties.** Coordinate ordering, entry traversal, sortedness, sampling and physical indexing are not the same thing.
- **Use a common algebra.** Dictionaries, indexed tables, sets, sparse arrays and time series are specializations of `map`, not independent fundamental collection types.
- **Support reflection.** Types and their semantic descriptors should be inspectable and transformable using ordinary Jel expressions.
- **Keep evaluation declarative.** Core expressions have pure value semantics, allowing lazy evaluation, optimization and remote execution without changing their meaning.

### 1.3 Relationship to JSONata

Jel retains JSONata-inspired syntax but does not promise source or semantic compatibility.

| Feature | Jel direction |
| --- | --- |
| Path navigation | Shape-preserving projection; no automatic flattening or singleton unwrapping. |
| Predicate evaluation | Bool predicates, without implicit truthiness. |
| Empty result | Explicit absence or an empty collection, according to the operation. |
| JSON objects | Records by default; Maps have distinct semantics. |
| Func composition | First-class functions and pipeline expressions, extended to callable Maps. |
| Grouping and joining | Explicit collection operations with typed key transformations. |
| Type checking | Structural inference, nominal identities where needed, runtime validation at dynamic boundaries. |

## 2. Value and type model

### 2.1 Core types

| Type | Meaning |
| --- | --- |
| `bool` | Logical value. |
| `int`, `float`, `decimal` | Proposed numeric families, with distinct arithmetic semantics. |
| `number` | Abstract numeric type covering the supported numeric families. |
| `str` | Text. |
| `null` | Null pointer, also represented by JSON null. |
| `none` | Absence: no value is present. |
| `timestamp`, `duration` | Time coordinates and displacements. |
| `record` | Named fields with potentially heterogeneous types. |
| `tuple<A, B, ...>` | Fixed-length heterogeneous product. |
| `list<V>` | Ordered, positional collection of values. |
| `bag<V>` | Unordered collection retaining multiplicity. |
| `map<K, V>` | Finite collection with unique keys of type `K` and associated values of type `V`. |
| `opt<V>` | A present value or explicit absence. |
| `func<A, R>` | Callable mapping defined for arguments of type `A`, subject to ordinary evaluation errors. |
| `type` | First-class descriptor of a semantic type. |
| `any` | Any value, with no narrower static guarantee. |

`none` and `null` are distinct singleton types. `unit` and `never` are removed.
An empty List defaults to `list<any>` and specializes from an expected type or
operator context. An empty Map needs an expected Map schema or an annotation,
for example `map {} : set<str>`. `tuple<>` is the empty Tuple type; `func<(), R>`
has no arguments; a unary empty-Tuple argument uses `func<tuple<tuple<>>, R>`.

The exact numeric representations and the status of `bag` as a primitive or library abstraction remain open.
`list`, `record` and `map` have distinct public semantics even when they can be encoded in terms of one another.

### 2.2 Records versus Maps

A Record describes an entity or structured value. Field names identify the meaning of individual components; field types need not be the same.

```jel
{name: "Alice", age: 30}
```

A Map describes a family of values indexed by keys. Keys identify members of the family; all values conform to a common value type (possibly a union or `any`).

```jel
map {"alice": 30, "bob": 25}
```

A JSON object is imported as a Record by default.
Converting a Record to a Map, or a Map to a Record, is an explicit operation.
A Map can use non-string keys and need not be representable as a JSON object.

### 2.3 Absence, null, emptiness and errors

`opt<V>` holds a present V or absence. `opt(value)` infers the payload type;
`opt<V>(value)` supplies it. `opt<V>()` and `opt<V>(none)` both construct absence.
An Opt is not a sequence, and absence is not an implicit conversion to null or
an empty collection.

| Expression or condition | Meaning |
| --- | --- |
| `none` | No value of the expected type is present. |
| `opt(null)` | A value is present, and that value is null. |
| `[]` | An empty List. |
| `map {}` | An empty Map, with types inferred from context or explicitly provided. |
| `0` | A numeric value. |
| `NaN` | An exceptional floating-point value, if supported. |
| Evaluation error | An invalid operation or failed requirement; not an ordinary absent value. |

For `map<K, opt<V>>`, looking up a missing key yields `None`; looking up an existing key with value `None` yields `Some(None)`. Neither mapping nor serialization may silently erase this distinction.

`value == none` tests absence; `value != none` tests presence. A present null
is not absent. Bare null is not implicitly wrapped into an Opt. The `none`
literal has type `none` and is assignable to any `opt<T>`.

An Opt value is callable. `x()` returns its payload and errors on absence.
`x(default)` returns the payload when present; on absence it evaluates and
returns the default. The callee runs once, and an unused default is not evaluated.
The default must be assignable to the payload type. Null, zero and false are
present payloads and do not select the default.

```jel
opt(0)()                  // 0
opt<int>()(7)             // 7
opt(3)(1 / 0)             // 3; default is not evaluated
opt<null>(null) != none   // true
opt<int>()()              // evaluation error: absent value
```

`opt(value)` is equivalent to `opt<T>(value)` for the checked type T of value.
Existing compatible Opts are preserved by a typed construction. A value whose
type is exactly the requested nested payload is wrapped: `opt(opt(3))` has type
`opt<opt<int>>`, while `opt<int>(opt(3))` has type `opt<int>`. `opt(none)` is absent.
Calling `opt<func<int,int>>(func($x){$x})` supplies the payload's parameter types.
Ascription `value : opt<T>` checks compatibility without wrapping a bare T.
Opts remain explicit under other operators.

### 2.4 Collection semantics

| Collection | Identity | Traversal | Multiplicity |
| --- | --- | --- | --- |
| Record | Field name | Not semantically significant | Unique field names |
| Tuple | Fixed position | Defined | Values may repeat |
| List | Position | Defined | Values may repeat |
| Bag | No individual key | Unspecified | Values may repeat |
| Map | Explicit key | Unspecified unless guaranteed | Keys unique; values may repeat |

A Bag preserves repeated values, not the identities of individual occurrences.
A Set is represented by `map<K, null>`; it requires keyable elements.

## 3. Expressions and navigation

### 3.1 Expression-oriented syntax

Jel inherits JSONata-style variables, path expressions, predicates, function literals and the pipeline operator.

```jel
(
    $active := .users[.active];
    $active.{id: .id, name: .name}
)
```

A block evaluates to its final expression. Variable bindings are immutable within the core language.

Bare names resolve in the builtin namespace: `map`, `reduce` and `int` are
first-class values, and `true`, `false`, `null` and `none` are immutable builtin
constants. `$name` refers to a lexical or external variable, with the existing
builtin fallback when that variable is unbound. Bare names bypass lexical
shadowing. `$` denotes the current input or collection item; its fields always
use an explicit path, such as `.map` or `.age`. A leading dot selects a current
context field, including quoted labels such as `."two words"`. A dot after an
expression continues that expression's path. Filters and projections rebind
`$` without changing builtin name resolution. An unknown bare name is an
error, even when the input has a field with that name.

```jel
map(.users, func($user) { $user.name })
$mapper := map; $mapper(.users, func($user) { $user.name })
$T := int; $T(.value)
.users[.age >= 18].name
```

The JSON AST distinguishes builtin references (`"map"`),
lexical references (`{"$":"map"}`) and input fields (`{".":"map"}`).
Builtin literal constants retain their compact JSON literal encodings.

### 3.2 Shape-preserving navigation

Field projection over a Record accesses a field. Field projection over a List or Map applies the field access to each immediate member, preserving the outer collection structure.

```jel
[{name: "Alice"}, {name: "Bob"}].name
// ["Alice", "Bob"]

[{name: "Alice"}].name
// ["Alice"]

([] : list<{name: str}>).name
// [] : list<str>
```

For a Map:

```jel
$users : map<UserID, {name: str, age: int}>
$users.name
// map<UserID, str>
```

Rules:

- A required Record field has its declared type. An optional field access returns `opt<T>`.
- An unknown field of a closed Record is a type error; access to an open or dynamic Record may require a runtime check or a dynamic field-access operation.
- Projection over a List preserves the length and positions. Projection over a Map preserves its support, key type and any traversal order.
- Optional projected values remain explicit opts, rather than disappearing from the collection.
- Nested collections do not implicitly flatten or recursively descend through arbitrary levels. Explicit transformations express changes in nesting.

### 3.3 Predicates and construction

A collection predicate MUST evaluate to `bool`. Filtering a Map retains the keys of matching entries. Filtering a List preserves relative order and produces a new positional collection.

```jel
.users[.age >= 18]
$cpu[$ > 0.8]
```

The latter predicate tests each Map value. A key-dependent predicate can use the explicit two-argument `filter(m, func($v, $k) {...})` form.

Record and List construction use JSON-like syntax. A Tuple is an ordered
product written `(a, b)`, distinct from a List. A singleton uses `(a,)`;
`()` denotes the empty Tuple. Map construction uses `map {key: value, ...}` syntax. Duplicate Record fields and duplicate Map keys are errors unless an explicitly defined construction operation resolves them.

Map keys are expressions; string keys use quotes. The first `:` at entry
level separates its key and value. Parenthesize a type-ascribed key, as in
`map {($key : int): $value}`. A value can carry an ordinary type ascription.

Map, List and Tuple literals allow an optional trailing comma, for example
`map {"a": 1,}`, `[1, 2,]` and `(1, 2,)`. A singleton Tuple requires its comma:
`(value,)`.

No ordinary navigation, construction or filter operation unwraps a singleton collection. Flattening, positional indexing and selection by coordinate are separate operations.

### 3.4 Composition and pipelines

```jel
.orders[.status == "completed"]
    .(.quantity * .price)
    ~> sum()
```

The pipeline passes the preceding value as the first argument of a call stage.
It evaluates that value before the stage callee and its written arguments.
A Str target invokes a named intrinsic with the preceding Tuple spread
into positional arguments. A type target performs a checked cast or supplies
a missing type during inference:

```jel
(1, 2) ~> "Add" ~> int
func($x) { $x } ~> func<int, int>
```

A type immediately following an intrinsic name supplies the expected result
type for overload matching. A result that is already determined is checked
for cast compatibility instead. The compiler resolves the complete signature before
invoking the intrinsic; values are not evaluated for matching. General Tuples
are evaluated once before their elements are passed. A pipeline is not
function composition: `compose(f, g)` constructs a new callable.

Operators are type-directed. In particular, logical operators require Bool operands, and numeric operators do not coerce strings to numbers. Map and function operator lifting is specified in §§7 and 10.

## 4. Maps

### 4.1 Definition

A `map<K, V>` is a finite partial function from an admissible key domain `K` to values of type `V`.

In mathematical notation, `M : K ⇀ V`.

`support(M) = { k ∈ K | M is defined at k }` is finite and enumerable. The admissible key domain may itself be large, infinite in the abstract model, or not enumerable. It is independent of the actual support of any Map.

The following properties hold:

- Every key in the support has exactly one value.
- Keys are immutable and have stable, exact key equality.
- The support is a set, not a bag.
- Values can be any valid value of the declared value type, including nested Maps and explicit opts.
- No traversal order is implied by the base `map` type.
- Empty Maps retain their key and value types, including dimension schemas.
- The support is logically finite even if entries are computed lazily or fetched remotely.

### 4.2 Key types and equality

A key type MUST support stable equivalence (`Key` capability in this draft). Equality must be reflexive, symmetric and transitive, and must remain stable for the lifetime of a Map. Hashing and canonical encodings, where available, MUST be consistent with equality.

Typical key types include strings, integers, nominal identifiers, timestamps, immutable tuples, and immutable Records whose fields are themselves keyable. Record key equality is independent of field declaration order. Nominal identities and dimension compatibility are respected.

Type descriptor values are also keyable. Their key equality is type equality:
structural descriptors compare structurally, union and intersection member
order is insignificant, and nominal descriptors preserve declaration identity.
The descriptor `list<float>` is a valid Type key regardless of whether List
or Float values are admissible keys. A compound key such as
`{name: str, signature: type}` can identify an intrinsic implementation and
its complete argument/result signature. Internal indexes need not be portable;
serialized type expressions resolve nominal references in their environment.

Approximate equality, distance tolerances and collation that conflates distinct coordinates MUST NOT silently determine key identity. They may be used for explicit matching, normalization or sorting.

Floating-point key behavior requires a deliberate policy. A conservative initial rule is to support finite, canonicalized floating coordinates through a keyable refinement (normalizing signed zero, excluding NaN and infinities) rather than allow arbitrary `float` values as keys. The exact numerical contract is open.

### 4.3 Lookup and enumeration

The primary lookup operation returns an opt:

```text
lookup<K: Key, V>(map<K, V>, K) -> opt<V>
keys<K, V>(map<K, V>)            -> set<K>
values<K, V>(map<K, V>)          -> bag<V>
count<K, V>(map<K, V>)           -> int
containsKey<K, V>(map<K, V>, K)  -> bool
```

Here `set<K> = map<K, null>` is an alias, not a separate keyed collection type.
Enumeration of an unordered Map carries no positional guarantee.
`entries` may expose a key-preserving Map of entry records; conversion to an ordered List requires an order or an explicitly selected enumeration policy.

A complete Map application `m(k)` is equivalent to `lookup(m, k)`. Missing keys yield `None`, rather than a key error or a fabricated default.
`require(m, k)` may provide strict lookup, returning `V` or reporting a missing-key error.

### 4.4 Common specializations

| Concept | Representation |
| --- | --- |
| Dictionary | `map<str, V>` |
| Set | `map<K, null>` |
| Multimap | `map<K, bag<V>>` or `map<K, list<V>>` |
| Indexed table | `map<PrimaryKey, record>` |
| Time series | `map<timestamp, V>` |
| Labeled metric vector | `map<Labels, float>` |
| Multidimensional series | `map<{host: Host, time: timestamp}, V>` |
| Sparse matrix | `map<{row: int, col: int}, V>` |
| Histogram | `map<Bucket, int>` |
| Grouped collection | `map<GroupKey, map<K, V>>` |
| Zero-dimensional collection | `map<null, V>` |

These representations share the same algebra. A particular application may impose additional constraints, such as a complete grid, nonoverlapping histogram buckets or an implicit zero outside a sparse matrix's support. Such semantics MUST be declared; they are not properties of all Maps.

## 5. Dimensions and coordinate domains

### 5.1 Three layers

A dimension identifies a coordinate role in a key schema. A dimension has an identity, a coordinate domain, and capabilities that determine meaningful operations.

| Layer | Example |
| --- | --- |
| Representation | `str` |
| Coordinate type/domain | `Hostname` |
| Dimension identity | `sourceHost` or `destinationHost` |

Two dimensions can use the same representation and coordinate type without being the same dimension. For example, source and destination hostnames have different roles.

```jel
map<{source: Hostname, destination: Hostname}, Bytes>
```

Dimension alignment MUST compare identities and compatible coordinate domains, not merely representation types. Explicit renaming, rebinding or conversion establishes otherwise absent compatibility.

### 5.2 Key schemas

A scalar key can be treated as a single anonymous coordinate domain for lookup, sorting and exact matching. For automatic dimensional alignment, a dimension identity must be known; two unrelated anonymous scalar key domains MUST NOT be matched to named dimensions merely because their representation types agree.

A closed coordinate Record provides a fixed set of named dimensions:

```jel
map<{region: Region, host: Hostname, time: timestamp}, float>
```

This draft uses the following provisional convention:

- A closed Record used directly as a Map key is interpreted as a coordinate Record, with one dimension per field.
- Field names provide local dimension identities by default. Explicit dimension declarations can provide qualified identities shared between schemas. A local name alone is not evidence that independently qualified dimensions are equivalent.
- A nominal or explicitly opaque key type may encapsulate a structured coordinate without exposing its fields as separate dimensions.
- Named dimension order is not part of key identity. Projection and matching operate on dimension identities, not declaration order.
- Open Record or arbitrary label-set keys support exact whole-key lookup initially; named-dimensional projection and joins require a known schema or an explicit matching contract.
- The zero-dimensional key type is `null`. A zero-dimensional Map has either no entries or one entry at `null`.

Dimension declarations and the exact syntax for annotating identities remain open. The key schema is part of the Map's semantic type, not inferred afresh from its current values.

### 5.3 Capabilities

Every dimension supplies equality and a valid coordinate domain. Other capabilities are composable contracts, not mutually exclusive dimension classes.

| Capability | Conceptual operation | Meaning |
| --- | --- | --- |
| `Equatable` / `Key` | `equal(a, b) -> bool` | Stable coordinate identity. |
| `PartialOrder` | `comparePartial(a, b) -> opt<Ordering>` | Coordinates may be incomparable. |
| `Ordered` | `compare(a, b) -> Ordering` | A total semantic order. |
| `Discrete` | `next(a)`, `previous(a)` | Adjacent coordinates, if defined. |
| `Metric<D>` | `distance(a, b) -> D` | Nonnegative distance in a distance type `D`. |
| `Affine<D>` | `difference(b, a) -> D`, `translate(a, d) -> C` | Displacement and translation. |
| `Periodic<D>` | `period`, canonicalization | Coordinates repeat after a period. |
| `Hierarchical` | `ancestors(a)`, `isAncestor(a, b)` | Ancestry relationships. |
| `Contains<P>` | `contains(a, p) -> bool` | Coordinate containment. |
| `Overlapping` | `overlaps(a, b) -> bool` | Overlap of coordinates or regions. |
| `Enumerable` | Enumerate admissible coordinates | A finite domain with a supported enumeration. |

`C` denotes the coordinate type. `D` denotes a distance or displacement type as appropriate to the capability. Distances and signed displacements need not have the same type.

A proper metric is symmetric, nonnegative, satisfies the triangle inequality, and is zero precisely for equal coordinates. An unbounded affine domain should satisfy `translate(a, difference(b, a)) = b` under exact arithmetic; bounded domains may need a partial translation operation. A total ordering must agree with key equality if used to identify unique keys. A separate sort comparator may group distinct keys into ties but does not change equality.

`Discrete` does not mean uniformly spaced. `Metric` does not imply a total order. `Affine` does not necessarily supply a scalar interpolation fraction: interpolation may require additional arithmetic on displacements and values. Hierarchical relationships need not form a tree; a unique-parent operation requires a stronger contract.

### 5.4 Illustrative dimensions

| Coordinate domain | Order | Discrete | Metric | Affine | Other properties |
| --- | --- | --- | --- | --- | --- |
| Hostname | — | — | — | — | Nominal identity |
| Severity | Total | Yes | Not inherent | — | Finite ordinal domain |
| Int index | Total | Yes | Yes | Yes | Potential bounds |
| Timestamp | Total | Representation-dependent | Yes | Yes | Duration displacement |
| Calendar date | Total | Yes | Calendar-day metric | With day displacement | Calendar semantics |
| Temperature | Total | Representation-dependent | Yes | Yes | Units, origin |
| Time of day | No inherent linear order | Representation-dependent | Cyclic | Not ordinary affine | Periodic |
| Filesystem path | Ancestry partial order | — | Optional | — | Hierarchical |
| Geographic point | — | — | Yes | Not inherent | Spatial |
| Cartesian point | — | — | Yes | Yes | Vector displacement |
| Interval | No inherent total order | — | Optional | Optional | Containment, overlap |

A representation can support additional comparisons without granting those comparisons semantic meaning to every dimension. For example, a hostname can be explicitly sorted lexicographically without defining a natural semantic distance between hosts.

### 5.5 Domain and sampling properties

A dimension domain describes possible coordinates. Its metadata may include bounds, admissibility predicates, finite cardinality, enumerability, unit, origin, resolution, scale, period and topology.

A Map describes observed or defined coordinates. Its properties may include actual support, coverage, sparsity, regularity, sample grid and ordering guarantees. These are separate from the coordinate domain.

For example, timestamps may have nanosecond resolution while one Map is sampled every minute and another contains irregular events. The resolution belongs to the coordinate representation or domain; the sampling grid belongs to the Map or to an explicit sampling operation.

A multidimensional domain may also have constraints between coordinates. The product of its individual coordinate domains is not necessarily the set of valid keys, and a Map need not contain every valid key.

### 5.6 Dimension transformations

| Transformation | Example | Map consequence |
| --- | --- | --- |
| Rename or rebind | `host` to `source` | Preserve values and change identity explicitly. |
| Bijective conversion | Celsius to Kelvin, under exact semantics | Rekey without collisions. |
| Shift | `time + 1h` | Rekey; may fail at domain boundaries. |
| Quantize or bucket | Timestamp to hour | Many-to-one; group or resolve collisions. |
| Roll up | City to country | Many-to-one aggregation or grouping. |
| Project | Drop a key dimension | Potential collisions. |
| Expand | Date to a sampling grid | One-to-many; explicit expansion. |
| Canonicalize | Normalize an angle | Can identify previously distinct representations; enforce key equality. |

The transformation's cardinality determines the appropriate Map operation. A coordinate transformation is not automatically a lossless change of representation.

## 6. Unary Map algebra

### 6.1 Primitive operations

The effect of a Map operation can be described independently in terms of its key schema, its support, and its values.

| Operation | Key schema | Support | Values |
| --- | --- | --- | --- |
| `map` | Same | Same | Transformed |
| `filter` | Same | Subset | Preserved |
| `restrict`, `exclude` | Same | Intersection or difference | Preserved |
| `rekey` | May change | Image of original keys | Preserved or explicitly combined |
| `group` | Projected | Observed groups | Nested Maps |
| `flatten` | Combined | Observed coordinate combinations | Unwrapped |
| `reduce` | Removed | Not applicable | One aggregate result |
| `reduceOver` | Projected | Observed groups | Aggregated |
| `window` | Same | Same, by default | Neighborhood collections |
| `sort` | Same | Same | Preserved |

Conceptual signatures (ordering and other refinements are omitted):

```text
map<K, V, R>(map<K, V>, (V, K) -> R) -> map<K, R>
filter<K, V>(map<K, V>, (V, K) -> bool) -> map<K, V>
restrict<K, V>(map<K, V>, set<K>) -> map<K, V>
exclude<K, V>(map<K, V>, set<K>) -> map<K, V>
rekey<K, L: Key, V>(map<K, V>, (K, V) -> L) -> map<L, V>
```

A value transformation returning `opt<R>` produces `map<K, opt<R>>`, not a smaller Map. Removing absent results is a distinct operation, for example `compact(m)`, which retains only `Some` entries and unwraps their values.

### 6.2 Rekeying and collisions

For each original entry `(k, v)`, `rekey` produces `(g(k, v), v)`. The default requires the resulting keys to be unique. Two entries mapping to the same key are an error even if their values are equal.

Collision handling must be explicitly specified. A resolver over an unordered collection should be independent of enumeration order, or receive a declared order. Typical resolvers are `sum`, `min`, `max`, or a custom aggregation; first/last require a defined order.

Rekeying is a forward transformation of existing keys. It differs from function precomposition, which evaluates a Map through a new coordinate mapping (§10.3).

### 6.3 Grouping and flattening

Grouping by a subset `A` of dimensions partitions the existing entries. If `K` has dimensions `A ∪ B`, with `A` and `B` disjoint:

```text
groupByDimensions(map<A + B, V>, A) -> map<A, map<B, V>>
```

Here `A + B` denotes the union of disjoint dimension schemas, not value arithmetic. A group exists precisely when at least one original key projects to that group. The inner keys retain the remaining dimensions. An empty dimension schema is represented by `null`.

```jel
$cpu : map<{region: Region, host: Hostname, time: timestamp}, float>
$grouped := group($cpu, ["region", "host"])
// map<{region: Region, host: Hostname}, map<{time: timestamp}, float>>
```

Grouping by a value-derived key is also supported conceptually, but it does not necessarily remove any original dimensions. It partitions entries according to a classifier while retaining original keys inside each group. This avoids silently losing identity.

`flatten` on nested Maps combines compatible, disjoint outer and inner dimension schemas. Empty inner groups contribute no resulting entries. Therefore `flatten(group(m, A)) = m`, up to order, but grouping an arbitrary flattened nested Map cannot reconstruct empty groups that were lost. Flattening overlapping or opaque key schemas requires an explicit combination function with collision rules.

### 6.4 Reduction and dimensional aggregation

An ordinary reduction eliminates collection identity and returns an aggregate. A dimensional reduction groups by the remaining dimensions and aggregates each group.

```jel
sum($cpu)
// float

sumOver($cpu, ["host"])
// map<{region: Region, time: timestamp}, float>
```

Dimensional reduction is closed over Maps: eliminating every dimension produces `map<null, R>`, not a scalar. Under the observed-group rule, reducing all dimensions of an empty Map yields an empty zero-dimensional Map. An ordinary reduction over an empty collection follows the aggregator's explicit empty-input contract: for example, sum may return its typed additive identity, while minimum may return `None`.

Aggregations over unordered Maps require order-independent semantics. Associative and commutative combination with an identity supports parallel reduction; other order-independent aggregators can also be supported. A sequential fold requires a specified order. Numeric rounding, overflow, NaN and missing-value handling must be part of an aggregator's contract.

### 6.5 Set and merge operations

Map support is itself a Set. Support algebra uses ordinary union, intersection, difference and symmetric difference.

```text
support(restrict(A, keys(B))) = support(A) ∩ support(B)
support(exclude(A, keys(B)))  = support(A) − support(B)
```

`merge(A, B, resolve)` combines entries at the union of supports. For an overlapping key, `resolve` determines the resulting value. A merge without a resolver requires disjoint supports. Set union is a special case where the payload is always `null` and there is no meaningful value conflict.

A merge differs from an alignment: merge selects or combines values into one value type, while alignment retains the corresponding operands for a subsequent operation.

## 7. Key matching and alignment

### 7.1 Three independent stages

Binary Map operations are decomposed into:

1. **Matching:** determine which coordinates correspond.
2. **Alignment:** determine which result coordinates exist and how absent matches are represented.
3. **Value combination:** pair, compare, merge, calculate or aggregate the associated values.

This separation keeps arithmetic, joins, broadcasting and temporal matching consistent.

### 7.2 Alignment of identical key schemas

Let `A : map<K, X>` and `B : map<K, Y>`, with supports `S_A` and `S_B`. Exact key equality supplies the correspondence. The policy determines the output support and the value type.

| Policy | Output support | Pair type | Requirement |
| --- | --- | --- | --- |
| `exact` | `S_A` | `tuple<X, Y>` | `S_A = S_B` |
| `inner` | `S_A ∩ S_B` | `tuple<X, Y>` | None |
| `outer` | `S_A ∪ S_B` | `tuple<opt<X>, opt<Y>>` | None |
| `left` | `S_A` | `tuple<X, opt<Y>>` | None |
| `right` | `S_B` | `tuple<opt<X>, Y>` | None |

All policies require compatible key schemas. Exact alignment checks actual supports, not only key types. Type equality does not imply that two Maps contain the same keys.

Example:

```jel
$a := map {"a": 10, "b": 20, "c": 30};
$b := map {"b": 2,  "c": 3,  "d": 4};
```

| Key | A | B | Inner alignment | Outer alignment |
| --- | ---: | ---: | --- | --- |
| `a` | 10 | — | — | `(Some(10), None)` |
| `b` | 20 | 2 | `(20, 2)` | `(Some(20), Some(2))` |
| `c` | 30 | 3 | `(30, 3)` | `(Some(30), Some(3))` |
| `d` | — | 4 | — | `(None, Some(4))` |

Exact alignment fails. Left alignment retains `a`, `b`, `c` with optional B values. Right alignment retains `b`, `c`, `d` with optional A values.

### 7.3 Combining aligned values

`align` returns a Map of pairs. `zipWith` aligns and invokes a combining function on each pair. The combining function's signature depends on the alignment policy.

```jel
zipWith($a, $b, "inner", func($x, $y) { $x + $y })
// map {"b": 22, "c": 33}

zipWith($a, $b, "outer", func($x, $y) {
    $x(0) + $y(0)
})
// map {"a": 10, "b": 22, "c": 33, "d": 4}
```

The second expression explicitly chooses zero as the default. Neither alignment nor ordinary numeric arithmetic makes that assumption.

### 7.4 Operator lifting

A supported scalar operator can be lifted pointwise over a Map. Scalar broadcasting does not alter support.

```text
(M op x)(k) = M(k) op x
(x op M)(k) = x op M(k)
```

For two Maps with identical key schemas, ordinary binary operators use exact alignment by default:

```text
A op B = zipWith(A, B, exact, op)
```

```jel
$cpu * 100.0        // map<K, float> if $cpu is map<K, float>
$cpu > 0.8          // map<K, bool>
$used / $capacity   // exact support alignment if key schemas agree
```

Comparison and logical operators also lift where their operand types support the corresponding scalar operation. A lifted comparison yields a Map of Booleans, not a single Bool. Whole-Map structural equality is a separate operation, `equal(A, B)`, available when payloads support structural equality.

A Map-valued Bool expression is not implicitly reduced to a scalar predicate. Use an explicit Bool reduction or filtering.

Lifting initially acts on one outer collection layer; additional lifting inside nested collection values requires an explicit transformation. Operator overloading must not reinterpret a nested Map operand as a scalar merely to bypass key alignment.

### 7.5 Key matching beyond equality

Matching strategies can exploit coordinate capabilities:

| Strategy | Required capability or contract |
| --- | --- |
| Exact | Stable equality |
| Previous / next observed coordinate | Total ordering |
| Nearest | Metric or an explicit distance function |
| Tolerance matching | Distance and comparable tolerance |
| Interpolation | Coordinate displacement, interpolation fraction and value interpolation |
| Containment | Compatible containment relation |
| Ancestor | Hierarchy |
| Interval join | Overlap relation |

Approximate matching is always explicit. It must define the output coordinate source, partitioning dimensions, tolerance or admissibility rules, cardinality policy, tie-breaking, and missing-result handling as applicable. A metric alone does not choose a nearest neighbor when several have equal distance.

For example, an as-of join from A to B uses the coordinates of A, searches B for a previous or equal coordinate within each matching partition, and returns a matched or absent B value according to the policy. It does not invent an exact B coordinate at A's timestamp.

Approximate and non-equality matching must not alter key equality. When several matches are permitted, their identity must be represented explicitly, for example as a nested Map indexed by matched keys.

## 8. Broadcasting and multidimensional joins

### 8.1 Schema relationships

For fixed named key schemas, a pair of Maps may have the following relationships. Matching shared dimensions also requires compatible coordinate domains.

| Relationship | Example schemas | Natural operation |
| --- | --- | --- |
| Identical | `(a,b)` and `(a,b)` | Alignment |
| Strict subset | `(a,b)` and `(a)` | Broadcasting |
| Overlapping, incomparable | `(a,b)` and `(b,c)` | Natural join |
| Disjoint | `(a)` and `(b)` | Cartesian product |

The default binary operator does not silently select the latter three operations. A schema mismatch requires an explicit broadcast, join or other coordinate transformation. Scalar broadcasting is the exception.

### 8.2 Broadcasting onto a target support

Broadcasting is a many-to-one lookup that preserves the target support.

```text
broadcast(map<A, V>, set<A + B>) -> map<A + B, V>
```

For each target key `t`, evaluate the source Map at the projection of `t` onto `A`. A strict broadcast fails if any projected target coordinate is absent. Extra source keys need not be used. An optional broadcast returns `map<A + B, opt<V>>`; an inner broadcast may drop unmatched target entries if explicitly requested.

Example:

```jel
$used := map {
    {region: "eu", host: "a"}: 20.0,
    {region: "eu", host: "b"}: 40.0,
    {region: "us", host: "c"}: 30.0
};
$capacity := map {
    {region: "eu"}: 200.0,
    {region: "us"}: 100.0
};
$used / broadcast($capacity, keys($used))
// {eu,a}: 0.1; {eu,b}: 0.2; {us,c}: 0.3
```

Broadcasting does not create every theoretical combination of the dimensions. It uses exactly the supplied target support.

### 8.3 Natural join

For named schemas `A` and `B` with shared dimensions `C = A ∩ B`, a natural inner join combines every pair of existing keys whose projections onto `C` are equal. Its result has schema `A ∪ B`.

```text
join(map<A, X>, map<B, Y>) -> map<A ∪ B, tuple<X, Y>>
```

Under fixed schemas and compatible exact equality, each compatible pair determines one combined key; unique operand keys ensure unique result keys. Additional domain constraints must still hold for combined keys, or the join must fail with an explicit constraint error.

```jel
$hosts    : map<{region: Region, host: Hostname}, HostInfo>
$services : map<{region: Region, service: Service}, ServiceInfo>
join($hosts, $services)
// map<{region: Region, host: Hostname, service: Service},
//     tuple<HostInfo, ServiceInfo>>
```

For identical schemas, a natural inner join reduces to inner alignment. If one schema is a subset of the other, it reduces to an inner broadcast. If schemas are disjoint, the equivalent operation is a Cartesian product; Jel requires an explicit `product` rather than silently permitting a disjoint natural join.

Many-to-many joins can expand support substantially. Cardinality restrictions such as one-to-one or many-to-one should be available as checked contracts. Outer joins over incomparable schemas are deferred: an unmatched entry does not necessarily provide enough coordinates to construct a valid result key. A future design must represent unmatched dimensions explicitly or use another result shape.

### 8.4 Dimension projection as type algebra

The type of a Map operation should reflect its dimension transformation where schemas and selectors are statically known.

```text
KeySchema(group(m, A))       = A
KeySchema(inner(group(m,A))) = KeySchema(m) − A
KeySchema(reduceOver(m, A))  = KeySchema(m) − A
KeySchema(join(a, b))        = KeySchema(a) ∪ KeySchema(b)
```

These transformations are valid only when their corresponding preconditions hold. Dynamic dimension selectors require runtime checking and may yield a less specific static type.

## 9. Ordering, sortedness and windows

### 9.1 Four independent concepts

| Concept | Meaning |
| --- | --- |
| Coordinate order | Semantic relation between values in a dimension. |
| Entry order | A defined traversal sequence of entries in a Map. |
| Sortedness | A guarantee that traversal satisfies a comparison rule. |
| Physical index | A storage or access strategy; not a semantic ordering guarantee. |

A Map with orderable keys need not have an entry order. An ordered Map need not be sorted by keys. A Map can be sorted by a value expression even if its key domain is nominal.

The language retains `map<K, V>` as its sole keyed collection type. Additional guarantees can refine it:

```text
map<K, V> & OrderedEntries
map<K, V> & SortedByKey(comparator)
map<K, V> & SortedBy(comparator)
```

These notations describe proposed type refinements, not distinct collection families or committed syntax. Sortedness implies an entry order; a sorted physical index does not.

### 9.2 Ordered and sorted views

An ordered Map has the same associations as an ordinary Map, plus a permutation of its support. Every existing key occurs exactly once in the traversal sequence. A sorted Map has a traversal sequence satisfying a comparator.

```jel
$hosts ~> sortByKey()
$hosts ~> sortBy(func($v, $k) { $v.cpu })
```

`sortByKey` requires a total semantic key order or an explicitly supplied comparator. Sorting a composite key requires a declared lexicographic dimension priority or another full-key comparator; the existence of an ordered time dimension does not order the entire key schema.

If a comparator has ties, deterministic sorting needs a tie-breaking rule. Stable sorting can preserve the input's traversal order if one exists. An unordered input with unresolved ties has no deterministic traversal guarantee unless a tie-breaker is supplied; the initial strict sort may reject such cases.

### 9.3 Propagation rules

| Operation | Entry-order guarantee | Key-sorted guarantee |
| --- | --- | --- |
| `map` | Preserved | Preserved; value-sortedness not generally preserved |
| `filter`, `restrict`, `exclude` | Preserved as subsequence | Preserved |
| Collision-free `rekey` | Preserved | Preserved only if the key transformation respects the comparator |
| `sort` | Replaced | Established if sorting by key |
| `reverse` | Reversed | Reversed comparator when previously key-sorted |
| `merge`, `align`, `join` | Unspecified by default | Not guaranteed by default |
| `group`, `flatten` | Unspecified by default | Not guaranteed by default |
| `broadcast` | Follows target order only if an ordered target is supplied and the operation promises this | Follows target's key-sorted guarantee if explicitly preserved |

A binary operation may define a separate output-order policy (`left`, `right`, `sorted`, or `unordered`). Left and right policies preserve the corresponding input order where possible; if new keys are introduced, the policy must specify how their positions are determined. Ordering policy is independent of alignment policy.

Structural Map equality compares associations, not traversal order. Comparing traversal sequences explicitly is a separate operation. As a result, optimization and storage changes cannot alter ordinary Map equality.

### 9.4 Coordinate and positional operations

| Coordinate semantics | Entry-sequence semantics |
| --- | --- |
| Lookup by key | Lookup by position |
| Previous observed coordinate | Previous traversed entry |
| Coordinate range | Positional slice |
| Minimum key | First entry |
| Distance window | N-entry window |
| Coordinate displacement | Positional offset |

A time-series Map with keys at `10:00`, `10:05`, and `10:20` can have a ten-minute coordinate window, a two-observation window along the time dimension, or a two-entry window in a chosen traversal order. These are different operations.

For a multidimensional Map, coordinate-based operations partition by all non-selected dimensions and operate on the selected dimension within each partition. They require the appropriate dimension capabilities, not global Map ordering.

A window operation should specify its boundaries (inclusive/exclusive), direction (trailing, leading or centered), whether the anchor is included, and its handling of insufficient samples. The window size must have the proper coordinate-distance or entry-count type. For example, a duration window and a sample-count window are not interchangeable.

## 10. Maps and functions

### 10.1 Shared application semantics

A Map is a callable value with a finite, known, enumerable support. An ordinary function need not expose an enumerable support. The distinction is semantic, not eager versus lazy evaluation or lookup versus computation.

```text
func<K, V>  implements Callable<K, V>
map<K, V>       implements Callable<K, opt<V>> and Enumerable
```

A total function is total at the level of its declared application contract; ordinary evaluation errors, divergence and resource limits are not ruled out merely by its type.

A partial mapping from `K` to `V` can be represented by `func<K, opt<V>>`. The operation using the function specifies whether `None` means an undefined mapping or an absent payload. A Map with optional payloads returns `opt<opt<V>>` on lookup, with the outer opt indicating key presence.

```jel
$population("Amsterdam")      // opt<int> for a map<str, int>
$temperature($t)              // opt<float> for a map<timestamp, float>
$f(3)                         // value of a regular function
```

An `opt<V>` value also participates in application: `x()` strictly unwraps V,
and `x(default)` supplies a lazy fallback of type V. An explicit view as
`func<(),V>` or `func<V,V>` uses ordinary function argument evaluation.

A Map can participate in higher-order operations that accept its callable signature. It cannot automatically substitute for a callable returning an unwrapped `V` unless totality over the relevant domain has been checked or a fallback is provided.

### 10.2 Func composition and value transformation

Composition is ordinary application in succession:

```text
compose(f, g)(x) = f(g(x))
```

For partial mappings, composition is defined only when both applications are defined. A total function returning an optional payload does not automatically make the composition partial.

```jel
$regionOfHost : map<Hostname, Region>
$capacity     : map<Region, float>
$hostCapacity := compose($capacity, $regionOfHost)
// map<Hostname, float>, restricted to hosts with a known capacity
```

This is a dictionary-based value transformation and a many-to-one join through an explicit relation. Because the inner callable is a Map with enumerable support, the composed partial mapping can remain a Map.

For a Map `m` and a total function `f : V -> R`, `compose(f, m)` equals value mapping and preserves support. Composition with a partial `f` restricts the result support by mathematical definition. A strict composition variant requires all original keys to resolve; a value-mapping variant can retain every key with an optional payload. This distinction prevents ordinary `map` from silently dropping entries.

### 10.3 Precomposition, pullback and sampling

For `m : map<K, V>` and `g : J -> K`, precomposition `compose(m, g)` defines a partial mapping from `J` to `V`. Its domain is the preimage of the support of `m` under `g`.

Given a duration `$offset` of one hour:

```jel
$shifted := compose($temperature, func($t) { $t - $offset })
```

This is a coordinate pullback, not a forward rekey. The preimage may contain more coordinates than the original support or may not be enumerable. The result is a general partial function unless a finite enumerable domain can be established.

Sampling or tabulation converts a callable into a Map on a specified finite target support:

```text
sample(set<K>, func<K,V>) -> map<K,V>
```

Sampling a `func<K, opt<V>>` preserves the optional payload at each coordinate. A strict sampling policy requires every requested coordinate to yield `Some` and unwraps the values into a `map<K, V>`. An inner sampling policy drops undefined coordinates.

### 10.4 Dimensional slicing and currying

For Maps with fixed named coordinate Records, complete application looks up one key. Partial application can bind some dimensions and return a Map over the remaining dimensions.

```jel
$cpu : map<{host: Hostname, time: timestamp}, float>
$cpu({host: $h, time: $t})  // opt<float>
$cpu({host: $h})           // map<{time: timestamp}, float>
$cpu({time: $t})           // map<{host: Hostname}, float>
```

The proposed shorthand is valid when the compiler can identify a proper subset of the declared dimensions. A field not present in the schema is an error. A slice with no matching entries is an empty Map of the residual key type. The explicit `slice(m, coordinates)` operation is available when a partial binding is dynamic or when application would be ambiguous; `lookup` always requires a complete key. Open label-set keys use exact lookup unless a slicing contract is declared.

Partial application of a composite-key Map is closely related to grouping/currying. A nested Map represents a family of mappings over the remaining coordinates. Currying and flattening are equivalent on observed nonempty groups under disjoint schemas, not necessarily on arbitrary nested Maps containing empty groups.

### 10.5 Pointwise operations on callables

For compatible total functions `f` and `g`, a lifted operator constructs a new function:

```text
(f op g)(k) = f(k) op g(k)
```

```jel
$f := func($x: int) { $x * $x };
$g := func($x: int) { $x + 1 };
$h := $f + $g;
$h(3)  // 13
```

For general partial functions, pointwise application is defined where both are defined. A global exact-support check is not required or generally possible. This differs deliberately from the strict default for two finite Maps.

For a Map and a total function on its key type, the function is evaluated at the Map's existing coordinates, preserving support. For a Map and a partial function, the strict mixed-operation default requires the function to be defined at every existing coordinate; optional or inner sampling must be selected explicitly otherwise.

```jel
$observed - $expectedModel
// map<K, float> when $expectedModel : func<K, float>
```

A scalar can be viewed as a constant function for pointwise operations. Overloads distinguish Map/Map alignment, Map/function application and ordinary scalar broadcasting by operand type. The grammar and generic overload resolution are not finalized.

### 10.6 Interpolation, fallback and lazy Maps

An interpolation operator constructs a partial function defined on an explicitly described region of a coordinate domain:

```text
interpolate(map<K,V>, Strategy) -> func<K, opt<V>>
```

The function's behavior at sample coordinates, between sample coordinates, at boundaries, in gaps, and outside its supported region must be specified. Extrapolation is not an implicit consequence of interpolation.

A fallback operation evaluates a primary partial mapping and, when undefined, an alternative mapping. The presence of an explicitly stored `None` payload does not trigger a missing-key fallback unless the caller chooses an operation that treats such payloads as missing.

```jel
$lookupWithDefault := fallback($overrides, $defaults)
```

Fallback to a general function can produce a mapping defined outside the original finite support, so it need not return a Map. A fallback between two finite Maps can retain enumerable support equal to their union.

A lazy Map is still a Map if its support and associated value semantics remain stable and enumerable. It may defer individual value computations. Evaluation strategy is not exposed as key identity or used to change application results.

### 10.7 Why Maps remain distinct

| Operation | Map | General callable |
| --- | --- | --- |
| Apply | Yes | Yes |
| Compose | Yes | Yes |
| Pointwise arithmetic | Yes | When signatures support it |
| Partial application | For supported key schemas | For supported signatures |
| Enumerate support | Yes | Not generally |
| Count entries | Yes | Not generally |
| Aggregate all values | Yes | Not generally |
| Compare extensionally | If values support equality | Not generally decidable |
| Serialize as data | If keys and values support it | Not generally |

The shared callable abstraction is useful precisely because it does not erase the stronger finite-domain guarantees of Maps.

## 11. First-class operators and partial application


In Jel, `(+)` is a value. Its type, `operator<Add>`, tells the checker which operation the caller chose. The argument types tell the checker which overload to bind. That distinction lets the engine recognize addition inside `reduce` and still use the ordinary call machinery for functions, Maps and partial applications.

```jel
$add := (+);
$double := (*)(_, 2);

$add(2, 3)                     // 5
$add(2, 3.5)                   // 5.5
reduce([1, 2, 3], $add)        // 6
map([1.5, 3.5], $double)       // [3.0, 7.0]
```

### 11.1 Operator values

Parentheses around a binary operator produce a reference to that operation. Ordinary call syntax invokes the resulting value. Infix syntax keeps its existing precedence and grouping.

| Jel | Meaning |
|---|---|
| `(+)` | The addition operator as a value |
| `(+)(1, 2)` | Apply addition to two arguments |
| `1 + 2` | The same computation in infix form |
| `$gt := (>)` | Bind an operator to a lexical name |
| `$gt(3, 2)` | Call the bound operator |
| `reduce([2, 3, 4], (*))` | Pass multiplication as the callback, producing `24` |
| `zipWith($a, $b, "exact", (+))` | Add corresponding values after exact key alignment |

An operator may be stored in a Record, passed as an argument or returned from a function. These operations preserve its identity whenever the inferred type carries it.

```jel
$ops := {combine: (+), test: (>)};
$chooseCombine := func() { $ops.combine };

$chooseCombine()(2, 5)         // 7
$ops.test(7, 5)               // true
```

This draft covers strict binary arithmetic and comparison operators. `(-)` denotes subtraction. `-x` remains unary negation. `(x + y)` remains grouping. Logical short-circuit forms such as `and` and `or` keep their control-flow semantics. Exposing them as ordinary eager callbacks would evaluate arguments that Jel might otherwise skip.

### 11.2 Identity, signatures and specialization

`operator<Op>` is a **singleton type**. The parameter is a resolved operation identity, such as `Add`, `Mul` or `Gt`. Each such type has exactly one value. A single operator can support many signatures, including signatures constructed from parameterized types. Aliases preserve the resolved declaration, independently of overload order. Matching names do not make separately declared operators equal.

| Question | Answer for integer addition |
|---|---|
| Which operation did the program name? | `operator<Add>` |
| What callable contract does this use require? | `func<(int, int), int>` |
| What did the checker bind? | `Add(int, int) → int` |
| Which code will run? | The selected local code or an equivalent provider implementation |

Use `func<(A, B), R>` for the general two-argument contract. This draft reserves `operator<Op>` for identity. Addition and multiplication have distinct types even when their callable signatures coincide.

#### Infer at the use site

An unannotated binding retains the full operator. Each use independently supplies argument types. The first call cannot fix the overload for every later call.

```jel
$add := (+);
$add(1, 2)                    // Add(int, int) → int
$add(1, 2.5)                  // Add(int, float) → float
$add($latency, $offset)       // resolved from the declared operand types
```

In a higher-order call, the expected callback signature can supply the missing input types. For `reduce([1, 2, 3], (+))`, the two inputs and required result are `int`. The checker binds integer addition before evaluating any element. For `reduce([1, 2, 3], (>))`, the result would be `bool`, so checking fails.

#### Select one signature explicitly

A function ascription supplies the input types and checks the result. It produces a callable view exposing the chosen signature. The checker can retain the known operation in the bound expression for execution and reflection.

```jel
$addInt := (+) : func<(int, int), int>;
$gtMixed := (>) : func<(int, float), bool>;

$addInt(1, 2)                 // 3
$gtMixed(3, 2.5)              // true
$addInt(1, 2.5)               // type error, second argument must be int
```

Check the result after resolving the operands. For example, `(+) : func<(int, int), float>` fails if integer addition returns `int`. The requested output type cannot silently insert a cast.

A parameter declared only as `func<(int, int), int>` can receive addition, multiplication or an ordinary function satisfying that contract. Inside that scope the signature alone cannot justify a sum optimization. A generic parameter `F` with a callable constraint can retain the actual `operator<Add>` identity. The implementation uses this distinction when resolving [callable constraints](impl.md#63-resolve-callable-constraints).

#### One call model

| Expression | Callable type | Argument types | Result type |
|---|---|---|---|
| `(+)(1, 2)` | `operator<Add>` | `int, int` | `int` |
| `(+)(1, 2.5)` | `operator<Add>` | `int, float` | `float` |
| `(>)(1, 2.5)` | `operator<Gt>` | `int, float` | `bool` |
| `$double(3.5)` | `partial<operator<Mul>, _, int>` | `float` | `float` |
| `$prices($sku)` | `map<SKU, Price>` | `SKU` | `opt<Price>` |
| `$f($x)` | `func<A, R>` | `A` | `R` |

Operator application inherits the operation's existing rules. In particular, `(+)($a, $b)` and `$a + $b` for two Maps require the same key compatibility and exact support checks. For an Int and a Float, `(>)($i, $f)` uses the same exact mixed comparison as `$i > $f`.

### 11.3 Partial application

A bare `_` occupying a complete argument slot creates a blank. Each blank is an independent parameter, filled from left to right. Functions, operators and Maps support blanks. Type calls require a value argument; use a function such as `func($x: any) { int($x) }` to defer a cast.

```jel
$double     := (*)(_, 2);
$half       := (/)(_, 2);
$reciprocal := (/)(1, _);
$positive   := (>)(_, 0);
$round2     := round(_, 2);
$getUser    := lookup($users, _);
$bySKU      := $prices(_);

map([1, 2, 3], $double)        // [2, 4, 6]
$values[$positive($)]          // retain positive entries
$withSeven := $f(_, 7, _);
$withSeven(3, 5)               // equivalent to $f(3, 7, 5)
```

`(*)(_, 2)` has type `partial<operator<Mul>, _, int>`. The type records the target type, slot order and captured types. The value carries the actual target and captures. This gives `(*)(_, 2)` and `(*)(_, 100)` the same type, while `(/)(_, 2)` and `(/)(2, _)` have different types.

Supply a complete argument list when forming a partial. `(+)(1)` is an arity error. `(+)(1, _)` requests a partial. The parser rejects `(* 2)`. To refer to a field literally named `_` in an argument position, use an explicit projection such as `._`.

Only choices that depend on the missing arguments need to wait. For example, `$positive` can compare an `int` or a `float` against the captured integer. Its uses can bind different child code. `$prices(_)` captures the Map and waits for a key. Binding some dimensions of a Map, as in `$cpu({host: $h})`, uses Jel’s separate slicing rules.

### 11.4 Reflection and algebraic properties

Reflection distinguishes an operation family from a selected signature.

```jel
type((+))                    // operator<Add>
type((*))                    // operator<Mul>
type($double)                // partial<operator<Mul>, _, int>
describe((+)).overloads       // finite declared overloads
describe((+)).rules           // parameterized signature rules
signature($addInt)            // (int, int) → int
describe($addInt).commutative
describe($addInt).associative
```

The proposed value form of `describe` exposes the operation's public descriptor. For an explicitly selected operator view it also exposes the selected signature and its declared laws. For an unresolved family, `signature` requires further specialization when several signatures remain possible. A partial descriptor can show the target and slot types without exposing captures or closure state.

| Metadata | Meaning for planning |
|---|---|
| Operation ID and signature | Identify the semantics a provider must implement. |
| Commutativity | A proven law may allow swapping values when types, evaluation order and errors permit it. |
| Associativity | A proven law may allow regrouping within its declared domain. |
| Identity element | Can supply the empty result only when the reduction contract permits it. |
| Purity and possible errors | Constrain evaluation, caching and rewrites. |

Attach these properties to a resolved implementation contract. Treat an undeclared law as unknown. Floating-point addition can change with grouping, and checked integer arithmetic can fail at different intermediate steps. Neither operation may be freely reassociated solely because it is called `Add`.

## 12. Time series and other specializations

### 12.1 Temporal collections

A time series is a Map with a temporal coordinate domain, not a different collection type. A multidimensional temporal collection can be represented in flat or nested form:

```jel
map<{host: Hostname, time: timestamp}, float>
map<{host: Hostname}, map<{time: timestamp}, float>>
```

Grouping and flattening connect the representations under the conditions in §6.3. Neither representation requires a global entry order. Temporal functions need ordering and, where appropriate, displacement or distance on the selected time dimension.

The standard library should distinguish operations that often appear together in domain-specific time-series systems:

| Operation | Semantic effect |
| --- | --- |
| `shift` | Translate time coordinates; preserve associated values. |
| `window` | Construct a neighborhood around each existing or requested coordinate. |
| `movingAvg` | Aggregate values in each selected window. |
| `rate` | Estimate change per time unit under an explicit signal/counter contract. |
| `interpolate` | Construct a callable approximation from samples. |
| `resample` | Evaluate a selected interpolation or aggregation policy on a new time grid. |
| `integral` | Aggregate a signal over a coordinate interval using a specified numerical method. |
| `asOf` | Match against previous or next observations with explicit boundary and tolerance rules. |

A generic `rate` must not silently assume counter reset behavior, interpolate gaps or extrapolate endpoints. Counter-specific and gauge-specific rate functions may have distinct contracts.

Given a duration `$period` of five minutes:

```jel
$cpu ~> window("time", $period) ~> map(mean)

$traffic ~> interpolate("time", "linear") ~> sample($grid)
```

These are illustrative compositions. The library must ultimately define precise window, aggregation, interpolation and sampling policies. In the first example, the result can contain options if the chosen mean operation does not define a value for some windows. In the second, the grid supplies complete output coordinates, including partition dimensions when the series is multidimensional.

### 12.2 Tensors and sparse numerical data

A sparse matrix can use two dimensions, such as `row` and `col`. Its support contains only explicitly defined coordinates. A missing entry is not automatically zero.

Elementwise addition uses the ordinary Map alignment rules. A sparse-matrix library may explicitly declare a zero-default interpretation and use outer alignment with zero filling. Matrix multiplication is a contraction over compatible dimensions, not pointwise multiplication. Such operations can be expressed using joins, value multiplication and dimensional aggregation.

### 12.3 Histograms, labels and hierarchies

Histograms may use interval-valued coordinates. Bucket containment, overlap, disjointness and coverage are distinct contracts. A histogram with overlapping buckets cannot be interpreted as a partition without additional information.

An open label-set Map can represent vectors indexed by variable sets of labels. Initially, the complete canonical label set is the key. Operations such as matching on selected labels require a declared label-projection and cardinality contract. Missing labels and empty-string label values must not be conflated without an explicitly selected compatibility policy.

A hierarchical Map can use path-like or organizational coordinates. Ancestor queries, subtree selection and rollups follow the hierarchy capability rather than a particular string representation.

## 13. Type checking and capabilities

### 13.1 Structural inference and dynamic boundaries

Jel should support gradual adoption of types while remaining usable directly on JSON and externally obtained data.

The compiler infers types when possible. A declaration may supply an explicit type, and schema information from external sources may be used when its guarantees are established. Data with unknown structure can be represented by `any` or another broad structural type.

`any` is proposed as the top type. A statically typed operation may not assume that `any` satisfies a narrower type or capability. Explicit checking or a defined dynamic evaluation boundary is required. A dynamic boundary may defer checks to runtime, but it does not change the meaning of the underlying operation.

```jel
type User = {
    id: str,
    name: str,
    age: int,
    email?: str
};

$users : map<str, User> := ...;
```

A field marked `?` may be absent. An optional field and a required field whose value is `opt<T>` are not necessarily equivalent: the latter carries an explicit opt value even when its payload is absent.

The compiler must not infer the result shape from the number of matching entries at runtime. Empty typed collections and singleton typed collections obey the same collection operations as larger collections.

### 13.2 Structural, nominal and refined types

| Declaration (provisional syntax) | Semantics |
| --- | --- |
| `type A = B` | Transparent alias; does not introduce a new semantic type identity. |
| `type A = nominal B` | Distinct nominal identity with an underlying representation. |
| `type A = B where constraint` | Refined type with a checked constraint. |

Structural Record types compare independently of field declaration order. Nominal types are not interchangeable merely because their representations agree:

```jel
type Hostname = nominal str;
type Username = nominal str;
```

`map<Hostname, float>` and `map<Username, float>` have incompatible key domains absent an explicit conversion or matching contract.

A refinement must be established through construction, validation, or a statically justified transformation. Unchecked metadata and observed properties are not type guarantees. General equivalence or implication of arbitrary executable refinement predicates is outside the initial type system.

### 13.3 Subtyping and assignability

Type equality, subtyping, assignability, validation and conversion are separate operations.

An `int` may be a subtype of `number`, and `number` is not thereby a promise that all numeric operations have a common result representation. Numeric promotion and precision rules must be declared separately.

Record subtyping must respect required and optional fields, openness and any nominal identity. The precise width/depth subtyping rules are open. Functions should follow contravariant argument and covariant result principles where their contracts permit substitutability.

For immutable Maps, value-type covariance is a reasonable starting point when the key schema is unchanged. Key types are initially treated invariantly for assignment and automatic alignment because they determine both application inputs and enumerable outputs. A change of key schema or coordinate identity requires an explicit transformation rather than ordinary subtyping.

The full variance rules, union normalization, recursive types and generic constraint solving are not specified by this draft.

### 13.4 Capability-based generics

Capabilities express supported operations and semantic laws. A capability is not just a string tag.

```jel
function nearest<K: Key & Metric<D>, D, V>(
    m: map<K, V>,
    coordinate: K
) -> opt<V> { ... }
```

This signature illustrates constraints, not a fixed declaration grammar. A practical nearest operation additionally needs rules for ties, tolerance and the empty Map.

The same capability mechanism applies across types:

| Capability | Examples |
| --- | --- |
| `Key` | Stable, immutable key equality. |
| `Ordered` | A total semantic comparison of values or coordinates. |
| `Metric<D>` | Distance with associated distance type. |
| `Affine<D>` | Displacement and translation. |
| `Callable<A,R>` | Application signature. |
| `Enumerable` | Finite support or collection enumeration. |
| `OrderedEntries` | Defined traversal order. |
| `Serializable` | A declared external representation. |

`Ordered` and `OrderedEntries` are deliberately different. A Map whose coordinate type supports `Ordered` does not thereby support `OrderedEntries`.

Capability queries must reflect declared or established contracts. The representation of capability implementations, law checking, parameterized capability matching and custom capability declarations is open.

### 13.5 Operators and conversion

Equality uses `==`, and inequality uses `!=`. Jel prefers explicit conversions to broad implicit coercion.

```jel
1 + 2            // 3
1 + "2"          // type error
1 == "1"         // type error under strict scalar equality
true and 1       // type error
int(42)         // 42, checked cast
```

Where multiple numeric types participate, the implementation must define promotion, result type, rounding and exceptional behavior. Until those rules are settled, examples use homogeneous numeric operands.

Runtime type checks may narrow a value only when the necessary guarantee is already established or has been validated. They do not silently perform value conversion.

The implemented conversion rules are shared by `T(value)` and `value ~> T`.
The meta-type call `type(value)` is the reflection exception.

| Operation | Behavior |
| --- | --- |
| Equal or assignable types | Preserve the value; for example, `number(3)` keeps its Int representation. |
| Compatible narrowing | Validate the value at runtime, for example, `int($value)` when `$value : any`. |
| Structural literals | Recursively supply expected List elements, Tuple items, Record fields and Map keys/values. Field names and Tuple arity must match. |
| Callable specialization | An expected `func<A,R>` can bind an operator, partial, Map or Opt to that signature. |
| `opt<T>(value)` | Preserve a compatible Opt, wrap a compatible payload, or construct absence from `none`. Nested Opts preserve each presence layer. |
| `opt(value)`, `opt<T>()` | Infer the payload schema, or construct typed absence. |
| Numeric or Str coercion | No default conversion: `int(1.5)`, `float(1)`, `str(1)` and `int("1")` are errors. |
| Element conversions | No implicit recursive wrapping or coercion: `list<opt<int>>([1])` is an error. |

Ascription (`value : T`) supplies the same expected types but only accepts
assignable values or callable specialization. It never inserts Opt wrapping or
runtime narrowing. Native structural values are validated recursively. Stored
collections are validated by their declared schemas without reading entries;
a cast cannot claim a narrower stored schema by inspecting its contents.
Nominal descriptors retain their declaration identity. Reinterpreting a known
base or a different nominal type requires an explicitly registered conversion;
narrowing `any` to a nominal descriptor validates its declared representation.

Expected types reach nested functions and their results, call arguments,
blocks and lexical aliases. For example:

```jel
type<{xs:list<int>}>({xs: []})
list<func<int,int>>([func($x) { $x }, (+)(_, 1)])
func<int,list<int>>(func($x) { [] })
$xs := [[]]; $xs : list<list<int>>
```

A binding can wait for its first use to supply missing types. Once inferred,
its schema stays fixed; later uses cannot specialize it incompatibly. A named
intrinsic with one matching signature can supply aggregate argument types.
Ambiguous signatures require explicit type information. These checks do not
evaluate user functions, stored values or data intrinsics.

## 14. Type reflection

### 14.1 Type values and type constructors

Built-in type names use lower camel case: `int`, `str`, `list<int>`,
`map<str, int>` and `func<int, int>`. The types of `null`, `none` and
type descriptors are named `null`, `none` and `type`. Declared
nominal names and aliases retain their supplied spelling.

Bare `null` and `none` remain literal values in expressions. Their singleton
types use those same names in annotations and type arguments. Explicit
`type<null>` and `type<none>` literals provide the descriptors as values;
their descriptors use explicit type syntax. A cast uses
the descriptor, for example `type<null>(x)` or `x ~> type<none>`.

The parser distinguishes constructors by their type arguments: bare `map` is
the builtin function, `map(values, callback)` calls it, and `map<K, V>` is a
type value. `func(...) { ... }` constructs a function, while
`func<A, R>` denotes a function type. `type<T>` remains the explicit
embedding of type syntax and does not conflict with `type(value)`.

`type` is the semantic runtime type of type descriptors. Named types such as
`int` and parameterized descriptors such as `list<int>` are first-class values.
`type<T>` explicitly embeds type syntax. Type values can be assigned, passed to functions,
stored in collections and returned from computations.

```jel
type(42)             // int
type("hello")        // str
type([1, 2, 3])      // list<int>, if inferred with that element type
type(null)           // type<null>
type(none)           // type<none>
type(type<null>)     // type
type(type<none>)     // type
type(int)            // type
type(type)           // type

$t := type<map<str, int>>;
$t.key                  // str
$t.value                // int
```

`type` describes runtime descriptors rather than a foundational universe of all mathematical types. This does not imply unrestricted dependent types or a type-theoretic universe containing itself.

A type value known during compilation normally takes one value argument. Calling the meta-type, `type(x)`, performs reflection. Other
descriptors use the checked cast and expected-type inference of `x ~> T`.
`opt<T>` additionally wraps compatible payloads and accepts no arguments to
construct absence.
Casts can supply missing function parameter types or an intrinsic's result
type. They validate runtime narrowing; impossible casts are compilation errors.
Default casts do not coerce `int` to `float` or `str`. Additional conversions
require registered `Cast` intrinsics. Blanks and runtime-dependent type callees
are rejected. Arguments evaluate once and propagate errors in both cases.

`type<T>` explicitly denotes the descriptor described by type syntax, so
`type<{a: int}>` denotes a record with an Int field. `type({a: int})` instead
reflects a record whose field contains the `int` descriptor, returning
`{a: type}`. A pipeline type target remains a checked cast, including
`x ~> type`; the call stage `x ~> type()` performs reflection.

```jel
int($value)
list<number>([1, 2])
func<int, int>(func($x) { $x })
$T := int; $T($value)
type<{name: str}>($record)
```

Named types are ordinary values in the builtin namespace, regardless of
capitalization. This includes declarations supplied by the type resolver,
such as `app.ID`, `app.id` and `lower`. Structural descriptors and names that
conflict with grammar keywords can use `type<T>(value)`. Context fields remain
callable through explicit paths such as `.int(value)` or `.app.ID(value)`.

Parameterized descriptors require their type arguments, for example
`list<int>` or `map<str, int>`. Constructor application checks structural
requirements such as keyability: `map<any, float>` is rejected because `any`
does not guarantee a key contract. First-class generic constructor values and
higher-kinded type support remain open.

### 14.2 Static type, runtime type and observations

Reflection distinguishes several layers of information:

| Layer | Meaning | Example |
| --- | --- | --- |
| Static type | What the compiler can guarantee at the expression site | `number` |
| Runtime type | Semantic type descriptor carried by the value | `int` |
| Declared schema | Structural and domain constraints associated with the value | Nonnegative values, sampling requirements |
| Observed structure | Facts discovered by inspecting a particular value | All current payloads happen to be integers |

Proposed operations:

```text
staticType(expression) -> type        // compiler intrinsic
type(value)            -> type        // runtime descriptor
inferType(value)       -> type        // may inspect values
schema(value)          -> Schema      // proposed descriptor; possibly absent
inspect(value)         -> record      // observed properties
```

`type` MUST NOT require traversing collection contents or evaluating a lazy Map's payloads. Runtime types need not be the narrowest possible types for current contents. A value declared as `map<Hostname, number>` can retain that descriptor even if every current payload is an integer.

`inferType` may examine contents to propose a more specific type. Such observations do not automatically establish a persistent guarantee. A remote or lazy collection may require explicit materialization to infer properties that are not declared.

Reified type parameters are required for core collection types, especially empty and lazy Maps. A typed empty `map<timestamp, float>` must reflect its actual key and value types rather than degrade to an unparameterized `map`.

### 14.3 Reflective descriptors

Type values expose a recursive semantic description. The core representation may be implementation-specific; the public descriptor API is stable and typed.

| Descriptor kind | Typical properties |
| --- | --- |
| Primitive | `name`, `capabilities` |
| List / Bag | `element` |
| Map | `key`, `value`, `dimensions`, `guarantees` |
| Record | `fields`, `open` |
| Tuple | `elements` |
| Func | `parameters`, `result`, `typeParameters`, `constraints`, `effects` |
| Union / intersection | `members` |
| Nominal | `identity`, `representation` |
| Refinement | `base`, `constraints` |
| Abstract | `name`, supported relationships |

Properties are kind-specific: `Map.key` is not a property of all types. A dynamic query over mixed descriptors must discriminate the descriptor kind before relying on kind-specific properties. The type checker may narrow descriptors after such discrimination.

```jel
$t := map<{host: Hostname, time: timestamp}, float>;
$t.kind                    // "map"
$t.key.kind                // "record"
require($t.key.fields, "host").type  // Hostname
$t.value                   // float
```

Descriptor fields contain actual `type` values, not strings encoding their names. The reflective model can itself use Records, Lists, Maps, options and callable signatures.

### 14.4 Record reflection

Given a Record type:

```jel
type User = {
    id: str,
    name: str,
    email?: str,
    age: int
};
```

A descriptor may expose the following structure (shown as Jel data, not JSON):

```jel
{
    kind: "record",
    open: false,
    fields: map {
        "id": {type: str, required: true},
        "name": {type: str, required: true},
        "email": {type: str, required: false},
        "age": {type: int, required: true}
    }
}
```

The field collection has type `map<str, FieldDescriptor>`. Ordinary Map operations query this schema:

```jel
User.fields[.required]
User.fields[.type == str]
User.fields.type
```

A named transparent alias may have display metadata or a source-level name, but that does not make it semantically different from its target type. `describe` must distinguish semantic identity from presentation metadata.

### 14.5 Dimension and capability reflection

A Map descriptor exposes its known dimensions as a Map of descriptors, indexed by local dimension name or another declared identifier. Each descriptor provides dimension identity, coordinate type, and semantic capabilities, plus applicable domain metadata.

```jel
type($cpu).dimensions
```

Illustrative description:

```jel
map {
    "host": {
        identity: "infra.host",
        coordinateType: Hostname,
        capabilities: [Key]
    },
    "time": {
        identity: "core.time",
        coordinateType: timestamp,
        capabilities: [Key, Ordered, Metric<duration>, Affine<duration>]
    }
}
```

Dimension identity strings are illustrative serialized identifiers; the in-language identity may be an opaque value. Capability descriptors, including parameterized instances, are first-class immutable values or a dedicated descriptor kind. Bare names may serve as capability queries rather than concrete instances.

```jel
supports(timestamp, Ordered)          // true
supports(timestamp, Metric<duration>) // true

type($cpu).dimensions[supports($, Ordered)]
```

The final expression queries dimension-level semantics. A coordinate representation that supports a comparison does not imply every dimension using it declares semantic ordering. The `supports` operation therefore accepts an appropriate type or dimension descriptor; those cases must be distinguished by its contract.

### 14.6 Callable reflection

A common application descriptor exposes the argument and result contracts of Maps and functions.

```jel
signature($population)   // str -> opt<int>
signature(sqrt)         // float -> float (if defined with NaN semantics)
```

The callable descriptor should include parameter names and types, arity, generic parameters, capability constraints, result type, partiality and declared effects. A Map can additionally expose its finite-support guarantee and named coordinate schema. Partiality metadata distinguishes an optional payload from an undefined application even when their return types look similar.

Reflection exposes public semantic signatures, not arbitrary closure contents, internal representation, private state or implementation code.

### 14.7 Reflection API

| Operation | Meaning |
| --- | --- |
| `type(v)` | Retrieve the reified runtime type descriptor. |
| `staticType(expr)` | Retrieve the static type without evaluating `expr`. |
| `describe(T)` | Return a structured public descriptor. |
| `equalType(A, B)` | Compare semantic type identities. |
| `isSubtype(A, B)` | Check a supported type relationship. |
| `isAssignable(A, B)` | Check assignment compatibility, where distinct from subtyping. |
| `is(v, T)` | Test whether the value's existing runtime type guarantee establishes membership in `T`. |
| `validate(v, T)` | Check actual data against `T`, returning validation diagnostics. |
| `as(v, T)` | Establish a checked narrower type, or fail; not a conversion. |
| `inferType(v)` | Infer a candidate structural type by inspecting data. |
| `supports(T, C)` | Test a declared capability or capability constraint. |
| `signature(f)` | Obtain the callable application descriptor. |
| `schema(v)` / `inspect(v)` | Obtain declared schema information / observed properties. |

The initial distinction between `is` and `validate` is important: an `list<any>` whose current elements are integers may pass actual-content validation against `list<int>` even when its existing runtime descriptor does not establish that guarantee. A successful checked narrowing may return a value with a refined descriptor. The exact return type of validation diagnostics and behavior on unevaluated data remain open.

The initial API should be small; field selection and descriptor traversal are ordinary Jel operations. `==` and `!=` on scalar Type values use semantic type equality, preserving nominal and operator declaration identity. An explicit `equalType` reflection operation remains a possible extension.

### 14.8 Type transformations

Types admit their own algebra and can be manipulated by library functions:

```jel
union(int, str)
intersection(A, B)
optional(User)
pick(User, ["id", "name"])
omit(User, ["email"])
removeDimensions(type($cpu), ["time"])
```

A type transformation does not transform a value. Removing `time` from a type descriptor constructs a descriptor with a smaller key schema; transforming a particular Map to that schema requires grouping, reduction, collision handling or another valid operation.

Statically known type expressions and dimension selectors may participate in type inference. Arbitrary computed runtime type descriptors do not automatically introduce new compile-time types. The initial system does not require unrestricted dependent types, higher-kinded polymorphism or evaluation of arbitrary program code during type checking.

## 15. Evaluation, errors and interoperability

### 15.1 Evaluation model

Core expressions have pure, immutable value semantics. Implementations may use eager evaluation, lazy evaluation, caching, physical indexes, parallel processing and remote query pushdown when those strategies preserve observable results and guarantees.

A remotely backed Map must have a logically stable snapshot or an explicit consistency contract. It cannot change membership during one evaluation while still claiming ordinary immutable Map semantics. External effects, live streams and mutable state are not part of the pure core Map abstraction.

Optimization must respect explicit ordering guarantees, absence policies, exact key alignment, collision handling, type guarantees and error contracts. Algebraic rewrite rules involving numeric arithmetic or evaluation errors need additional preconditions; purity alone does not justify every rewrite.

### 15.2 Error categories

| Error | Example |
| --- | --- |
| Type error | Applying an arithmetic operator to a string. |
| Capability error | Requesting nearest-coordinate matching without distance semantics. |
| Key schema error | Aligning incompatible dimension identities. |
| Support alignment error | Exact alignment of Maps with different supports. |
| Key collision | Rekeying two entries to the same coordinate without a resolver. |
| Domain constraint error | Producing a coordinate outside its admissible domain. |
| Missing required value | Strict lookup, broadcast or sampling fails to find a value. |
| Validation error | Data does not satisfy the requested type or schema. |
| Numerical error | An operation violates its declared numeric domain or overflow policy. |
| Resource or external error | A computation exceeds limits or a declared external source fails. |

Errors should include relevant operation names, types and dimensions; key-specific errors should identify the offending coordinates where available and safe. Implementations may report a bounded sample of mismatches rather than enumerate an entire large Map.

Absence is not an error by itself. A caller chooses when an absent value is acceptable and when it violates a requirement. Error recovery syntax and the status of errors as first-class values are open.

### 15.3 JSON interoperability

Ordinary JSON import produces Records, Lists, strings, numbers, Booleans and nulls. The JSON numeric import policy and handling of duplicate object member names must be specified; a strict importer should reject ambiguous duplicate names rather than choose an undocumented value.

A Map with string keys and JSON-compatible values can be explicitly encoded as an ordinary JSON object when that encoding preserves the intended key associations. Other Maps need a structured encoding, for example:

```json
{
  "entries": [
    {"key":{"host":"a","time":"2026-12-25T10:00:00Z"},"value":0.4},
    {"key":{"host":"b","time":"2026-12-25T10:00:00Z"},"value":0.8}
  ]
}
```

This is an illustrative interchange shape, not a normative wire format. Preserving typed coordinates, nominal identity, options, entry order or schema guarantees requires a suitable typed encoding or external schema. An untagged JSON object or array cannot in general round-trip all Jel values.

Functions, types and capabilities are not inherently JSON values. Public type descriptions can be exported through a separate versioned schema encoding; serializing executable closure contents is outside scope. A serializer must reject unrepresentable values or apply an explicitly selected lossy policy, never silently reinterpret absence as null or a Map as a Record.

## 16. Illustrative syntax and algebraic laws

### 16.1 Syntax sketch

The design favors compact JSONata-like expressions and library functions before introducing specialized operators for every operation.

| Syntax (provisional) | Intended semantics |
| --- | --- |
| `$x := expr` | Immutable binding in a block. |
| `expr.field` | Field projection, possibly lifted over a collection. |
| `expr[predicate]` | Bool filtering of a collection. |
| `expr.(body)` | Contextual mapping, preserving collection shape. |
| `{field: value}` | Record construction. |
| `[a, b]` | List construction. |
| `map {k: v}` | Map construction. |
| `$m(k)` | Complete key application; returns `opt<V>`. |
| `$m({host: h})` | Partial dimension binding for a suitable fixed key schema. |
| `x ~> $f(args)` | Pass `x` as the first argument of a call. |
| `(a, b) ~> "name"` | Intrinsic call using Tuple element types. |
| `x ~> T` | Checked cast or expected type for inference. |
| `T(x)` | Reflect with `type(x)`; other type values perform checked casts. |
| `type<T>` | First-class type value. |
| `func($x) { expr }` | Func literal. |
| `map<K, V>` | Parameterized type expression. |
| `expr : T` | Type annotation or ascription (not an unchecked cast). |

Examples in this document sometimes use declarations without initializing expressions, `...` as a placeholder, and type signatures in pseudocode. They are explanatory rather than an executable conformance suite. The grammar must define precedence, variable scoping, contextual expressions, type syntax, Record/Map literal ambiguity, generic declarations, pattern matching and indexing before compatibility can be assessed.

### 16.2 Fundamental laws

The following laws use extensional Map equality (order ignored). They hold for well-typed, successful operations under the stated preconditions; floating-point rounding, undefined values, effects, and errors can require narrower conditions.

**Map identity and composition**

```text
map(M, identity) = M
map(map(M, f), g) = map(M, g ∘ f)
support(map(M, f)) = support(M)
```

These use value transformations that preserve support; a key-dependent transformation must retain the appropriate key argument in the composed callback.

**Filter composition**

```text
filter(filter(M, p), q) = filter(M, p ∧ q)
support(filter(M, p)) ⊆ support(M)
```

Predicates must be pure and defined wherever the chosen evaluation order evaluates them. A rewrite must not introduce evaluation errors by evaluating a predicate at an entry where it would not originally have been evaluated.

**Alignment and scalar lifting**

```text
support(align(A, B, inner)) = support(A) ∩ support(B)
support(align(A, B, outer)) = support(A) ∪ support(B)
support(M + c) = support(M)
M + c = map(M, v -> v + c)
```

**Grouping and projection**

```text
flatten(group(M, A)) = M
```

For fixed compatible dimension schemas and no collisions; order is not part of the equality. The reverse law requires the original nested Map to have no empty inner groups and compatible disjoint schemas.

**Dimensional reduction**

```text
reduceOver(reduceOver(M, A, combine), B, combine)
    = reduceOver(M, A ∪ B, combine)
```

Requires disjoint dimension sets, a compatible composable aggregation, and appropriate empty-input and numerical semantics. It is not a law for arbitrary aggregation functions; for example, unweighted mean of group means is not generally the overall mean.

**Application and sampling**

```text
sample(keys(M), M) = M
compose(f, M) = map(M, f)  // for total f
```

Sampling uses strict application and preserves associations. For partial `f`, composition can restrict support, unlike ordinary value mapping.

**Structural equality and order**

```text
equal(sort(M, comparator), M) = true
```

When payloads admit structural equality and sorting succeeds. This says nothing about sequence equality or equality of refined type descriptors.

### 16.3 Worked example

A multidimensional Map contains requests and failures per region and service. Both metrics have the same support after validation.

```jel
$requests := map {
    {region: "eu", service: "api"}: 200.0,
    {region: "eu", service: "db"}: 100.0,
    {region: "us", service: "api"}: 500.0
};
$errors := map {
    {region: "eu", service: "api"}: 4.0,
    {region: "eu", service: "db"}: 6.0,
    {region: "us", service: "api"}: 5.0
};

// Exact alignment; no coordinate is silently dropped.
$perService := $errors / $requests;

// Aggregate numerator and denominator independently before dividing.
$byRegion := sumOver($errors, ["service"])
           / sumOver($requests, ["service"]);

// Keep only regions above the threshold, preserving their region keys.
$alerting := $byRegion[$ > 0.02];
```

| Region | Requests | Errors | Error ratio |
| --- | ---: | ---: | ---: |
| `eu` | 300 | 10 | ≈ 0.03333 |
| `us` | 500 | 5 | 0.01 |

The alerting Map contains only `eu`. Its type is still `map<{region: str}, float>`; neither the number of regions nor the numeric observations change that type.

If a request coordinate is missing from the errors Map, the original pointwise division fails. A user who wants to interpret absent error counters as zero must choose an explicit alignment/fill policy. Division by zero follows the eventual numeric contract, not the alignment policy.

## 17. Public syntax tree in JSON

Jel expressions have a text form and a JSON form. The text form uses operators and paths. The JSON form represents the same syntax tree with ordinary JSON values and operator names as object keys.

```jel
.users[.age >= 18].name
```

```json
{".":[{"[]":[{".":"users"},{">=":[{".":"age"},18]}]},"name"]}
```

Read the outermost key first. The expression selects `name` from the result of filtering `users`. The predicate compares the current user's `age` with the literal number `18`.

The **public syntax tree** defines the structure that parsers, formatters, editors and program generators exchange before name resolution and type checking. [Implementation design](impl.md) covers interpreter data structures and execution plans.

### 17.1 Reading an expression

An ordinary JSON document becomes a Jel expression only when passed to an expression reader. Importing JSON as data never causes evaluation.

| JSON in an expression position | Meaning |
|---|---|
| Number, Bool or `null` | Literal value |
| Str | Builtin reference, such as `"map"` or `"str"` |
| `{"str":"value"}` | Str literal |
| JSON array | List construction. Each item is an expression. |
| Object with exactly one reserved key and no other keys | Operation. The key determines the payload grammar. |
| Any other object | Record construction. Field names are literal strings and field values are expressions. |

For example, the following Record mixes constant data, field access and computation.

```jel
{label: "age", value: .age, adult: .age >= 18}
```

```json
{"label":{"str":"age"},"value":{".":"age"},"adult":{">=":[{".":"age"},18]}}
```

`{"str":"age"}` constructs a Str value. The expression `{".":"age"}`
reads a field: path labels are metadata and stay plain strings. Similarly,
`{"str":"$limit"}` is a Str value and `{"$":"limit"}` reads a variable.
The builtin type `str` is referenced by `"str"`; its explicit type literal is
`{"type":"str"}`. Source Str literals keep their quoted spelling.

#### Reserved keys

A key is reserved if it is one of the fixed form names below, begins with `$`,
or is a nonempty string made entirely of characters from this fixed alphabet.

```text
! % & ( ) * + - . / : ; < = > ? [ ] ^ { | } ~
```

Spaces separate characters in the display. They are outside the alphabet.

| Key family | Purpose | Examples |
|---|---|---|
| Punctuation | Symbolic operators | `+`, `>=`, `.`, `[]`, `()`, `~>` |
| `$` | Context or variable reference | `{"$":null}`, `{"$":"limit"}` |
| `$name` | Call a named variable | `{"$sum":[[1,2,3]]}` |
| Fixed names | Language form | `str`, `type`, `map`, `func`, `literal` |

The complete fixed set is `str`, `type`, `tuple`, `guard`, `none`,
`operator`, `blank`, `literal`, `record`, `func`, `block`, `map`, `and`,
`or` and `not`. An unknown symbolic operator is a syntax error. A well-formed
`$name` call or bare builtin reference is resolved later. Recognition is
independent of the installed standard library. A single-field Record with a
reserved name uses an escape, such as `{"record":{"type":"str"}}`.

Reject duplicate JSON object keys before interpreting the tree. Member order carries no meaning. Sequences whose order matters use arrays.

### 17.2 Operators and paths

In the tables, `E` stands for an expression, `s` for a literal string and `T` for a type expression. An operand list belongs to its operator. An array **inside an operand position** constructs a List.

| Jel | JSON AST | Meaning |
|---|---|---|
| `$` | `{"$":null}` | Current context |
| `$x` | `{"$":"x"}` | Lexically bound variable |
| `map` | `"map"` | Builtin function value |
| `int` | `"int"` | Builtin type value |
| `.age` | `{".":"age"}` | Field of the current context |
| `$user.name` | `{".":[{"$":"user"},"name"]}` | Field projection |
| `.users[.active]` | `{"[]":[{".":"users"},{".":"active"}]}` | Bool filter |
| `.users.(.age * 2)` | `{".()":[{".":"users"},{"*":[{".":"age"},2]}]}` | Contextual projection |
| `-.x` | `{"-":[{".":"x"}]}` | Unary minus |
| `.a - .b` | `{"-":[{".":"a"},{".":"b"}]}` | Subtraction |
| `none` | `{"none":null}` | Absent opt |
| `()` | `{"tuple":[]}` | Empty Tuple |

#### Operand shapes

| Operator | Payload | Rule |
|---|---|---|
| `+`, `*`, `/`, `%` | `[E, E]` | Binary arithmetic |
| `-` | `[E]` or `[E, E]` | Arity selects negation or subtraction |
| `==`, `!=`, `<`, `<=`, `>`, `>=` | `[E, E]` | Comparison |
| `and`, `or` | `[E, E]` | Logical operators |
| `not` | `[E]` | Logical negation |
| `.` | `s` or `[E, s, ...]` | Current field or one or more successive field projections |
| `[]`, `.()` | `[E, E]` | Collection followed by predicate or projection body |
| `()` | `[E, ...]` | Str, Type or callable callee, followed by arguments; a Str callee may take a leading result type selector |
| `~>` | `[E, Stage, ...]` | Input followed by calls, intrinsic names or type values |
| `tuple` | `[E, ...]` | Nonempty Tuple, preserving element order |
| `:` | `[E, T]` | Type ascription |

Nesting determines grouping. Preserve the grouping of binary operators even if the operation appears associative. The checker selects scalar arithmetic, Map alignment or callable lifting from operand types.

```jel
(.age >= $minimum and .active) or $override
```

```json
{"or":[{"and":[{">=":[{".":"age"},{"$":"minimum"}]},{".":"active"}]},{"$":"override"}]}
```

#### Context and paths

In a path array, the first item is always an expression. Every following item is a literal field name. Start with `{".":"account"}` to read `account` from the current context.

```jel
.account.owner.address.city
```

```json
{".":[{".":"account"},"owner","address","city"]}
```

Each filter or contextual projection binds `$` to the current member while evaluating its second operand. A named variable retains its lexical binding. These two trees place the filter in different scopes.

| Source | JSON AST |
|---|---|
| `.users.orders[.active]` | `{"[]":[{".":[{".":"users"},"orders"]},{".":"active"}]}` |
| `.users.(.orders[.active])` | `{".()":[{".":"users"},{"[]":[{".":"orders"},{".":"active"}]}]}` |

The first filters the projected collection. The second filters each user's orders separately. Jel preserves collection shape, so the first expression may fail type checking when each member of the projected collection is itself a List.

### 17.3 Application and pipelines

A named call such as `$sum()` is shorthand for applying a variable. This is why the logical operator `and` uses `and`. The spelling `$and` would refer to a variable. Its payload is always the argument list, even for one argument.

| Source | Compact JSON | Equivalent general application |
|---|---|---|
| `$now()` | `{"$now":[]}` | `{"()":[{"$":"now"}]}` |
| `$f(1, 2)` | `{"$f":[1,2]}` | `{"()":[{"$":"f"},1,2]}` |
| `$sum([1, 2])` | `{"$sum":[[1,2]]}` | `{"()":[{"$":"sum"},[1,2]]}` |
| `$cpu({host: $h})` | `{"$cpu":[{"host":{"$":"h"}}]}` | `{"()":[{"$":"cpu"},{"host":{"$":"h"}}]}` |

A computed callee uses `()` directly. For example, `$factory(1)(2)` becomes `{"()":[{"$factory":[1]},2]}`. The checker decides whether application selects a named intrinsic, invokes a function or operator, looks up a complete Map key, binds a subset of dimensions or applies a known Type value. `int($value)` is `{"()":["int",{"$":"value"}]}` and has the same cast semantics as `$value ~> int`. Calling `type` reflects the argument instead.

A pipeline keeps stages in source order. A call stage receives the preceding
value as its first value argument, after any intrinsic result selector;
its encoded argument list contains only the
arguments written explicitly. The input is evaluated once before that callee
and those arguments. A Str stage, including a lexical constant with a compile-time Str value,
requires a Tuple and invokes the named intrinsic with its elements. The empty
Tuple supplies no arguments. A type
value stage is a checked cast; a lexical constant containing that Type value
can also be used. Runtime-dependent target names or type descriptors cannot
supply static matching information. If a type directly follows an intrinsic stage, it
also supplies a result hint during matching. A known result may still be
cast when no overload returns exactly the requested target type.

```jel
.orders[.status == "completed"]
    .(.quantity * .price)
    ~> $sum()
```

```json
{
  "~>": [
    {
      ".()": [
        {"[]":[{".":"orders"},{"==":[{".":"status"},{"str":"completed"}]}]},
        {"*":[{".":"quantity"},{".":"price"}]}
      ]
    },
    {"$sum":[]}
  ]
}
```

Here `{"$sum":[]}` receives the projected collection. A checker processes the pipeline before checking the arity of its stages.

```json
{"~>":[{"tuple":[1,2]},{"str":"Add"},{"type":"int"}]}
```

This matches `Add` at `(int, int) -> int` and passes only `1, 2`. A type
target can also provide missing types, such as an unannotated function
parameter. The default checked cast supports widening and compatible
runtime narrowing without numeric coercions; an impossible cast is a
compilation error. A runtime value outside the narrowed type is an
evaluation error. Casts with other conversion semantics require a registered
`Cast` intrinsic. Ascription `:` retains its static assignability rules.

### 17.4 Operator references and blank arguments

Preserve the distinction between an operator reference, a direct infix expression and a call. The JSON syntax includes two reserved forms, `operator` for a value and `blank` for an argument slot. General calls keep the existing `()` payload. A lexical variable call keeps its compact `$name` form.

| Source | JSON AST |
|---|---|
| `(+)` | `{"operator":"+"}` |
| `1 + 2` | `{"+":[1,2]}` |
| `(+)(1, 2)` | `{"()":[{"operator":"+"},1,2]}` |
| `(*)(_, 2)` | `{"()":[{"operator":"*"},{"blank":null},2]}` |
| `reduce([1, 2, 3], (+))` | `{"()":["reduce",[1,2,3],{"operator":"+"}]}` |
| `$f(_, 7, _)` | `{"$f":[{"blank":null},7,{"blank":null}]}` |
| `operator<Add>` in a type position | `{"operator":"Add"}` |

The parser accepts an operator token such as `+` as the payload of `operator` when Jel allows it as a value. It resolves the token to the declared operator descriptor. The type form uses the declaration name. Unknown tokens, malformed payloads and blanks outside direct argument slots are errors. An expression under `literal` remains data.

AST serialization records expression structure, including explicit intrinsic applications in compiled expressions. Runtime bindings, captures and host function bodies are not encoded. The implementation resolves strict infix nodes and equivalent explicit calls through the same [call machinery](impl.md#6-callable-matching-and-binding).

Intrinsic implementations are named through the builtin Map `intr`. Its keys
are `{name: str, signature: type}`, including both argument and result types.
The generic call operator `()` selects and calls an entry when its callee is a
Str naming an intrinsic. A Type callee performs a checked cast (or reflection
for `type`); function, operator and Map values follow their application contracts.
For an intrinsic call, static argument types complete the key:

```jel
"Add"(1, 2)
```

```json
{"()":[{"str":"Add"},1,2]}
```

The intrinsic callee must be a nonempty compile-time Str; a lexical alias of
a constant Str is also supported. An optional second operand is an explicit
type value selecting the result:

```json
{"()":[{"str":"test.result"},{"type":"str"},1]}
```

In text, the result selector uses a type value:

```jel
"test.result"(type<str>, 1)
```

The result type participates in matching and is not passed to the kernel.
The remaining argument types match the signature's parameters exactly.
Only these arguments are evaluated, once from left to right, stopping on error.
Selection happens during compilation and bypasses lexical shadowing of `$intr`.
Blanks are invalid in named intrinsic calls; a lexical function can defer or partially apply one.
The result selector disambiguates entries with equal parameters and different
result types. An enclosing result ascription can also supply this context.
Explicit result selectors use type syntax, written `type<T>` in text. When the first kernel
argument is a literal type value, provide a result selector before it to
distinguish its position. Later type values are ordinary arguments. Unresolved or
ambiguous selections are compilation errors. No argument values are read for
matching, and there is no runtime overload selection.

An explicit strict Map lookup followed by a function call is also supported:

```json
{
  "()": [
    {
      "()": [
        "require",
        "intr",
        {"name":{"str":"Add"},"signature":{"type":{"->":[{"tuple":["int","int"]},"int"]}}}
      ]
    },
    1,
    2
  ]
}
```

`require(m, key)` returns a present value or reports a missing-key error;
ordinary Map application and `lookup` continue to return Opts. Literal
intrinsic signature keys determine the selected function's static type.
`intr("Add")(1, 2)` is convenience syntax that uses static call
argument types to complete the key. A function ascription can supply an exact
signature when the result type is needed to disambiguate an overload.
Lowering emits calls with Str callees for direct applications of these
references. Generated calls retain second-operand result selectors, making the complete key recoverable from
syntax when loading compiled JSON.

`"name"` explicitly references a predefined binding, bypassing
local declarations. Bare builtin names and compiler-generated references use
this form. Source `$name` references continue to resolve lexically.

Optimization emits calls to selected named kernels. Parameterized kernels use
named, pure constructors invoked with Str callees, receiving child kernel
functions and immutable parameters. Their output is an ordinary function value. A complete name and
signature key identifies each concrete entry. Reconstructing an executable
expression requires the same intrinsic contracts and type environment.
Kernel selection and runtime inputs remain separate; loading never needs
serialized Go functions or live captures.

### 17.5 Records, Maps and literal data

Use an ordinary object for a Record and `map` for a Map. Each Map entry is an ordered pair of expressions. This allows computed keys, composite coordinates and duplicate-key diagnostics.

```jel
map {
    {host: "a", region: "eu"}: 10,
    {host: "b", region: "eu"}: $load
}
```

```json
{
  "map": [
    [{"host":{"str":"a"},"region":{"str":"eu"}},10],
    [{"host":{"str":"b"},"region":{"str":"eu"}},{"$":"load"}]
  ]
}
```

The entry list preserves construction syntax. It gives the resulting Map no traversal guarantee. Key equality and collision checks use Jel's Map semantics.

#### Escaping operator-shaped data

`literal` quotes an entire JSON subtree. `record` treats only its immediate keys as field names and evaluates the field values as expressions.

| JSON AST | Result as plain JSON |
|---|---|
| `{"+":[1,2]}` | `3` |
| `{"literal":{"+":[1,2]}}` | `{"+":[1,2]}` |
| `{"record":{"+":{"+":[1,2]}}}` | `{"+":3}` |
| `{"literal":{"$":"x"}}` | `{"$":"x"}` |

The distinction matters when a transformation removes fields from a Record. An encoder can always use `record` to prevent a Record with one remaining field from turning into an operation.

### 17.6 Functions and bindings

A parameter is a name without its leading `$`, or an object with `name` and `type`. A function contains an ordered parameter list and one body expression.

```jel
func($x: int, $factor) { $x * $factor }
```

```json
{
  "func": {"params":[{"name":"x","type":"int"},"factor"],"body":{"*":[{"$":"x"},{"$":"factor"}]}}
}
```

A parameter declaration may additionally include `"context": true`. It binds
both its name and the current context `$` inside the function. A function can
have at most one contextual parameter. This JSON-only form represents lowered
filter and projection bodies. Executable output retains inferred parameter
types so it can be checked independently of the source call context.

A block contains zero or more bindings followed by one result expression. Each `:=` pair contains a name or typed declaration in the same form as a parameter, followed by its initializer. The new name is visible to subsequent bindings and the result.

```jel
(
    $minimum : int := 18;
    $adults := .users[.age >= $minimum];
    $adults.{id: .id, name: .name}
)
```

```json
{
  "block": [
    {":=":[{"name":"minimum","type":"int"},18]},
    {":=":["adults",{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]}]},
    {".()":[{"$":"adults"},{"id":{".":"id"},"name":{".":"name"}}]}
  ]
}
```

A binding is valid only in a binding position and cannot declare a contextual
parameter. Parentheses used solely for grouping disappear into the tree structure.

An executable guard has the form
`{"guard":{"predicate":"name","checks":[refs...],"then":expr,"else":expr}}`.
The mandatory predicate names an intrinsic selected by the reference types and
Bool result. Checks refer to raw bindings passed directly to that predicate.
A true result selects the fast branch; false selects the fallback. The builtin
`jel.guard.nativeInt.v1` recognizes native Int values or partials with one native
Int capture without fetching stored scalars. Other predicates can express other
backend requirements. Exactly one branch is evaluated. Both branches are
explicit expressions and participate in traversal, preparation and loading.
This JSON-only form preserves the fallback required by capture-sensitive fusion.

### 17.7 Type expressions

Type positions have their own grammar. A bare string names a type in that
grammar; in an expression position it references a builtin value. Use `type`
to embed a complete type expression as a value, and `str` for a Str literal.

| Jel | JSON in a type position |
|---|---|
| `int` | `"int"` |
| `list<int>` | `{"list":"int"}` |
| `opt<str>` | `{"opt":"str"}` |
| `map<str, int>` | `{"map":["str","int"]}` |
| `{host: Hostname, time: timestamp}` | `{"record":{"host":"Hostname","time":"timestamp"}}` |
| `func<int, bool>` | `{"->":["int","bool"]}` |
| `partial<operator<Add>, _, int>` | `{"partial":[{"operator":"Add"},"_","int"]}` |
| `A \| B` | `{"\|":["A","B"]}` |
| `A & B` | `{"&":["A","B"]}` |

For this draft, unary type constructors take a single type directly. Constructors with several arguments take an array of types. Union and intersection take at least two members.

**Ascription** supplies a type for an empty Map.

```jel
map {} : map<{host: Hostname, time: timestamp}, float>
```

```json
{":":[{"map":[]},{"map":[{"record":{"host":"Hostname","time":"timestamp"}},"float"]}]}
```

Use **a type as a value** when an expression needs a type descriptor.

```json
{"type":{"map":["str","int"]}}
```

`_` is a type placeholder only inside a `partial` slot. Partial types retain
the target type followed by ordered argument slots.

The AST stores names such as `Hostname`. The resolver establishes their identities. A reflective descriptor may additionally expose capabilities, dimensions and guarantees.

### 17.8 Validation and traversal

An expression reader can validate the tree without an input schema or a function registry.

1. Parse JSON while detecting duplicate object keys and retaining numeric precision.
2. In each expression position, apply the classification in [section 17.1](#171-reading-an-expression).
3. Check each reserved form's payload, arity and allowed position.
4. Recurse according to the payload grammar. Skip raw data under `literal`.
5. Resolve names, check types and select operations in a separate pass.

| Input | Expected outcome |
|---|---|
| `{"+":[1]}` | Syntax error. Addition requires two operands. |
| `{"()":[]}` | Syntax error. The callee is missing. |
| `{"$sum":42}` | Syntax error. A named call requires an argument list. |
| `{"map":[[1]]}` | Syntax error. An entry requires a key and a value. |
| `{"!?":[]}` | Syntax error. Unknown symbolic operator. |
| `{"$unknown":[]}` | Valid syntax. Resolve the name in the environment. |
| `{"[]":[[1,2],0]}` | Valid syntax. Type checking rejects a numeric predicate. |
| `{"literal":{"type":"str"}}` | Valid literal data. No operator lookup inside the payload. |

A tree walker should use the same operand rules as the validator. In `{".":[{"$":"user"},"name"]}`, the base is an expression and `"name"` is a field label. In `{"$f":[[1,2]]}`, the call has one argument and the List has two elements.

Possible library operations include `parse`, `format`, `operator`, `children`, `walk` and `rewrite`. A rewrite must preserve the distinction between expression positions, names, types and raw data.

### 17.9 Normalization and round trips

Two accepted JSON trees can describe the same syntax. A canonical writer uses the following rules.

- Prefer `{"$f":[42]}` over `{"()":[{"$":"f"},42]}` when the callee is a variable.
- Combine consecutive field projections into one path array. Keep the initial context access as `{".":"name"}`. Preserve filter and contextual projection boundaries.
- Combine consecutive left-associated pipeline stages in one `~>` list. Keep the pipeline itself in the syntax tree.
- Emit Records as plain objects unless the single-key rule requires `record`.
- Expand `literal` into constant expressions recursively, escaping every operator-shaped Record with `record`. Never evaluate the quoted subtree during expansion.
- Preserve binary grouping, argument order, binding order and Map entry order. Leave algebraic simplification to later passes.

For example, the following input and canonical output describe the same call.

```json
{"()":[{"$":"f"},{".":[{".":[{".":"user"},"address"]},"city"]}]}
```

```json
{"$f":[{".":[{".":"user"},"address","city"]}]}
```

For a valid tree `e`, normalization should be idempotent. Where the text grammar can express the tree, formatting and parsing should reproduce its canonical form.

```text
normalize(normalize(e)) = normalize(e)
normalize(parse(format(e))) = normalize(e)
```

These laws use structural equality. They ignore JSON object member order, source locations, comments and redundant parentheses. Keep source annotations separately so that adding metadata cannot change whether a single-key object is an operator.

### 17.10 Open decisions

- **Numbers.** Decide how to preserve numeric families, decimal scale and integers beyond a reader's exact range. A reader must report any loss of precision.
- **Type grammar.** Settle optional Record fields, generic declarations, refinements and qualified names.
- **Source coverage.** Define text spellings for arbitrary quoted field names and any JSON forms that lack a source equivalent.
- **Versioning.** Decide how callers declare the AST version when exchanging expressions across processes. A versioned outer document could keep individual expression trees compact.

The format describes source, checked and lowered executable expressions using
the same node vocabulary. Compiled JSON contains selected intrinsic references
and constructor applications. Original source can be retained separately.
Encoding live closures, host resources and evaluated values with full runtime
type information is a separate interchange problem.

## 18. Scope and open design decisions

### 18.1 Current design baseline

The following principles consolidate the direction of the language discussed so far:

- Use **Map** as the universal keyed collection name.
- Treat a Map as a finite partial function with unique keys, a stable enumerable support and typed values.
- Preserve collection shape, nesting and key identity by default.
- Distinguish Records, Lists, Maps, absence and explicit null.
- Separate coordinate capabilities from entry ordering and physical storage.
- Make matching, alignment and value combination independent concepts.
- Support explicit dimensional projection, grouping, reduction, broadcasting and joining.
- Unify Map lookup and function application without losing finite-domain guarantees.
- Expose types, dimensions, callable signatures and capabilities through reflection.

### 18.2 Provisional decisions introduced or selected in this draft

To make the specification coherent, this document chooses the following candidate rules where earlier discussions left alternatives open. They are subject to review, not assertions that the language design is finalized.

| Area | Candidate rule |
| --- | --- |
| Default Map arithmetic | Exact support alignment; explicit inner, outer, left or right policy otherwise. |
| Implicit broadcasting | Scalars only; named-dimension broadcasting and Cartesian products explicit. |
| Named dimensions | Closed Record keys expose named dimensions by default; qualified identities and opaque keys are possible. |
| Open labels | Whole-key exact lookup initially; selected-label matching requires a separate contract. |
| Opts | Explicit tagged absence, including nested opts; no general automatic opt lifting. |
| Partial call syntax | Proper subsets of a known fixed coordinate schema produce slices; dynamic ambiguity uses an explicit operation. |
| Map/function arithmetic | Evaluate functions on the Map support; require partial functions to cover that support by default. |
| Func composition | Partial composition restricts the domain; strict and opt-preserving alternatives are separate. |
| Nested arithmetic | Lift one outer layer initially; additional nested lifting explicit. |
| Map ordering | Unordered by default; unary operations preserve valid guarantees; ambiguous binary results do not promise order. |
| All-dimension aggregation | Returns a `map<null,R>`; an empty input produces no observed group. |
| Key types | Stable exact equality; initially conservative floating-point key constraints. |
| Generic variance | Candidate value covariance for immutable Maps; invariant key schema. |
| Runtime reflection | Reified collection descriptors; distinguish existing guarantees from content validation and inference. |
| Dynamic typing | `any` as a broad top type; narrowing or a defined dynamic boundary needed for narrower operations. |
| Syntax | JSONata-inspired syntax with provisional `map {k: v}`, type annotations and type constructors. |

### 18.3 Questions requiring further design

| Topic | Main unresolved questions |
| --- | --- |
| Grammar | Path evaluation scope, key context, predicates versus indexing, partial application, pattern matching, declarations, imports and operator precedence. |
| Type foundations | Exact structural subtyping rules, open records, union/intersection normalization, nominal identity and recursive types. |
| Generics | Dimension-polymorphic signatures, static schema transformations, generic constraints, overload resolution and variance. |
| Numeric semantics | Int precision, decimal and float representations, JSON number import, numeric promotion, division, overflow, NaN and key canonicalization. |
| Dimensions | Namespace/identity model, whether dimension declarations are first-class, custom capabilities, units and domain constraints. |
| Open label schemas | Missing-label semantics, heterogeneous coordinate sets, on/ignoring matching and cardinality checks. |
| Ordering | Exact refinement syntax, sort tie-breaks, propagation across joins and stable enumeration policies. |
| Matching | Standard API for tolerance, cardinality, tie-breaking, approximate joins and outer joins with differing schemas. |
| Temporal library | Timestamp precision, time zones, calendar durations, interpolation, window boundaries and counter-reset semantics. |
| Reflection | Public descriptor schema, capability-instance representation, type equality normalization and recursive descriptor serialization. |
| Validation | Diagnostics, validation of lazy/remote values, trusted versus checked schemas and checked narrowing API. |
| Collection model | Whether Bag and Tuple are primitives or library abstractions; nested Map and List lifting rules. |
| Errors and effects | Error propagation and recovery, effects system, external sources and resource-limit semantics. |
| Interchange | Lossless encoding for typed Maps, options, nominal types and descriptors; JSON compatibility policy. |
| Implementation | See the separate [implementation design](impl.md) for the architecture, planning and host integration. |

The [implementation roadmap](impl.md#8-implementation-roadmap) records the proposed development sequence.

Jel extends JSONata's navigation through hierarchical values into computation over named coordinate domains. Map supplies finite keyed identity; functions supply general application; dimensions supply semantic relationships; and the type system describes and reflects all of them without conflating structure, representation or execution strategy.

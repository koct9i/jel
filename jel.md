# JEL

**Version:** 0.1-draft  
**Status:** Design draft; not an implemented language or a compatibility specification.

## Abstract

Jel is a declarative, expression-oriented language for querying, transforming and computing over structured and multidimensional data.
It takes JSONata as its syntactic and compositional starting point, but replaces implicit sequence behavior with a more predictable value model, introduces a universal keyed collection called `Map`, and makes types, dimensions and capabilities available to reflection.

Jel aims to unify hierarchical JSON navigation, relational transformations, indexed collections, time-series calculations and function composition within one algebra.
The language distinguishes data identity from traversal position, coordinate semantics from storage representation, and finite collections from general callable mappings.

This draft specifies proposed core semantics.
Examples use provisional Jel syntax. 
**MUST**, **MUST NOT**, **SHOULD** and **MAY** describe requirements or recommendations within the proposed design, not claims about an existing implementation.
Decisions identified as open in §16 are not settled.
Choices introduced to make this consolidated draft internally consistent are summarized there as well.

## Contents

1. [Goals and principles](#1-goals-and-principles)
2. [Value and type model](#2-value-and-type-model)
3. [Expressions and navigation](#3-expressions-and-navigation)
4. [Maps](#4-maps)
5. [Dimensions and coordinate domains](#5-dimensions-and-coordinate-domains)
6. [Unary Map algebra](#6-unary-map-algebra)
7. [Key matching and alignment](#7-key-matching-and-alignment)
8. [Broadcasting and multidimensional joins](#8-broadcasting-and-multidimensional-joins)
9. [Ordering, sortedness and windows](#9-ordering-sortedness-and-windows)
10. [Maps and functions](#10-maps-and-functions)
11. [Time series and other specializations](#11-time-series-and-other-specializations)
12. [Type checking and capabilities](#12-type-checking-and-capabilities)
13. [Type reflection](#13-type-reflection)
14. [Evaluation, errors and interoperability](#14-evaluation-errors-and-interoperability)
15. [Illustrative syntax and algebraic laws](#15-illustrative-syntax-and-algebraic-laws)
16. [Scope and open design decisions](#16-scope-and-open-design-decisions)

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
- **Use a common algebra.** Dictionaries, indexed tables, sets, sparse arrays and time series are specializations of `Map`, not independent fundamental collection types.
- **Support reflection.** Types and their semantic descriptors should be inspectable and transformable using ordinary Jel expressions.
- **Keep evaluation declarative.** Core expressions have pure value semantics, allowing lazy evaluation, optimization and remote execution without changing their meaning.

### 1.3 Relationship to JSONata

Jel retains JSONata-inspired syntax but does not promise source or semantic compatibility.

| Feature | Jel direction |
| --- | --- |
| Path navigation | Shape-preserving projection; no automatic flattening or singleton unwrapping. |
| Predicate evaluation | Boolean predicates, without implicit truthiness. |
| Empty result | Explicit absence or an empty collection, according to the operation. |
| JSON objects | Records by default; Maps have distinct semantics. |
| Function composition | First-class functions and pipeline expressions, extended to callable Maps. |
| Grouping and joining | Explicit collection operations with typed key transformations. |
| Type checking | Structural inference, nominal identities where needed, runtime validation at dynamic boundaries. |

## 2. Value and type model

### 2.1 Core types

| Type | Meaning |
| --- | --- |
| `Bool` | Logical value. |
| `Int`, `Float`, `Decimal` | Proposed numeric families, with distinct arithmetic semantics. |
| `Number` | Abstract numeric type covering the supported numeric families. |
| `String` | Text. |
| `Null` | Explicit JSON null; its sole value is `null`. |
| `Unit` | Exactly one value, `unit`; useful for representing presence without payload. |
| `Timestamp`, `Duration` | Time coordinates and displacements. |
| `Record` | Named fields with potentially heterogeneous types. |
| `Tuple<A, B, ...>` | Fixed-length heterogeneous product. |
| `Array<V>` | Ordered, positional collection of values. |
| `Bag<V>` | Unordered collection retaining multiplicity. |
| `Map<K, V>` | Finite collection with unique keys of type `K` and associated values of type `V`. |
| `Option<V>` | A present value or explicit absence. |
| `Function<A, R>` | Callable mapping defined for arguments of type `A`, subject to ordinary evaluation errors. |
| `PartialFunction<A, R>` | Callable mapping which may be undefined for an argument of type `A`. |
| `Type` | First-class descriptor of a semantic type. |
| `Any`, `Never` | Broad unknown/top type and uninhabited bottom type, respectively. |

The exact numeric representations and the status of `Bag` as a primitive or library abstraction remain open. 
`Array`, `Record` and `Map` have distinct public semantics even when they can be encoded in terms of one another.

### 2.2 Records versus Maps

A Record describes an entity or structured value. Field names identify the meaning of individual components; field types need not be the same.

```jel
{name: "Alice", age: 30}
```

A Map describes a family of values indexed by keys. Keys identify members of the family; all values conform to a common value type (possibly a union or `Any`).

```jel
map {"alice" => 30, "bob" => 25}
```

A JSON object is imported as a Record by default.
Converting a Record to a Map, or a Map to a Record, is an explicit operation.
A Map can use non-string keys and need not be representable as a JSON object.

### 2.3 Absence, null, emptiness and errors

`Option<V>` is a tagged sum, with constructors conceptually named `Some(v)` and `None` (`none` in examples). An option is not a sequence, and absence is not an implicit conversion to null or an empty collection.

| Expression or condition | Meaning |
| --- | --- |
| `none` | No value of the expected type is present. |
| `Some(null)` | A value is present, and that value is null. |
| `[]` | An empty Array. |
| `map {}` | An empty Map, with types inferred from context or explicitly provided. |
| `unit` | A present value carrying no information. |
| `0` | A numeric value. |
| `NaN` | An exceptional floating-point value, if supported. |
| Evaluation error | An invalid operation or failed requirement; not an ordinary absent value. |

For `Map<K, Option<V>>`, looking up a missing key yields `None`; looking up an existing key with value `None` yields `Some(None)`. Neither mapping nor serialization may silently erase this distinction.

Options are not implicitly unwrapped or lifted through arbitrary operators in the initial design. A program must handle absence explicitly, using matching, `$unwrap`, `$orElse`, or another operation with a declared missing-value policy.

### 2.4 Collection semantics

| Collection | Identity | Traversal | Multiplicity |
| --- | --- | --- | --- |
| Record | Field name | Not semantically significant | Unique field names |
| Tuple | Fixed position | Defined | Values may repeat |
| Array | Position | Defined | Values may repeat |
| Bag | No individual key | Unspecified | Values may repeat |
| Map | Explicit key | Unspecified unless guaranteed | Keys unique; values may repeat |

A Bag preserves repeated values, not the identities of individual occurrences.
A Set is represented by `Map<K, Unit>`; it requires keyable elements.

## 3. Expressions and navigation

### 3.1 Expression-oriented syntax

Jel inherits JSONata-style variables, path expressions, predicates, function literals and the pipeline operator.

```jel
(
    $active := users[active = true];
    $active.{id: id, name: name}
)
```

A block evaluates to its final expression. Variable bindings are immutable within the core language. `$` denotes the current context value in contextual expressions; the exact scope rules and key-context syntax are deferred to the grammar.

### 3.2 Shape-preserving navigation

Field projection over a Record accesses a field. Field projection over an Array or Map applies the field access to each immediate member, preserving the outer collection structure.

```jel
[{name: "Alice"}, {name: "Bob"}].name
// ["Alice", "Bob"]

[{name: "Alice"}].name
// ["Alice"]

([] : Array<{name: String}>).name
// [] : Array<String>
```

For a Map:

```jel
$users : Map<UserID, {name: String, age: Int}>
$users.name
// Map<UserID, String>
```

Rules:

- A required Record field has its declared type. An optional field access returns `Option<T>`.
- An unknown field of a closed Record is a type error; access to an open or dynamic Record may require a runtime check or a dynamic field-access operation.
- Projection over an Array preserves the length and positions. Projection over a Map preserves its support, key type and any traversal order.
- Optional projected values remain explicit options, rather than disappearing from the collection.
- Nested collections do not implicitly flatten or recursively descend through arbitrary levels. Explicit transformations express changes in nesting.

### 3.3 Predicates and construction

A collection predicate MUST evaluate to `Bool`. Filtering a Map retains the keys of matching entries. Filtering an Array preserves relative order and produces a new positional collection.

```jel
users[age >= 18]
$cpu[$ > 0.8]
```

The latter predicate tests each Map value. A key-dependent predicate can use the explicit two-argument `$filter(m, function($v, $k) {...})` form.

Record and Array construction use JSON-like syntax. Map construction uses provisional `map {key => value, ...}` syntax. Duplicate Record fields and duplicate Map keys are errors unless an explicitly defined construction operation resolves them.

No ordinary navigation, construction or filter operation unwraps a singleton collection. Flattening, positional indexing and selection by coordinate are separate operations.

### 3.4 Composition and pipelines

```jel
orders[status = "completed"]
    .(quantity * price)
    ~> $sum()
```

The pipeline passes the preceding value to the next callable operation. It is not function composition on its own: `$compose(f, g)` constructs a new callable, whereas `x ~> f()` applies a callable to a value.

Operators are type-directed. In particular, logical operators require Boolean operands, and numeric operators do not coerce strings to numbers. Map and function operator lifting is specified in §§7 and 10.

## 4. Maps

### 4.1 Definition

A `Map<K, V>` is a finite partial function from an admissible key domain `K` to values of type `V`.

In mathematical notation, `M : K ⇀ V`.

`support(M) = { k ∈ K | M is defined at k }` is finite and enumerable. The admissible key domain may itself be large, infinite in the abstract model, or not enumerable. It is independent of the actual support of any Map.

The following properties hold:

- Every key in the support has exactly one value.
- Keys are immutable and have stable, exact key equality.
- The support is a set, not a bag.
- Values can be any valid value of the declared value type, including nested Maps and explicit options.
- No traversal order is implied by the base `Map` type.
- Empty Maps retain their key and value types, including dimension schemas.
- The support is logically finite even if entries are computed lazily or fetched remotely.

### 4.2 Key types and equality

A key type MUST support stable equivalence (`Key` capability in this draft). Equality must be reflexive, symmetric and transitive, and must remain stable for the lifetime of a Map. Hashing and canonical encodings, where available, MUST be consistent with equality.

Typical key types include strings, integers, nominal identifiers, timestamps, immutable tuples, and immutable Records whose fields are themselves keyable. Record key equality is independent of field declaration order. Nominal identities and dimension compatibility are respected.

Approximate equality, distance tolerances and collation that conflates distinct coordinates MUST NOT silently determine key identity. They may be used for explicit matching, normalization or sorting.

Floating-point key behavior requires a deliberate policy. A conservative initial rule is to support finite, canonicalized floating coordinates through a keyable refinement (normalizing signed zero, excluding NaN and infinities) rather than allow arbitrary `Float` values as keys. The exact numerical contract is open.

### 4.3 Lookup and enumeration

The primary lookup operation returns an option:

```text
lookup<K: Key, V>(Map<K, V>, K) -> Option<V>
keys<K, V>(Map<K, V>)            -> Set<K>
values<K, V>(Map<K, V>)          -> Bag<V>
count<K, V>(Map<K, V>)           -> Int
containsKey<K, V>(Map<K, V>, K)  -> Bool
```

Here `Set<K> = Map<K, Unit>` is an alias, not a separate keyed collection type.
Enumeration of an unordered Map carries no positional guarantee.
`entries` may expose a key-preserving Map of entry records; conversion to an ordered Array requires an order or an explicitly selected enumeration policy.

A complete Map application `m(k)` is equivalent to `$lookup(m, k)`. Missing keys yield `None`, rather than a key error or a fabricated default.
`$require(m, k)` may provide strict lookup, returning `V` or reporting a missing-key error.

### 4.4 Common specializations

| Concept | Representation |
| --- | --- |
| Dictionary | `Map<String, V>` |
| Set | `Map<K, Unit>` |
| Multimap | `Map<K, Bag<V>>` or `Map<K, Array<V>>` |
| Indexed table | `Map<PrimaryKey, Record>` |
| Time series | `Map<Timestamp, V>` |
| Labeled metric vector | `Map<Labels, Float>` |
| Multidimensional series | `Map<{host: Host, time: Timestamp}, V>` |
| Sparse matrix | `Map<{row: Int, col: Int}, V>` |
| Histogram | `Map<Bucket, Int>` |
| Grouped collection | `Map<GroupKey, Map<K, V>>` |
| Zero-dimensional collection | `Map<Unit, V>` |

These representations share the same algebra. A particular application may impose additional constraints, such as a complete grid, nonoverlapping histogram buckets or an implicit zero outside a sparse matrix's support. Such semantics MUST be declared; they are not properties of all Maps.

## 5. Dimensions and coordinate domains

### 5.1 Three layers

A dimension identifies a coordinate role in a key schema. A dimension has an identity, a coordinate domain, and capabilities that determine meaningful operations.

| Layer | Example |
| --- | --- |
| Representation | `String` |
| Coordinate type/domain | `Hostname` |
| Dimension identity | `sourceHost` or `destinationHost` |

Two dimensions can use the same representation and coordinate type without being the same dimension. For example, source and destination hostnames have different roles.

```jel
Map<{source: Hostname, destination: Hostname}, Bytes>
```

Dimension alignment MUST compare identities and compatible coordinate domains, not merely representation types. Explicit renaming, rebinding or conversion establishes otherwise absent compatibility.

### 5.2 Key schemas

A scalar key can be treated as a single anonymous coordinate domain for lookup, sorting and exact matching. For automatic dimensional alignment, a dimension identity must be known; two unrelated anonymous scalar key domains MUST NOT be matched to named dimensions merely because their representation types agree.

A closed coordinate Record provides a fixed set of named dimensions:

```jel
Map<{region: Region, host: Hostname, time: Timestamp}, Float>
```

This draft uses the following provisional convention:

- A closed Record used directly as a Map key is interpreted as a coordinate Record, with one dimension per field.
- Field names provide local dimension identities by default. Explicit dimension declarations can provide qualified identities shared between schemas. A local name alone is not evidence that independently qualified dimensions are equivalent.
- A nominal or explicitly opaque key type may encapsulate a structured coordinate without exposing its fields as separate dimensions.
- Named dimension order is not part of key identity. Projection and matching operate on dimension identities, not declaration order.
- Open Record or arbitrary label-set keys support exact whole-key lookup initially; named-dimensional projection and joins require a known schema or an explicit matching contract.
- The zero-dimensional key type is `Unit`. A zero-dimensional Map has either no entries or one entry at `unit`.

Dimension declarations and the exact syntax for annotating identities remain open. The key schema is part of the Map's semantic type, not inferred afresh from its current values.

### 5.3 Capabilities

Every dimension supplies equality and a valid coordinate domain. Other capabilities are composable contracts, not mutually exclusive dimension classes.

| Capability | Conceptual operation | Meaning |
| --- | --- | --- |
| `Equatable` / `Key` | `equal(a, b) -> Bool` | Stable coordinate identity. |
| `PartialOrder` | `comparePartial(a, b) -> Option<Ordering>` | Coordinates may be incomparable. |
| `Ordered` | `compare(a, b) -> Ordering` | A total semantic order. |
| `Discrete` | `next(a)`, `previous(a)` | Adjacent coordinates, if defined. |
| `Metric<D>` | `distance(a, b) -> D` | Nonnegative distance in a distance type `D`. |
| `Affine<D>` | `difference(b, a) -> D`, `translate(a, d) -> C` | Displacement and translation. |
| `Periodic<D>` | `period`, canonicalization | Coordinates repeat after a period. |
| `Hierarchical` | `ancestors(a)`, `isAncestor(a, b)` | Ancestry relationships. |
| `Contains<P>` | `contains(a, p) -> Bool` | Coordinate containment. |
| `Overlapping` | `overlaps(a, b) -> Bool` | Overlap of coordinates or regions. |
| `Enumerable` | Enumerate admissible coordinates | A finite domain with a supported enumeration. |

`C` denotes the coordinate type. `D` denotes a distance or displacement type as appropriate to the capability. Distances and signed displacements need not have the same type.

A proper metric is symmetric, nonnegative, satisfies the triangle inequality, and is zero precisely for equal coordinates. An unbounded affine domain should satisfy `translate(a, difference(b, a)) = b` under exact arithmetic; bounded domains may need a partial translation operation. A total ordering must agree with key equality if used to identify unique keys. A separate sort comparator may group distinct keys into ties but does not change equality.

`Discrete` does not mean uniformly spaced. `Metric` does not imply a total order. `Affine` does not necessarily supply a scalar interpolation fraction: interpolation may require additional arithmetic on displacements and values. Hierarchical relationships need not form a tree; a unique-parent operation requires a stronger contract.

### 5.4 Illustrative dimensions

| Coordinate domain | Order | Discrete | Metric | Affine | Other properties |
| --- | --- | --- | --- | --- | --- |
| Hostname | — | — | — | — | Nominal identity |
| Severity | Total | Yes | Not inherent | — | Finite ordinal domain |
| Integer index | Total | Yes | Yes | Yes | Potential bounds |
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
map<K, V, R>(Map<K, V>, (V, K) -> R) -> Map<K, R>
filter<K, V>(Map<K, V>, (V, K) -> Bool) -> Map<K, V>
restrict<K, V>(Map<K, V>, Set<K>) -> Map<K, V>
exclude<K, V>(Map<K, V>, Set<K>) -> Map<K, V>
rekey<K, L: Key, V>(Map<K, V>, (K, V) -> L) -> Map<L, V>
```

A value transformation returning `Option<R>` produces `Map<K, Option<R>>`, not a smaller Map. Removing absent results is a distinct operation, for example `$compact(m)`, which retains only `Some` entries and unwraps their values.

### 6.2 Rekeying and collisions

For each original entry `(k, v)`, `rekey` produces `(g(k, v), v)`. The default requires the resulting keys to be unique. Two entries mapping to the same key are an error even if their values are equal.

Collision handling must be explicitly specified. A resolver over an unordered collection should be independent of enumeration order, or receive a declared order. Typical resolvers are `sum`, `min`, `max`, or a custom aggregation; first/last require a defined order.

Rekeying is a forward transformation of existing keys. It differs from function precomposition, which evaluates a Map through a new coordinate mapping (§10.3).

### 6.3 Grouping and flattening

Grouping by a subset `A` of dimensions partitions the existing entries. If `K` has dimensions `A ∪ B`, with `A` and `B` disjoint:

```text
groupByDimensions(Map<A + B, V>, A) -> Map<A, Map<B, V>>
```

Here `A + B` denotes the union of disjoint dimension schemas, not value arithmetic. A group exists precisely when at least one original key projects to that group. The inner keys retain the remaining dimensions. An empty dimension schema is represented by `Unit`.

```jel
$cpu : Map<{region: Region, host: Hostname, time: Timestamp}, Float>
$grouped := $group($cpu, ["region", "host"])
// Map<{region: Region, host: Hostname}, Map<{time: Timestamp}, Float>>
```

Grouping by a value-derived key is also supported conceptually, but it does not necessarily remove any original dimensions. It partitions entries according to a classifier while retaining original keys inside each group. This avoids silently losing identity.

`flatten` on nested Maps combines compatible, disjoint outer and inner dimension schemas. Empty inner groups contribute no resulting entries. Therefore `flatten(group(m, A)) = m`, up to order, but grouping an arbitrary flattened nested Map cannot reconstruct empty groups that were lost. Flattening overlapping or opaque key schemas requires an explicit combination function with collision rules.

### 6.4 Reduction and dimensional aggregation

An ordinary reduction eliminates collection identity and returns an aggregate. A dimensional reduction groups by the remaining dimensions and aggregates each group.

```jel
$sum($cpu)
// Float

$sumOver($cpu, ["host"])
// Map<{region: Region, time: Timestamp}, Float>
```

Dimensional reduction is closed over Maps: eliminating every dimension produces `Map<Unit, R>`, not a scalar. Under the observed-group rule, reducing all dimensions of an empty Map yields an empty zero-dimensional Map. An ordinary reduction over an empty collection follows the aggregator's explicit empty-input contract: for example, sum may return its typed additive identity, while minimum may return `None`.

Aggregations over unordered Maps require order-independent semantics. Associative and commutative combination with an identity supports parallel reduction; other order-independent aggregators can also be supported. A sequential fold requires a specified order. Numeric rounding, overflow, NaN and missing-value handling must be part of an aggregator's contract.

### 6.5 Set and merge operations

Map support is itself a Set. Support algebra uses ordinary union, intersection, difference and symmetric difference.

```text
support(restrict(A, keys(B))) = support(A) ∩ support(B)
support(exclude(A, keys(B)))  = support(A) − support(B)
```

`merge(A, B, resolve)` combines entries at the union of supports. For an overlapping key, `resolve` determines the resulting value. A merge without a resolver requires disjoint supports. Set union is a special case where the payload is always `unit` and there is no meaningful value conflict.

A merge differs from an alignment: merge selects or combines values into one value type, while alignment retains the corresponding operands for a subsequent operation.

## 7. Key matching and alignment

### 7.1 Three independent stages

Binary Map operations are decomposed into:

1. **Matching:** determine which coordinates correspond.
2. **Alignment:** determine which result coordinates exist and how absent matches are represented.
3. **Value combination:** pair, compare, merge, calculate or aggregate the associated values.

This separation keeps arithmetic, joins, broadcasting and temporal matching consistent.

### 7.2 Alignment of identical key schemas

Let `A : Map<K, X>` and `B : Map<K, Y>`, with supports `S_A` and `S_B`. Exact key equality supplies the correspondence. The policy determines the output support and the value type.

| Policy | Output support | Pair type | Requirement |
| --- | --- | --- | --- |
| `exact` | `S_A` | `Tuple<X, Y>` | `S_A = S_B` |
| `inner` | `S_A ∩ S_B` | `Tuple<X, Y>` | None |
| `outer` | `S_A ∪ S_B` | `Tuple<Option<X>, Option<Y>>` | None |
| `left` | `S_A` | `Tuple<X, Option<Y>>` | None |
| `right` | `S_B` | `Tuple<Option<X>, Y>` | None |

All policies require compatible key schemas. Exact alignment checks actual supports, not only key types. Type equality does not imply that two Maps contain the same keys.

Example:

```jel
$a := map {"a" => 10, "b" => 20, "c" => 30};
$b := map {"b" => 2,  "c" => 3,  "d" => 4};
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
$zipWith($a, $b, "inner", function($x, $y) { $x + $y })
// map {"b" => 22, "c" => 33}

$zipWith($a, $b, "outer", function($x, $y) {
    $orElse($x, 0) + $orElse($y, 0)
})
// map {"a" => 10, "b" => 22, "c" => 33, "d" => 4}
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
$cpu * 100.0        // Map<K, Float> if $cpu is Map<K, Float>
$cpu > 0.8          // Map<K, Bool>
$used / $capacity   // exact support alignment if key schemas agree
```

Comparison and logical operators also lift where their operand types support the corresponding scalar operation. A lifted comparison yields a Map of Booleans, not a single Boolean. Whole-Map structural equality is a separate operation, `$equal(A, B)`, available when payloads support structural equality.

A Map-valued Boolean expression is not implicitly reduced to a scalar predicate. Use `$all`, `$any`, filtering, or another explicit reduction.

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
broadcast(Map<A, V>, Set<A + B>) -> Map<A + B, V>
```

For each target key `t`, evaluate the source Map at the projection of `t` onto `A`. A strict broadcast fails if any projected target coordinate is absent. Extra source keys need not be used. An optional broadcast returns `Map<A + B, Option<V>>`; an inner broadcast may drop unmatched target entries if explicitly requested.

Example:

```jel
$used := map {
    {region: "eu", host: "a"} => 20.0,
    {region: "eu", host: "b"} => 40.0,
    {region: "us", host: "c"} => 30.0
};
$capacity := map {
    {region: "eu"} => 200.0,
    {region: "us"} => 100.0
};
$used / $broadcast($capacity, $keys($used))
// {eu,a}: 0.1; {eu,b}: 0.2; {us,c}: 0.3
```

Broadcasting does not create every theoretical combination of the dimensions. It uses exactly the supplied target support.

### 8.3 Natural join

For named schemas `A` and `B` with shared dimensions `C = A ∩ B`, a natural inner join combines every pair of existing keys whose projections onto `C` are equal. Its result has schema `A ∪ B`.

```text
join(Map<A, X>, Map<B, Y>) -> Map<A ∪ B, Tuple<X, Y>>
```

Under fixed schemas and compatible exact equality, each compatible pair determines one combined key; unique operand keys ensure unique result keys. Additional domain constraints must still hold for combined keys, or the join must fail with an explicit constraint error.

```jel
$hosts    : Map<{region: Region, host: Hostname}, HostInfo>
$services : Map<{region: Region, service: Service}, ServiceInfo>
$join($hosts, $services)
// Map<{region: Region, host: Hostname, service: Service},
//     Tuple<HostInfo, ServiceInfo>>
```

For identical schemas, a natural inner join reduces to inner alignment. If one schema is a subset of the other, it reduces to an inner broadcast. If schemas are disjoint, the equivalent operation is a Cartesian product; Jel requires an explicit `$product` rather than silently permitting a disjoint natural join.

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

The language retains `Map<K, V>` as its sole keyed collection type. Additional guarantees can refine it:

```text
Map<K, V> & OrderedEntries
Map<K, V> & SortedByKey(comparator)
Map<K, V> & SortedBy(comparator)
```

These notations describe proposed type refinements, not distinct collection families or committed syntax. Sortedness implies an entry order; a sorted physical index does not.

### 9.2 Ordered and sorted views

An ordered Map has the same associations as an ordinary Map, plus a permutation of its support. Every existing key occurs exactly once in the traversal sequence. A sorted Map has a traversal sequence satisfying a comparator.

```jel
$hosts ~> $sortByKey()
$hosts ~> $sortBy(function($v, $k) { $v.cpu })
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
Function<K, V>        implements Callable<K, V>
PartialFunction<K,V> implements Callable<K, Option<V>>
Map<K, V>            implements Callable<K, Option<V>> and Enumerable
```

A total function is total at the level of its declared application contract; ordinary evaluation errors, divergence and resource limits are not ruled out merely by its type.

A total function that returns `Option<V>` as its value is distinct from a partial function whose application may be undefined. In the first case, absence is part of the payload; in the second, it describes whether the mapping is defined. The corresponding runtime application representation can be similar without erasing this semantic distinction.

```jel
$population("Amsterdam")      // Option<Int> for a Map<String, Int>
$temperature($t)              // Option<Float> for a Map<Timestamp, Float>
$f(3)                         // value of a regular function
```

A Map can participate in higher-order operations that accept its callable signature. It cannot automatically substitute for a callable returning an unwrapped `V` unless totality over the relevant domain has been checked or a fallback is provided.

### 10.2 Function composition and value transformation

Composition is ordinary application in succession:

```text
compose(f, g)(x) = f(g(x))
```

For partial mappings, composition is defined only when both applications are defined. A total function returning an optional payload does not automatically make the composition partial.

```jel
$regionOfHost : Map<Hostname, Region>
$capacity     : Map<Region, Float>
$hostCapacity := $compose($capacity, $regionOfHost)
// Map<Hostname, Float>, restricted to hosts with a known capacity
```

This is a dictionary-based value transformation and a many-to-one join through an explicit relation. Because the inner callable is a Map with enumerable support, the composed partial mapping can remain a Map.

For a Map `m` and a total function `f : V -> R`, `compose(f, m)` equals value mapping and preserves support. Composition with a partial `f` restricts the result support by mathematical definition. A strict composition variant requires all original keys to resolve; a value-mapping variant can retain every key with an optional payload. This distinction prevents ordinary `map` from silently dropping entries.

### 10.3 Precomposition, pullback and sampling

For `m : Map<K, V>` and `g : J -> K`, precomposition `compose(m, g)` defines a partial mapping from `J` to `V`. Its domain is the preimage of the support of `m` under `g`.

```jel
$shifted := $compose($temperature, function($t) { $t - $duration("1h") })
```

This is a coordinate pullback, not a forward rekey. The preimage may contain more coordinates than the original support or may not be enumerable. The result is a general partial function unless a finite enumerable domain can be established.

Sampling or tabulation converts a callable into a Map on a specified finite target support:

```text
sample(Set<K>, Function<K,V>)        -> Map<K,V>
sample(Set<K>, PartialFunction<K,V>) -> Map<K,V>  // strict form
```

Strict sampling of a partial function requires every requested coordinate to be defined. Optional sampling retains every target coordinate with an `Option<V>` payload; inner sampling explicitly drops undefined coordinates. These policies parallel broadcast policies.

### 10.4 Dimensional slicing and currying

For Maps with fixed named coordinate Records, complete application looks up one key. Partial application can bind some dimensions and return a Map over the remaining dimensions.

```jel
$cpu : Map<{host: Hostname, time: Timestamp}, Float>
$cpu({host: $h, time: $t})  // Option<Float>
$cpu({host: $h})           // Map<{time: Timestamp}, Float>
$cpu({time: $t})           // Map<{host: Hostname}, Float>
```

The proposed shorthand is valid when the compiler can identify a proper subset of the declared dimensions. A field not present in the schema is an error. A slice with no matching entries is an empty Map of the residual key type. The explicit `$slice(m, coordinates)` operation is available when a partial binding is dynamic or when application would be ambiguous; `$lookup` always requires a complete key. Open label-set keys use exact lookup unless a slicing contract is declared.

Partial application of a composite-key Map is closely related to grouping/currying. A nested Map represents a family of mappings over the remaining coordinates. Currying and flattening are equivalent on observed nonempty groups under disjoint schemas, not necessarily on arbitrary nested Maps containing empty groups.

### 10.5 Pointwise operations on callables

For compatible total functions `f` and `g`, a lifted operator constructs a new function:

```text
(f op g)(k) = f(k) op g(k)
```

```jel
$f := function($x: Int) { $x * $x };
$g := function($x: Int) { $x + 1 };
$h := $f + $g;
$h(3)  // 13
```

For general partial functions, pointwise application is defined where both are defined. A global exact-support check is not required or generally possible. This differs deliberately from the strict default for two finite Maps.

For a Map and a total function on its key type, the function is evaluated at the Map's existing coordinates, preserving support. For a Map and a partial function, the strict mixed-operation default requires the function to be defined at every existing coordinate; optional or inner sampling must be selected explicitly otherwise.

```jel
$observed - $expectedModel
// Map<K, Float> when $expectedModel : Function<K, Float>
```

A scalar can be viewed as a constant function for pointwise operations. Overloads distinguish Map/Map alignment, Map/function application and ordinary scalar broadcasting by operand type. The grammar and generic overload resolution are not finalized.

### 10.6 Interpolation, fallback and lazy Maps

An interpolation operator constructs a partial function defined on an explicitly described region of a coordinate domain:

```text
interpolate(Map<K,V>, Strategy) -> PartialFunction<K,V>
```

The function's behavior at sample coordinates, between sample coordinates, at boundaries, in gaps, and outside its supported region must be specified. Extrapolation is not an implicit consequence of interpolation.

A fallback operation evaluates a primary partial mapping and, when undefined, an alternative mapping. The presence of an explicitly stored `None` payload does not trigger a missing-key fallback unless the caller chooses an operation that treats such payloads as missing.

```jel
$lookupWithDefault := $fallback($overrides, $defaults)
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

## 11. Time series and other specializations

### 11.1 Temporal collections

A time series is a Map with a temporal coordinate domain, not a different collection type. A multidimensional temporal collection can be represented in flat or nested form:

```jel
Map<{host: Hostname, time: Timestamp}, Float>
Map<{host: Hostname}, Map<{time: Timestamp}, Float>>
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

```jel
$cpu ~> $window("time", $duration("5m")) ~> $map($mean)

$traffic ~> $interpolate("time", "linear") ~> $sample($grid)
```

These are illustrative compositions. The library must ultimately define precise window, aggregation, interpolation and sampling policies. In the first example, the result can contain options if the chosen mean operation does not define a value for some windows. In the second, the grid supplies complete output coordinates, including partition dimensions when the series is multidimensional.

### 11.2 Tensors and sparse numerical data

A sparse matrix can use two dimensions, such as `row` and `col`. Its support contains only explicitly defined coordinates. A missing entry is not automatically zero.

Elementwise addition uses the ordinary Map alignment rules. A sparse-matrix library may explicitly declare a zero-default interpretation and use outer alignment with zero filling. Matrix multiplication is a contraction over compatible dimensions, not pointwise multiplication. Such operations can be expressed using joins, value multiplication and dimensional aggregation.

### 11.3 Histograms, labels and hierarchies

Histograms may use interval-valued coordinates. Bucket containment, overlap, disjointness and coverage are distinct contracts. A histogram with overlapping buckets cannot be interpreted as a partition without additional information.

An open label-set Map can represent vectors indexed by variable sets of labels. Initially, the complete canonical label set is the key. Operations such as matching on selected labels require a declared label-projection and cardinality contract. Missing labels and empty-string label values must not be conflated without an explicitly selected compatibility policy.

A hierarchical Map can use path-like or organizational coordinates. Ancestor queries, subtree selection and rollups follow the hierarchy capability rather than a particular string representation.

## 12. Type checking and capabilities

### 12.1 Structural inference and dynamic boundaries

Jel should support gradual adoption of types while remaining usable directly on JSON and externally obtained data.

The compiler infers types when possible. A declaration may supply an explicit type, and schema information from external sources may be used when its guarantees are established. Data with unknown structure can be represented by `Any` or another broad structural type.

`Any` is proposed as the top type. A statically typed operation may not assume that `Any` satisfies a narrower type or capability. Explicit checking or a defined dynamic evaluation boundary is required. A dynamic boundary may defer checks to runtime, but it does not change the meaning of the underlying operation.

```jel
type User = {
    id: String,
    name: String,
    age: Int,
    email?: String
};

$users : Map<String, User> := ...;
```

A field marked `?` may be absent. An optional field and a required field whose value is `Option<T>` are not necessarily equivalent: the latter carries an explicit option value even when its payload is absent.

The compiler must not infer the result shape from the number of matching entries at runtime. Empty typed collections and singleton typed collections obey the same collection operations as larger collections.

### 12.2 Structural, nominal and refined types

| Declaration (provisional syntax) | Semantics |
| --- | --- |
| `type A = B` | Transparent alias; does not introduce a new semantic type identity. |
| `type A = nominal B` | Distinct nominal identity with an underlying representation. |
| `type A = B where constraint` | Refined type with a checked constraint. |

Structural Record types compare independently of field declaration order. Nominal types are not interchangeable merely because their representations agree:

```jel
type Hostname = nominal String;
type Username = nominal String;
```

`Map<Hostname, Float>` and `Map<Username, Float>` have incompatible key domains absent an explicit conversion or matching contract.

A refinement must be established through construction, validation, or a statically justified transformation. Unchecked metadata and observed properties are not type guarantees. General equivalence or implication of arbitrary executable refinement predicates is outside the initial type system.

### 12.3 Subtyping and assignability

Type equality, subtyping, assignability, validation and conversion are separate operations.

An `Int` may be a subtype of `Number`, and `Number` is not thereby a promise that all numeric operations have a common result representation. Numeric promotion and precision rules must be declared separately.

Record subtyping must respect required and optional fields, openness and any nominal identity. The precise width/depth subtyping rules are open. Functions should follow contravariant argument and covariant result principles where their contracts permit substitutability.

For immutable Maps, value-type covariance is a reasonable starting point when the key schema is unchanged. Key types are initially treated invariantly for assignment and automatic alignment because they determine both application inputs and enumerable outputs. A change of key schema or coordinate identity requires an explicit transformation rather than ordinary subtyping.

The full variance rules, union normalization, recursive types and generic constraint solving are not specified by this draft.

### 12.4 Capability-based generics

Capabilities express supported operations and semantic laws. A capability is not just a string tag.

```jel
function nearest<K: Key & Metric<D>, D, V>(
    m: Map<K, V>,
    coordinate: K
) -> Option<V> { ... }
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

### 12.5 Operators and conversion

Jel prefers explicit conversions to broad implicit coercion.

```jel
1 + 2            // 3
1 + "2"          // type error
1 = "1"          // type error under strict scalar equality
true and 1       // type error
$int("42")       // 42, or a conversion error for invalid input
```

Where multiple numeric types participate, the implementation must define promotion, result type, rounding and exceptional behavior. Until those rules are settled, examples use homogeneous numeric operands.

Runtime type checks may narrow a value only when the necessary guarantee is already established or has been validated. They do not silently perform value conversion.

## 13. Type reflection

### 13.1 Type values and type constructors

`Type` is the semantic runtime type of type descriptors. Type expressions can be assigned, passed to functions, stored in collections and returned from computations.

```jel
$typeOf(42)             // Int
$typeOf("hello")        // String
$typeOf([1, 2, 3])      // Array<Int>, if inferred with that element type
$typeOf(Int)            // Type
$typeOf(Type)           // Type

$t := Map<String, Int>;
$t.key                  // String
$t.value                // Int
```

`Type` describes runtime descriptors rather than a foundational universe of all mathematical types. This does not imply unrestricted dependent types or a type-theoretic universe containing itself.

Parameterized type constructors can also be viewed as functions over type descriptors:

```jel
Array(Int)          // Array<Int>
Map(String, Int)    // Map<String, Int>
Option(Float)       // Option<Float>
```

Constructor application validates structural requirements such as keyability. For example, constructing `Map(Any, Float)` may be rejected unless an explicit key contract is supplied. Generic constructor values are distinguishable from instantiated `Type` values; the kinds of generic constructors and higher-kinded type support remain open.

### 13.2 Static type, runtime type and observations

Reflection distinguishes several layers of information:

| Layer | Meaning | Example |
| --- | --- | --- |
| Static type | What the compiler can guarantee at the expression site | `Number` |
| Runtime type | Semantic type descriptor carried by the value | `Int` |
| Declared schema | Structural and domain constraints associated with the value | Nonnegative values, sampling requirements |
| Observed structure | Facts discovered by inspecting a particular value | All current payloads happen to be integers |

Proposed operations:

```text
staticType(expression)  -> Type        // compiler intrinsic
typeOf(value)          -> Type        // runtime descriptor
inferType(value)       -> Type        // may inspect values
schema(value)          -> Schema      // proposed descriptor; possibly absent
inspect(value)         -> Record      // observed properties
```

`typeOf` MUST NOT require traversing collection contents or evaluating a lazy Map's payloads. Runtime types need not be the narrowest possible types for current contents. A value declared as `Map<Hostname, Number>` can retain that descriptor even if every current payload is an integer.

`inferType` may examine contents to propose a more specific type. Such observations do not automatically establish a persistent guarantee. A remote or lazy collection may require explicit materialization to infer properties that are not declared.

Reified type parameters are required for core collection types, especially empty and lazy Maps. A typed empty `Map<Timestamp, Float>` must reflect its actual key and value types rather than degrade to an unparameterized `Map`.

### 13.3 Reflective descriptors

Type values expose a recursive semantic description. The core representation may be implementation-specific; the public descriptor API is stable and typed.

| Descriptor kind | Typical properties |
| --- | --- |
| Primitive | `name`, `capabilities` |
| Array / Bag | `element` |
| Map | `key`, `value`, `dimensions`, `guarantees` |
| Record | `fields`, `open` |
| Tuple | `elements` |
| Function / PartialFunction | `parameters`, `result`, `typeParameters`, `constraints`, `effects`, `partial` |
| Union / intersection | `members` |
| Nominal | `identity`, `representation` |
| Refinement | `base`, `constraints` |
| Abstract | `name`, supported relationships |

Properties are kind-specific: `Map.key` is not a property of all types. A dynamic query over mixed descriptors must discriminate the descriptor kind before relying on kind-specific properties. The type checker may narrow descriptors after such discrimination.

```jel
$t := Map<{host: Hostname, time: Timestamp}, Float>;
$t.kind                    // "map"
$t.key.kind                // "record"
$require($t.key.fields, "host").type  // Hostname
$t.value                   // Float
```

Descriptor fields contain actual `Type` values, not strings encoding their names. The reflective model can itself use Records, Arrays, Maps, options and callable signatures.

### 13.4 Record reflection

Given a Record type:

```jel
type User = {
    id: String,
    name: String,
    email?: String,
    age: Int
};
```

A descriptor may expose the following structure (shown as Jel data, not JSON):

```jel
{
    kind: "record",
    open: false,
    fields: map {
        "id"    => {type: String, required: true},
        "name"  => {type: String, required: true},
        "email" => {type: String, required: false},
        "age"   => {type: Int, required: true}
    }
}
```

The field collection has type `Map<String, FieldDescriptor>`. Ordinary Map operations query this schema:

```jel
User.fields[required = true]
User.fields[type = String]
User.fields.type
```

A named transparent alias may have display metadata or a source-level name, but that does not make it semantically different from its target type. `$describe` must distinguish semantic identity from presentation metadata.

### 13.5 Dimension and capability reflection

A Map descriptor exposes its known dimensions as a Map of descriptors, indexed by local dimension name or another declared identifier. Each descriptor provides dimension identity, coordinate type, and semantic capabilities, plus applicable domain metadata.

```jel
$typeOf($cpu).dimensions
```

Illustrative description:

```jel
map {
    "host" => {
        identity: "infra.host",
        coordinateType: Hostname,
        capabilities: [Key]
    },
    "time" => {
        identity: "core.time",
        coordinateType: Timestamp,
        capabilities: [Key, Ordered, Metric<Duration>, Affine<Duration>]
    }
}
```

Dimension identity strings are illustrative serialized identifiers; the in-language identity may be an opaque value. Capability descriptors, including parameterized instances, are first-class immutable values or a dedicated descriptor kind. Bare names may serve as capability queries rather than concrete instances.

```jel
$supports(Timestamp, Ordered)          // true
$supports(Timestamp, Metric<Duration>) // true

$typeOf($cpu).dimensions[$supports($, Ordered)]
```

The final expression queries dimension-level semantics. A coordinate representation that supports a comparison does not imply every dimension using it declares semantic ordering. The `supports` operation therefore accepts an appropriate type or dimension descriptor; those cases must be distinguished by its contract.

### 13.6 Callable reflection

A common application descriptor exposes the argument and result contracts of Maps and functions.

```jel
$signature($population)   // String -> Option<Int>
$signature($sqrt)         // Float -> Float (if defined with NaN semantics)
```

The callable descriptor should include parameter names and types, arity, generic parameters, capability constraints, result type, partiality and declared effects. A Map can additionally expose its finite-support guarantee and named coordinate schema. Partiality metadata distinguishes an optional payload from an undefined application even when their return types look similar.

Reflection exposes public semantic signatures, not arbitrary closure contents, internal representation, private state or implementation code.

### 13.7 Reflection API

| Operation | Meaning |
| --- | --- |
| `$typeOf(v)` | Retrieve the reified runtime type descriptor. |
| `$staticType(expr)` | Retrieve the static type without evaluating `expr`. |
| `$describe(T)` | Return a structured public descriptor. |
| `$equalType(A, B)` | Compare semantic type identities. |
| `$isSubtype(A, B)` | Check a supported type relationship. |
| `$isAssignable(A, B)` | Check assignment compatibility, where distinct from subtyping. |
| `$is(v, T)` | Test whether the value's existing runtime type guarantee establishes membership in `T`. |
| `$validate(v, T)` | Check actual data against `T`, returning validation diagnostics. |
| `$as(v, T)` | Establish a checked narrower type, or fail; not a conversion. |
| `$inferType(v)` | Infer a candidate structural type by inspecting data. |
| `$supports(T, C)` | Test a declared capability or capability constraint. |
| `$signature(f)` | Obtain the callable application descriptor. |
| `$schema(v)` / `$inspect(v)` | Obtain declared schema information / observed properties. |

The initial distinction between `$is` and `$validate` is important: an `Array<Any>` whose current elements are integers may pass actual-content validation against `Array<Int>` even when its existing runtime descriptor does not establish that guarantee. A successful checked narrowing may return a value with a refined descriptor. The exact return type of validation diagnostics and behavior on unevaluated data remain open.

The initial API should be small; field selection and descriptor traversal are ordinary Jel operations. `=` on scalar Type values may be defined as semantic type equality, while `$equalType` exposes the explicit operation.

### 13.8 Type transformations

Types admit their own algebra and can be manipulated by library functions:

```jel
$union(Int, String)
$intersection(A, B)
$optional(User)
$pick(User, ["id", "name"])
$omit(User, ["email"])
$removeDimensions($typeOf($cpu), ["time"])
```

A type transformation does not transform a value. Removing `time` from a type descriptor constructs a descriptor with a smaller key schema; transforming a particular Map to that schema requires grouping, reduction, collision handling or another valid operation.

Statically known type expressions and dimension selectors may participate in type inference. Arbitrary computed runtime type descriptors do not automatically introduce new compile-time types. The initial system does not require unrestricted dependent types, higher-kinded polymorphism or evaluation of arbitrary program code during type checking.

## 14. Evaluation, errors and interoperability

### 14.1 Evaluation model

Core expressions have pure, immutable value semantics. Implementations may use eager evaluation, lazy evaluation, caching, physical indexes, parallel processing and remote query pushdown when those strategies preserve observable results and guarantees.

A remotely backed Map must have a logically stable snapshot or an explicit consistency contract. It cannot change membership during one evaluation while still claiming ordinary immutable Map semantics. External effects, live streams and mutable state are not part of the pure core Map abstraction.

Optimization must respect explicit ordering guarantees, absence policies, exact key alignment, collision handling, type guarantees and error contracts. Algebraic rewrite rules involving numeric arithmetic or evaluation errors need additional preconditions; purity alone does not justify every rewrite.

### 14.2 Error categories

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

### 14.3 JSON interoperability

Ordinary JSON import produces Records, Arrays, strings, numbers, Booleans and nulls. The JSON numeric import policy and handling of duplicate object member names must be specified; a strict importer should reject ambiguous duplicate names rather than choose an undocumented value.

A Map with string keys and JSON-compatible values can be explicitly encoded as an ordinary JSON object when that encoding preserves the intended key associations. Other Maps need a structured encoding, for example:

```json
{
  "entries": [
    {"key": {"host": "a", "time": "2026-12-25T10:00:00Z"}, "value": 0.4},
    {"key": {"host": "b", "time": "2026-12-25T10:00:00Z"}, "value": 0.8}
  ]
}
```

This is an illustrative interchange shape, not a normative wire format. Preserving typed coordinates, nominal identity, options, entry order or schema guarantees requires a suitable typed encoding or external schema. An untagged JSON object or array cannot in general round-trip all Jel values.

Functions, types and capabilities are not inherently JSON values. Public type descriptions can be exported through a separate versioned schema encoding; serializing executable closure contents is outside scope. A serializer must reject unrepresentable values or apply an explicitly selected lossy policy, never silently reinterpret absence as null or a Map as a Record.

## 15. Illustrative syntax and algebraic laws

### 15.1 Syntax sketch

The design favors compact JSONata-like expressions and library functions before introducing specialized operators for every operation.

| Syntax (provisional) | Intended semantics |
| --- | --- |
| `$x := expr` | Immutable binding in a block. |
| `expr.field` | Field projection, possibly lifted over a collection. |
| `expr[predicate]` | Boolean filtering of a collection. |
| `expr.(body)` | Contextual mapping, preserving collection shape. |
| `{field: value}` | Record construction. |
| `[a, b]` | Array construction. |
| `map {k => v}` | Map construction. |
| `$m(k)` | Complete key application; returns `Option<V>`. |
| `$m({host: h})` | Partial dimension binding for a suitable fixed key schema. |
| `x ~> $f(args)` | Pipeline application. |
| `function($x) { expr }` | Function literal. |
| `Map<K, V>` | Parameterized type expression. |
| `expr : T` | Type annotation or ascription (not an unchecked cast). |

Examples in this document sometimes use declarations without initializing expressions, `...` as a placeholder, and type signatures in pseudocode. They are explanatory rather than an executable conformance suite. The grammar must define precedence, variable scoping, contextual expressions, type syntax, Record/Map literal ambiguity, generic declarations, pattern matching and indexing before compatibility can be assessed.

### 15.2 Fundamental laws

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

### 15.3 Worked example

A multidimensional Map contains requests and failures per region and service. Both metrics have the same support after validation.

```jel
$requests := map {
    {region: "eu", service: "api"} => 200.0,
    {region: "eu", service: "db"}  => 100.0,
    {region: "us", service: "api"} => 500.0
};
$errors := map {
    {region: "eu", service: "api"} => 4.0,
    {region: "eu", service: "db"}  => 6.0,
    {region: "us", service: "api"} => 5.0
};

// Exact alignment; no coordinate is silently dropped.
$perService := $errors / $requests;

// Aggregate numerator and denominator independently before dividing.
$byRegion := $sumOver($errors, ["service"])
           / $sumOver($requests, ["service"]);

// Keep only regions above the threshold, preserving their region keys.
$alerting := $byRegion[$ > 0.02];
```

| Region | Requests | Errors | Error ratio |
| --- | ---: | ---: | ---: |
| `eu` | 300 | 10 | ≈ 0.03333 |
| `us` | 500 | 5 | 0.01 |

The alerting Map contains only `eu`. Its type is still `Map<{region: String}, Float>`; neither the number of regions nor the numeric observations change that type.

If a request coordinate is missing from the errors Map, the original pointwise division fails. A user who wants to interpret absent error counters as zero must choose an explicit alignment/fill policy. Division by zero follows the eventual numeric contract, not the alignment policy.

## 16. Scope and open design decisions

### 16.1 Current design baseline

The following principles consolidate the direction of the language discussed so far:

- Use **Map** as the universal keyed collection name.
- Treat a Map as a finite partial function with unique keys, a stable enumerable support and typed values.
- Preserve collection shape, nesting and key identity by default.
- Distinguish Records, Arrays, Maps, absence and explicit null.
- Separate coordinate capabilities from entry ordering and physical storage.
- Make matching, alignment and value combination independent concepts.
- Support explicit dimensional projection, grouping, reduction, broadcasting and joining.
- Unify Map lookup and function application without losing finite-domain guarantees.
- Expose types, dimensions, callable signatures and capabilities through reflection.

### 16.2 Provisional decisions introduced or selected in this draft

To make the specification coherent, this document chooses the following candidate rules where earlier discussions left alternatives open. They are subject to review, not assertions that the language design is finalized.

| Area | Candidate rule |
| --- | --- |
| Default Map arithmetic | Exact support alignment; explicit inner, outer, left or right policy otherwise. |
| Implicit broadcasting | Scalars only; named-dimension broadcasting and Cartesian products explicit. |
| Named dimensions | Closed Record keys expose named dimensions by default; qualified identities and opaque keys are possible. |
| Open labels | Whole-key exact lookup initially; selected-label matching requires a separate contract. |
| Options | Explicit tagged absence, including nested options; no general automatic option lifting. |
| Partial call syntax | Proper subsets of a known fixed coordinate schema produce slices; dynamic ambiguity uses an explicit operation. |
| Map/function arithmetic | Evaluate functions on the Map support; require partial functions to cover that support by default. |
| Function composition | Partial composition restricts the domain; strict and option-preserving alternatives are separate. |
| Nested arithmetic | Lift one outer layer initially; additional nested lifting explicit. |
| Map ordering | Unordered by default; unary operations preserve valid guarantees; ambiguous binary results do not promise order. |
| All-dimension aggregation | Returns a `Map<Unit,R>`; an empty input produces no observed group. |
| Key types | Stable exact equality; initially conservative floating-point key constraints. |
| Generic variance | Candidate value covariance for immutable Maps; invariant key schema. |
| Runtime reflection | Reified collection descriptors; distinguish existing guarantees from content validation and inference. |
| Dynamic typing | `Any` as a broad top type; narrowing or a defined dynamic boundary needed for narrower operations. |
| Syntax | JSONata-inspired syntax with provisional `map {k => v}`, type annotations and type constructors. |

### 16.3 Questions requiring further design

| Topic | Main unresolved questions |
| --- | --- |
| Grammar | Path evaluation scope, key context, predicates versus indexing, partial application, pattern matching, declarations, imports and operator precedence. |
| Type foundations | Exact structural subtyping rules, open records, union/intersection normalization, nominal identity and recursive types. |
| Generics | Dimension-polymorphic signatures, static schema transformations, generic constraints, overload resolution and variance. |
| Numeric semantics | Integer precision, decimal and float representations, JSON number import, numeric promotion, division, overflow, NaN and key canonicalization. |
| Dimensions | Namespace/identity model, whether dimension declarations are first-class, custom capabilities, units and domain constraints. |
| Open label schemas | Missing-label semantics, heterogeneous coordinate sets, on/ignoring matching and cardinality checks. |
| Ordering | Exact refinement syntax, sort tie-breaks, propagation across joins and stable enumeration policies. |
| Matching | Standard API for tolerance, cardinality, tie-breaking, approximate joins and outer joins with differing schemas. |
| Temporal library | Timestamp precision, time zones, calendar durations, interpolation, window boundaries and counter-reset semantics. |
| Reflection | Public descriptor schema, capability-instance representation, type equality normalization and recursive descriptor serialization. |
| Validation | Diagnostics, validation of lazy/remote values, trusted versus checked schemas and checked narrowing API. |
| Collection model | Whether Bag and Tuple are primitives or library abstractions; nested Map and Array lifting rules. |
| Errors and effects | Error propagation and recovery, effects system, external sources and resource-limit semantics. |
| Interchange | Lossless encoding for typed Maps, options, nominal types and descriptors; JSON compatibility policy. |
| Implementation | Interpreter/compiler architecture, streaming or lazy support, physical indexes, query optimization and host integration. |

### 16.4 Suggested implementation sequence

1. Implement core typed values, immutable bindings, Records, Arrays, options and predictable navigation.
2. Implement finite Maps, stable key equality, lookup, construction, mapping, filtering and structural equality.
3. Implement fixed named dimension schemas, exact/inner/outer/left/right alignment, explicit broadcasting, grouping and reduction.
4. Add ordering guarantees, coordinate capability contracts, windows and exact natural joins.
5. Unify callable application, composition, slicing, pointwise functions and sampling.
6. Add reified type descriptors, reflection, capability-constrained generics and explicit schema validation.
7. Extend the library with temporal, numerical and approximate matching operations; test all domain policies and type guarantees.
8. Formalize the grammar and conformance suite before promising compatibility or stability.

The implementation sequence is a suggestion, not a commitment. Type representation and key-schema identity need early architectural work even if their full reflective APIs arrive later.

---

**Design thesis:** Jel extends JSONata's navigation through hierarchical values into computation over named coordinate domains. Map supplies finite keyed identity; functions supply general application; dimensions supply semantic relationships; and the type system describes and reflects all of them without conflating structure, representation or execution strategy.

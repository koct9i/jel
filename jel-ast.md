# Jel AST in JSON

**Version 0.1 · Design draft · 25 December 2026**

This draft proposes two ways to write a Jel expression. The text form uses operators and paths. The JSON form represents the same syntax tree with ordinary JSON values and operator names as object keys.

```jel
users[age >= 18].name
```

```json
{
  ".": [
    {"[]": [{".": "users"}, {">=": [{".": "age"}, 18]}]},
    "name"
  ]
}
```

Read the outermost key first. The expression selects `name` from the result of filtering `users`. The predicate compares the current user's `age` with the literal number `18`.

This draft defines the **public syntax tree** for Jel expressions. It covers the structure a parser, formatter, editor or program generator can exchange before name resolution and type checking. It leaves interpreter data structures and execution plans to the implementation.

## 1. Reading an expression

An ordinary JSON document becomes a Jel expression only when passed to an expression reader. Importing JSON as data never causes evaluation.

| JSON in an expression position | Meaning |
|---|---|
| Number, string, Boolean or `null` | Literal value |
| Array | Array construction. Each item is an expression. |
| Object with exactly one reserved key and no other keys | Operation. The key determines the payload grammar. |
| Any other object | Record construction. Field names are literal strings and field values are expressions. |

For example, the following Record mixes constant data, field access and computation.

```jel
{label: "age", value: age, adult: age >= 18}
```

```json
{
  "label": "age",
  "value": {".": "age"},
  "adult": {">=": [{".": "age"}, 18]}
}
```

The string `"age"` is data. The expression `{".":"age"}` reads a field. Similarly, `"$limit"` is a string and `{"$":"limit"}` reads a variable.

### Reserved keys

A key is reserved if it begins with `$` or `@`, or if it is a nonempty string made entirely of characters from this fixed alphabet.

```text
! % & ( ) * + - . / : ; < = > ? [ ] ^ { | } ~
```

Spaces separate characters in the display. They are outside the alphabet.

| Key family | Purpose | Examples |
|---|---|---|
| Punctuation | Symbolic operators | `+`, `>=`, `.`, `[]`, `()`, `~>` |
| `$` | Context or variable reference | `{"$":null}`, `{"$":"limit"}` |
| `$name` | Call a named variable | `{"$sum":[[1,2,3]]}` |
| `@name` | Language form | `@map`, `@function`, `@literal` |

In expression positions, an unknown symbolic operator or `@` form is a syntax error. A well-formed `$name` call is resolved later. This keeps recognition independent of the installed standard library. Ordinary field names such as `map`, `function` and `type` remain available.

Reject duplicate JSON object keys before interpreting the tree. Member order carries no meaning. Sequences whose order matters use arrays.

## 2. Operators and paths

In the tables, `E` stands for an expression, `s` for a literal string and `T` for a type expression. An operand list belongs to its operator. An array **inside an operand position** constructs an Array.

| Jel | JSON AST | Meaning |
|---|---|---|
| `$` | `{"$":null}` | Current context |
| `$x` | `{"$":"x"}` | Lexically bound variable |
| `age` | `{".":"age"}` | Field of the current context |
| `$user.name` | `{".":[{"$":"user"},"name"]}` | Field projection |
| `users[active]` | `{"[]":[{".":"users"},{".":"active"}]}` | Boolean filter |
| `users.(age * 2)` | `{".()":[{".":"users"},{"*":[{".":"age"},2]}]}` | Contextual projection |
| `-x` | `{"-":[{".":"x"}]}` | Unary minus |
| `a - b` | `{"-":[{".":"a"},{".":"b"}]}` | Subtraction |
| `none` | `{"@none":null}` | Absent option |
| `unit` | `{"@unit":null}` | Unit value |

### Operand shapes

| Operator | Payload | Rule |
|---|---|---|
| `+`, `*`, `/`, `%` | `[E, E]` | Binary arithmetic |
| `-` | `[E]` or `[E, E]` | Arity selects negation or subtraction |
| `=`, `!=`, `<`, `<=`, `>`, `>=` | `[E, E]` | Comparison |
| `@and`, `@or` | `[E, E]` | Logical operators |
| `@not` | `[E]` | Logical negation |
| `.` | `s` or `[E, s, ...]` | Current field or one or more successive field projections |
| `[]`, `.()` | `[E, E]` | Collection followed by predicate or projection body |
| `()` | `[E, ...]` | Callee followed by zero or more arguments |
| `~>` | `[E, Call, ...]` | Input followed by one or more call stages |
| `:` | `[E, T]` | Type ascription |

Nesting determines grouping. Preserve the grouping of binary operators even if the operation appears associative. The checker selects scalar arithmetic, Map alignment or callable lifting from operand types.

```jel
(age >= $minimum and active) or $override
```

```json
{
  "@or": [
    {"@and": [{">=": [{".": "age"}, {"$": "minimum"}]}, {".": "active"}]},
    {"$": "override"}
  ]
}
```

### Context and paths

In a path array, the first item is always an expression. Every following item is a literal field name. Start with `{".":"account"}` to read `account` from the current context.

```jel
account.owner.address.city
```

```json
{".": [{".": "account"}, "owner", "address", "city"]}
```

Each filter or contextual projection binds `$` to the current member while evaluating its second operand. A named variable retains its lexical binding. These two trees place the filter in different scopes.

| Source | JSON AST |
|---|---|
| `users.orders[active]` | `{"[]":[{".":[{".":"users"},"orders"]},{".":"active"}]}` |
| `users.(orders[active])` | `{".()":[{".":"users"},{"[]":[{".":"orders"},{".":"active"}]}]}` |

The first filters the projected collection. The second filters each user's orders separately. Jel preserves collection shape, so the first expression may fail type checking when each member of the projected collection is itself an Array.

## 3. Application and pipelines

A named call such as `$sum()` is shorthand for applying a variable. This is why the logical operator `and` uses `@and`. The spelling `$and` would refer to a variable. Its payload is always the argument list, even for one argument.

| Source | Compact JSON | Equivalent general application |
|---|---|---|
| `$now()` | `{"$now":[]}` | `{"()":[{"$":"now"}]}` |
| `$f(1, 2)` | `{"$f":[1,2]}` | `{"()":[{"$":"f"},1,2]}` |
| `$sum([1, 2])` | `{"$sum":[[1,2]]}` | `{"()":[{"$":"sum"},[1,2]]}` |
| `$cpu({host: $h})` | `{"$cpu":[{"host":{"$":"h"}}]}` | `{"()":[{"$":"cpu"},{"host":{"$":"h"}}]}` |

A computed callee uses `()` directly. For example, `$factory(1)(2)` becomes `{"()":[{"$factory":[1]},2]}`. The checker decides whether application invokes a function, looks up a complete Map key or binds a subset of dimensions.

A pipeline keeps its stages in source order. This draft passes the preceding value as the first argument of each stage. The stage's argument list contains only the arguments written explicitly.

```jel
orders[status = "completed"]
    .(quantity * price)
    ~> $sum()
```

```json
{
  "~>": [
    {
      ".()": [
        {"[]": [{".": "orders"}, {"=": [{".": "status"}, "completed"]}]},
        {"*": [{".": "quantity"}, {".": "price"}]}
      ]
    },
    {"$sum": []}
  ]
}
```

Here `{"$sum":[]}` receives the projected collection. A checker processes the pipeline before checking the arity of its stages.

## 4. Records, Maps and literal data

Use an ordinary object for a Record and `@map` for a Map. Each Map entry is an ordered pair of expressions. This allows computed keys, composite coordinates and duplicate-key diagnostics.

```jel
map {
    {host: "a", region: "eu"} => 10,
    {host: "b", region: "eu"} => $load
}
```

```json
{
  "@map": [
    [{"host": "a", "region": "eu"}, 10],
    [{"host": "b", "region": "eu"}, {"$": "load"}]
  ]
}
```

The entry list preserves construction syntax. It gives the resulting Map no traversal guarantee. Key equality and collision checks use Jel's Map semantics.

### Escaping operator-shaped data

`@literal` quotes an entire JSON subtree. `@record` treats only its immediate keys as field names and evaluates the field values as expressions.

| JSON AST | Result as plain JSON |
|---|---|
| `{"+":[1,2]}` | `3` |
| `{"@literal":{"+":[1,2]}}` | `{"+":[1,2]}` |
| `{"@record":{"+":{"+":[1,2]}}}` | `{"+":3}` |
| `{"@literal":{"$":"x"}}` | `{"$":"x"}` |

The distinction matters when a transformation removes fields from a Record. An encoder can always use `@record` to prevent a Record with one remaining field from turning into an operation.

## 5. Functions and bindings

A parameter is a name without its leading `$`, or an object with `name` and `type`. A function contains an ordered parameter list and one body expression.

```jel
function($x: Int, $factor) { $x * $factor }
```

```json
{
  "@function": {
    "params": [{"name": "x", "type": "Int"}, "factor"],
    "body": {"*": [{"$": "x"}, {"$": "factor"}]}
  }
}
```

A block contains zero or more bindings followed by one result expression. Each `:=` pair contains a name or typed declaration in the same form as a parameter, followed by its initializer. The new name is visible to subsequent bindings and the result.

```jel
(
    $minimum : Int := 18;
    $adults := users[age >= $minimum];
    $adults.{id: id, name: name}
)
```

```json
{
  "@block": [
    {":=": [{"name": "minimum", "type": "Int"}, 18]},
    {":=": ["adults", {"[]": [{".": "users"}, {">=": [{".": "age"}, {"$": "minimum"}]}]}]},
    {".()": [{"$": "adults"}, {"id": {".": "id"}, "name": {".": "name"}}]}
  ]
}
```

A binding is valid only in a binding position. Parentheses used solely for grouping disappear into the tree structure.

## 6. Type expressions

Type positions have their own grammar. A bare string names a type in that grammar. In an ordinary expression position the same string is a literal. Use `@type` to embed a type expression as a value.

| Jel | JSON in a type position |
|---|---|
| `Int` | `"Int"` |
| `Array<Int>` | `{"Array":"Int"}` |
| `Option<String>` | `{"Option":"String"}` |
| `Map<String, Int>` | `{"Map":["String","Int"]}` |
| `{host: Hostname, time: Timestamp}` | `{"@record":{"host":"Hostname","time":"Timestamp"}}` |
| `Function<Int, Bool>` | `{"->":["Int","Bool"]}` |
| `A \| B` | `{"\|":["A","B"]}` |
| `A & B` | `{"&":["A","B"]}` |

For this draft, unary type constructors take a single type directly. Constructors with several arguments take an array of types. Union and intersection take at least two members.

**Ascription** supplies a type for an empty Map.

```jel
map {} : Map<{host: Hostname, time: Timestamp}, Float>
```

```json
{
  ":": [
    {"@map": []},
    {"Map": [{"@record": {"host": "Hostname", "time": "Timestamp"}}, "Float"]}
  ]
}
```

Use **a type as a value** when an expression needs a type descriptor.

```json
{"@type": {"Map": ["String", "Int"]}}
```

The AST stores names such as `Hostname`. The resolver establishes their identities. A reflective descriptor may additionally expose capabilities, dimensions and guarantees.

## 7. Validation and traversal

An expression reader can validate the tree without an input schema or a function registry.

1. Parse JSON while detecting duplicate object keys and retaining numeric precision.
2. In each expression position, apply the classification in section 1.
3. Check each reserved form's payload, arity and allowed position.
4. Recurse according to the payload grammar. Skip raw data under `@literal`.
5. Resolve names, check types and select operations in a separate pass.

| Input | Expected outcome |
|---|---|
| `{"+":[1]}` | Syntax error. Addition requires two operands. |
| `{"()":[]}` | Syntax error. The callee is missing. |
| `{"$sum":42}` | Syntax error. A named call requires an argument list. |
| `{"@map":[[1]]}` | Syntax error. An entry requires a key and a value. |
| `{"@unknown":[]}` | Syntax error. Unknown language form. |
| `{"$unknown":[]}` | Valid syntax. Resolve the name in the environment. |
| `{"[]":[[1,2],0]}` | Valid syntax. Type checking rejects a numeric predicate. |
| `{"@literal":{"@unknown":[]}}` | Valid literal data. No operator lookup inside the payload. |

A tree walker should use the same operand rules as the validator. In `{".":[{"$":"user"},"name"]}`, the base is an expression and `"name"` is a field label. In `{"$f":[[1,2]]}`, the call has one argument and the Array has two elements.

Possible library operations include `$parse`, `$format`, `$operator`, `$children`, `$walk` and `$rewrite`. A rewrite must preserve the distinction between expression positions, names, types and raw data.

## 8. Normalization and round trips

Two accepted JSON trees can describe the same syntax. A canonical writer uses the following rules.

- Prefer `{"$f":[42]}` over `{"()":[{"$":"f"},42]}` when the callee is a variable.
- Combine consecutive field projections into one path array. Keep the initial context access as `{".":"name"}`. Preserve filter and contextual projection boundaries.
- Combine consecutive left-associated pipeline stages in one `~>` list. Keep the pipeline itself in the syntax tree.
- Emit Records as plain objects unless the single-key rule requires `@record`.
- Expand `@literal` into constant expressions recursively, escaping every operator-shaped Record with `@record`. Never evaluate the quoted subtree during expansion.
- Preserve binary grouping, argument order, binding order and Map entry order. Leave algebraic simplification to later passes.

For example, the following input and canonical output describe the same call.

```json
{"()": [{"$": "f"}, {".": [{".": [{".": "user"}, "address"]}, "city"]}]}
```

```json
{"$f": [{".": [{".": "user"}, "address", "city"]}]}
```

For a valid tree `e`, normalization should be idempotent. Where the text grammar can express the tree, formatting and parsing should reproduce its canonical form.

```text
normalize(normalize(e)) = normalize(e)
normalize(parse(format(e))) = normalize(e)
```

These laws use structural equality. They ignore JSON object member order, source locations, comments and redundant parentheses. Keep source annotations separately so that adding metadata cannot change whether a single-key object is an operator.

## 9. Open decisions

- **Numbers.** Decide how to preserve numeric families, decimal scale and integers beyond a reader's exact range. A reader must report any loss of precision.
- **Type grammar.** Settle optional Record fields, generic declarations, refinements and qualified names.
- **Source coverage.** Define text spellings for arbitrary quoted field names and any JSON forms that lack a source equivalent.
- **Versioning.** Decide how callers declare the AST version when exchanging expressions across processes. A versioned outer document could keep individual expression trees compact.

The format describes source expressions. Encoding live closures, host resources and evaluated values with full runtime type information is a separate interchange problem.

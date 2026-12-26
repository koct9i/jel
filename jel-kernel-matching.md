# First-class operators and kernel matching in Jel

**Design draft 0.2 · 26 December 2026**  
Companion to *Jel operation kernels in Go* and *Jel AST in JSON*.

In Jel, `(+)` is a value. Its type, `Operator<Add>`, tells the checker which operation the caller chose. The argument types tell the checker which overload to bind. That distinction lets the engine recognize addition inside `$reduce` and still use the ordinary call machinery for functions, Maps and partial applications.

```jel
$add := (+);
$double := (*)(_, 2);

$add(2, 3)                     // 5
$add(2, 3.5)                   // 5.5
$reduce([1, 2, 3], $add)       // 6
$map([1.5, 3.5], $double)      // [3.0, 7.0]
```

[Operator values](#1-operator-values) · [Types](#2-identity-signatures-and-specialization) · [Partial application](#3-partial-application) · [Reflection](#4-reflection-and-algebraic-properties) · [JSON AST](#5-source-and-json-ast) · [Go implementation](#6-go-representation-and-rule-declarations) · [Conformance](#12-conformance-cases)

Sections 1–5 propose language and AST extensions. Sections 6–12 show how to implement and test them.

## 1. Operator values

Parentheses around a binary operator produce a reference to that operation. Ordinary call syntax invokes the resulting value. Infix syntax keeps its existing precedence and grouping.

| Jel | Meaning |
|---|---|
| `(+)` | The addition operator as a value |
| `(+)(1, 2)` | Apply addition to two arguments |
| `1 + 2` | The same computation in infix form |
| `$gt := (>)` | Bind an operator to a lexical name |
| `$gt(3, 2)` | Call the bound operator |
| `$reduce([2, 3, 4], (*))` | Pass multiplication as the callback, producing `24` |
| `$zipWith($a, $b, "exact", (+))` | Add corresponding values after exact key alignment |

An operator may be stored in a Record, passed as an argument or returned from a function. These operations preserve its identity whenever the inferred type carries it.

```jel
$ops := {combine: (+), test: (>)};
$chooseCombine := function() { $ops.combine };

$chooseCombine()(2, 5)         // 7
$ops.test(7, 5)               // true
```

This draft covers strict binary arithmetic and comparison operators. `(-)` denotes subtraction. `-x` remains unary negation. `(x + y)` remains grouping. Logical short-circuit forms such as `and` and `or` keep their control-flow semantics. Exposing them as ordinary eager callbacks would evaluate arguments that Jel might otherwise skip.

## 2. Identity, signatures and specialization

`Operator<Op>` is a **singleton type**. The parameter is a resolved operation identity, such as `Add`, `Mul` or `Gt`. Each such type has exactly one value. A single operator can support many signatures, including signatures constructed from parameterized types. The operation ID is stable across aliases and independent of overload order.

| Question | Answer for integer addition |
|---|---|
| Which operation did the program name? | `Operator<Add>` |
| What callable contract does this use require? | `Function<(Int, Int), Int>` |
| What did the checker bind? | `Add(Int, Int) → Int` |
| Which code will run? | The selected local kernel or an equivalent provider implementation |

Use `Function<(A, B), R>` for the general two-argument contract. This draft reserves `Operator<Op>` for identity. Addition and multiplication have distinct types even when their callable signatures coincide.

### Infer at the use site

An unannotated binding retains the full operator. Each use independently supplies argument types. The first call cannot fix the overload for every later call.

```jel
$add := (+);
$add(1, 2)                    // Add(Int, Int) → Int
$add(1, 2.5)                  // Add(Int, Float) → Float
$add($latency, $offset)       // resolved from the declared operand types
```

In a higher-order call, the expected callback signature can supply the missing input types. For `$reduce([1, 2, 3], (+))`, the two inputs and required result are `Int`. The checker binds integer addition before evaluating any element. For `$reduce([1, 2, 3], (>))`, the result would be `Bool`, so checking fails.

### Select one signature explicitly

A function ascription supplies the input types and checks the result. It produces a callable view exposing the chosen signature. The checker can retain the known operation in the bound expression for execution and reflection.

```jel
$addInt := (+) : Function<(Int, Int), Int>;
$gtMixed := (>) : Function<(Int, Float), Bool>;

$addInt(1, 2)                 // 3
$gtMixed(3, 2.5)              // true
$addInt(1, 2.5)               // type error, second argument must be Int
```

Check the result after resolving the operands. For example, `(+) : Function<(Int, Int), Float>` fails if integer addition returns `Int`. The requested output type cannot silently insert a cast.

A parameter declared only as `Function<(Int, Int), Int>` can receive addition, multiplication or an ordinary function satisfying that contract. Inside that scope the signature alone cannot justify a sum optimization. A generic parameter `F` with a callable constraint can retain the actual `Operator<Add>` identity. Section 8 uses this distinction.

### One call model

| Expression | Callable type | Argument types | Result type |
|---|---|---|---|
| `(+)(1, 2)` | `Operator<Add>` | `Int, Int` | `Int` |
| `(+)(1, 2.5)` | `Operator<Add>` | `Int, Float` | `Float` |
| `(>)(1, 2.5)` | `Operator<Gt>` | `Int, Float` | `Bool` |
| `$double(3.5)` | `Partial<Operator<Mul>, _, Int>` | `Float` | `Float` |
| `$prices($sku)` | `Map<SKU, Price>` | `SKU` | `Option<Price>` |
| `$f($x)` | `Function<A, R>` | `A` | `R` |

Operator application inherits the operation's existing rules. In particular, `(+)($a, $b)` and `$a + $b` for two Maps require the same key compatibility and exact support checks. For an Int and a Float, `(>)($i, $f)` uses the same exact mixed comparison as `$i > $f`.

## 3. Partial application

A bare `_` occupying a complete argument slot creates a blank. Each blank is an independent parameter, filled from left to right. The syntax applies to every callable.

```jel
$double     := (*)(_, 2);
$half       := (/)(_, 2);
$reciprocal := (/)(1, _);
$positive   := (>)(_, 0);
$round2     := $round(_, 2);
$getUser    := $lookup($users, _);
$bySKU      := $prices(_);

$map([1, 2, 3], $double)       // [2, 4, 6]
$values[$positive($)]          // retain positive entries
$withSeven := $f(_, 7, _);
$withSeven(3, 5)               // equivalent to $f(3, 7, 5)
```

`(*)(_, 2)` has type `Partial<Operator<Mul>, _, Int>`. The type records the target type, slot order and captured types. The value carries the actual target and captures. This gives `(*)(_, 2)` and `(*)(_, 100)` the same type, while `(/)(_, 2)` and `(/)(2, _)` have different types.

Supply a complete argument list when forming a partial. `(+)(1)` is an arity error. `(+)(1, _)` requests a partial. The parser rejects `(* 2)`. To refer to a field literally named `_` in an argument position, use an explicit projection such as `$._`.

Only choices that depend on the missing arguments need to wait. For example, `$positive` can compare an `Int` or a `Float` against the captured integer. Its uses can bind different child kernels. `$prices(_)` captures the Map and waits for a key. Binding some dimensions of a Map, as in `$cpu({host: $h})`, uses Jel’s separate slicing rules.

## 4. Reflection and algebraic properties

Reflection distinguishes an operation family from a selected signature.

```jel
$typeOf((+))                    // Operator<Add>
$typeOf((*))                    // Operator<Mul>
$typeOf($double)                // Partial<Operator<Mul>, _, Int>
$describe((+)).overloads        // finite declared overloads
$describe((+)).rules            // parameterized signature rules
$signature($addInt)             // (Int, Int) → Int
$describe($addInt).commutative
$describe($addInt).associative
```

The proposed value form of `$describe` exposes the operation's public descriptor. For an explicitly selected operator view it also exposes the selected signature and its declared laws. For an unresolved family, `$signature` requires further specialization when several signatures remain possible. A partial descriptor can show the target and slot types without exposing captures or closure state.

| Metadata | Meaning for planning |
|---|---|
| Operation ID and signature | Identify the semantics a provider must implement. |
| Commutativity | A proven law may allow swapping values when types, evaluation order and errors permit it. |
| Associativity | A proven law may allow regrouping within its declared domain. |
| Identity element | Can supply the empty result only when the reduction contract permits it. |
| Purity and possible errors | Constrain evaluation, caching and rewrites. |

Attach these properties to a resolved implementation contract. Treat an undeclared law as unknown. Floating-point addition can change with grouping, and checked integer arithmetic can fail at different intermediate steps. Neither operation may be freely reassociated solely because it is called `Add`.

## 5. Source and JSON AST

Preserve the distinction between an operator reference, a direct infix expression and a call. The proposed JSON extension adds two reserved forms, `@operator` for a value and `@blank` for an argument slot. General calls keep the existing `()` payload. A named call keeps its compact `$name` form.

| Source | JSON AST |
|---|---|
| `(+)` | `{"@operator":"+"}` |
| `1 + 2` | `{"+":[1,2]}` |
| `(+)(1, 2)` | `{"()":[{"@operator":"+"},1,2]}` |
| `(*)(_, 2)` | `{"()":[{"@operator":"*"},{"@blank":null},2]}` |
| `$reduce([1, 2, 3], (+))` | `{"$reduce":[[1,2,3],{"@operator":"+"}]}` |
| `$f(_, 7, _)` | `{"$f":[{"@blank":null},7,{"@blank":null}]}` |
| `Operator<Add>` in a type position | `{"Operator":"Add"}` |

The parser accepts an operator token such as `+` as the payload of `@operator` when Jel allows it as a value. The resolver maps it to the operation ID. The type form uses the identity name. Unknown tokens, malformed payloads and blanks outside direct argument slots are errors. An expression under `@literal` remains data.

Use an `OperatorRef` expression for the value and a distinct blank variant in a call's argument list. During checking, lower a strict infix node and its equivalent explicit call to the same resolution request. Keep source locations for diagnostics. Public AST serialization omits selected kernels, runtime captures and executable Go functions.

## 6. Go representation and rule declarations

Keep the runtime operator value small. The operation table owns the overloads and rules. The value carries just the stable identity used to recover its singleton type in the current environment.

```go
type OperatorValue struct{ ID Op }

func (v OperatorValue) Type() *Type {
    return OperatorType(v.ID) // canonical Operator<Op> descriptor
}
```

In the native adapter package, a generic Go function type can expose a binding method. The method reuses the `Native[T]` descriptors and `Binary` adapter from the operation-kernel draft.

```go
type Operator[A, B, R any] func(A, B) R

func (fn Operator[A, B, R]) Bind(
    a Native[A], b Native[B], r Native[R],
) Overload {
    return Binary(a, b, r, fn)
}

var IntAdd = Operator[int64, int64, int64](add[int64]).Bind(Int, Int, Int)
```

The Go type `exec.Operator[A,B,R]` checks a concrete function signature. The Jel type `Operator<Add>` identifies an entire callable family. The registry associates a checked Go implementation with the chosen operation. Fallible functions use `BinaryE`. The pattern examples below use the `OperatorPattern` constructor from `exec`.

The following declarations use illustrative Go helpers. `MapEach` and `Reduce` name the built-in operations bound to `$map` and `$reduce`. Resolve their lexical bindings first. A local function with the same spelling has its own identity. `T`, `F` and `R` are variables scoped to one rule.

```go
Register(OperatorPattern(Add), Args(Exact(tInt), Exact(tInt)), native.IntAdd)

Register(OperatorPattern(Reduce),
    Args(Array(Exact(tInt)), OperatorPattern(Add)),
    SumInt)

Register(OperatorPattern(Reduce),
    Args(Array(Exact(tInt)), OperatorPattern(Mul)),
    ProductInt)

Register(OperatorPattern(MapEach),
    Args(Array(T), Partial(OperatorPattern(Mul), Blank(), Exact(tInt))),
    ScaleArray)
```

`ScaleArray` must still resolve the element multiplication. For `Array<Float>`, the child is `Mul(Float, Int) → Float`. For `Array<String>`, the checker must reject the call unless the registry supports multiplying a String by an Int.

| Pattern | Meaning |
|---|---|
| `Exact(tInt)` | Match one canonical Jel type. |
| `Var("T")` | Bind the first occurrence and require the same type thereafter. |
| `Any()` | Accept any complete type without binding it. |
| `Array(T)` | Match the Array constructor and bind its element type. |
| `Map(K, V)` | Match the Map constructor and its key and value types. |
| `OperatorPattern(Mul)` | Match the multiplication operation specifically. |
| `Blank()` | Match an unfilled argument slot in a partial. |

A wildcard accepts a type. A blank marks a position waiting for a value. Jel's type `Any` is itself a concrete descriptor, matched exactly by `Exact(tAny)`.

## 7. Structural matching

A type exposes its constructor, identity and ordered children through a small internal view. For an operator, the identity includes the operation ID. For nominal types it includes the declared identity. A partial exposes its target first, then its slots in source order.

```go
type Bindings map[VarID]*Type

type Pattern struct {
    Kind     PatternKind
    Exact    *Type
    Var      VarID
    Head     Head
    Children []Pattern
}

func (p Pattern) Match(t *Type, b Bindings) bool {
    if t.IsBlank() {
        return p.Kind == BlankPattern
    }

    switch p.Kind {
    case BlankPattern:
        return false
    case AnyPattern:
        return true
    case ExactPattern:
        return SameType(p.Exact, t)
    case VarPattern:
        if prior, found := b[p.Var]; found {
            return SameType(prior, t)
        }
        b[p.Var] = t
        return true
    case ConstructorPattern:
        children := t.Children()
        if p.Head != t.Head() || len(p.Children) != len(children) {
            return false
        }
        for i, child := range p.Children {
            if !child.Match(children[i], b) {
                return false
            }
        }
        return true
    }
    return false
}
```

The internal blank marker is legal only inside a partial descriptor. Each candidate gets fresh bindings shared by its callable and all arguments. Discard the whole set on failure. A successful match uses semantic type equality, including nominal and dimension identities.

For example, `Args(Map(K, A), Map(K, B))` binds `K` once. It accepts `Map<Host, Int>` paired with `Map<Host, Float>`. It rejects a second Map keyed by `Region` even if both key types use Go strings. Equal key types leave actual key-set equality to the execution kernel.

## 8. Resolve callable constraints

A structural match can bind `F` to any type. A **callable constraint** asks the checker to resolve a particular invocation of `F` and retain its kernel.

```text
MapEach(Array<T>, F) → Array<R>    requires F(T) → R
Reduce(Array<T>, F)  → T           requires F(T, T) → T
```

```go
type Rule struct {
    Callable Pattern
    Args     []Pattern
    Requires []CallConstraint
    Build    func(Bindings, []*Kernel) (*Kernel, error)
}
```

Match the callable and arguments first. For each constraint, substitute known input types, recursively resolve the call and match its result against the output pattern. This binds new variables such as `R` or checks an existing one such as `T`. Pass the selected child kernels to `Build` in constraint order.

For `$map([1.5, 3.5], $double)` the checker obtains the following facts.

| Step | Result |
|---|---|
| Match the array | `T = Float` |
| Match the callback | `F = Partial<Operator<Mul>, _, Int>` |
| Resolve `F(T)` | Fill the blank with `Float` and resolve `Mul(Float, Int)`. |
| Match the child result | `R = Float` |
| Construct the result type | `Array<Float>` |

The generic `MapEach` rule can run the child kernel for each element. The specialized `ScaleArray` rule may read the captured factor once before the loop. Both rules must use the same multiplication semantics.

For a reduction, matching the second argument as an operator can select a specialized implementation.

| Input | Callback | Bound computation |
|---|---|---|
| `Array<Int>` | `Operator<Add>` | `SumInt`, with integer addition semantics |
| `Array<Int>` | `Operator<Mul>` | `ProductInt`, with integer multiplication semantics |
| `Array<Int>` | `Function<(Int, Int), Int>` | Generic reduction invoking the supplied function |

The exact specializations must enforce the same callback contract as the generic reduction. A callback written as `function($x, $y) { $x + $y }` can satisfy the third row without being assigned operator identity.

## 9. Bind partial applications

The checker preserves slot order and separates the types of captures from their runtime values. Calling a partial with ordinary arguments requires exactly as many arguments as there are blanks.

**At construction**, check the target and supplied expressions. Reject impossible arities and already incompatible captures when the target's signatures establish that failure. Leave overloads that depend on missing argument types unresolved. Evaluate the target and bound arguments once when creating the partial value.

**At invocation**, expand the slot types, resolve the underlying callable and record a routing plan. The same plan routes runtime values to the child kernel.

```go
type PartialValue struct {
    Target   Value
    Captures []Value // bound arguments in source order
}

type Input struct {
    Captured bool
    Index    int // index into Captures or the new arguments
}

func expand(slots, args []*Type) ([]*Type, []Input, error) {
    full := make([]*Type, len(slots))
    route := make([]Input, len(slots))
    next, captured := 0, 0
    for i, slot := range slots {
        if slot.IsBlank() {
            if next == len(args) {
                return nil, nil, fmt.Errorf("missing argument for slot %d", i+1)
            }
            full[i] = args[next]
            route[i] = Input{Index: next}
            next++
        } else {
            full[i] = slot
            route[i] = Input{Captured: true, Index: captured}
            captured++
        }
    }
    if next != len(args) {
        return nil, nil, fmt.Errorf("expected %d arguments, got %d", next, len(args))
    }
    return full, route, nil
}
```

| Partial | Captures | Supplied values | Child receives |
|---|---|---|---|
| `(*)(_, 2)` | `[2]` | `[3.5]` | `Mul(3.5, 2)` |
| `(*)(_, 100)` | `[100]` | `[3.5]` | `Mul(3.5, 100)` |
| `(/)(_, 2)` | `[2]` | `[8]` | `Div(8, 2)` |
| `(/)(2, _)` | `[2]` | `[8]` | `Div(2, 8)` |
| `$f(_, 7, _)` | `[7]` | `[3, 5]` | `$f(3, 7, 5)` |

Expand a partial when it is the **callee**. When it appears as an **argument**, preserve its descriptor so a higher-order rule can recognize its structure. If a partial targets another partial, resolve the inner call recursively and compose the two routing plans.

## 10. Select a kernel deterministically

Use one resolver for direct calls, expected callback signatures and nested constraints. A constraint whose input type is still unbound must wait until another match supplies that type. Report an inference error if no remaining constraint can make progress.

```go
func (c *Checker) Resolve(
    callable *Type, args ...*Type,
) (*Kernel, error)
```

1. Check the cache and detect recursive resolution of the same active signature. For a cached binding, still verify the caller’s required result type.
2. For a partial callee, expand its slots and bind a wrapper around the resolved child. Otherwise, collect candidates indexed by callable identity or constructor and arity.
3. Match each candidate independently. Resolve the candidate's constraints before considering it applicable.
4. Choose the most specific applicable rule. Build and cache its kernel. If an expected result was supplied, check the selected result against it. If no rule applies, report the attempted signature and the most relevant failed constraint.

| Priority | Example for `Reduce` |
|---|---|
| Exact signature | `Array<Int>, Operator<Add>` |
| Structural specialization | `Array<T>, Operator<Add>` with a valid addition on `T` |
| Generic constrained rule | `Array<T>, F` where `F(T, T) → T` |
| Explicit dynamic boundary | Resolve from runtime types only when the language permits it. |

For a first implementation, assign tiers explicitly. Reject duplicate exact signatures during registry construction. If two rules in the best tier apply, report both as ambiguous. Registration order never breaks a tie.

A specialized reduction must preserve the generic reduction's empty-input policy, evaluation order, overflow behavior and errors. Knowing that the callback is `(+)` alone does not justify reassociating floating-point additions.

## 11. Execution and caching

The operation-kernel draft uses a fast binary calling convention. Keep that implementation for native leaves. The general call interface also receives the callable value, so a shared kernel can access the current closure, partial or Map.

```go
type CallFunc func(run *Run, callee Value, args []Value) (Value, error)
```

Cache by canonical callable type, ordered argument types and resolution mode within one immutable registry. The callable type includes operation identity, blank positions and capture types. A cached partial wrapper owns its routing plan and child kernel. The current `PartialValue` supplies its target and captures on every call.

The two calls below share the same child `Mul(Float, Int) → Float` and the same partial wrapper. The evaluation frame supplies a different second operand each time.

```jel
$double  := (*)(_, 2);
$hundred := (*)(_, 100);

$double(3.5)                // 7.0
$hundred(3.5)               // 350.0
```

For provider offload, expose the bound operation, child kernels and argument routing. Pass captured data as invocation parameters. A provider can execute both scaling examples with the same prepared computation and a different factor. A provider must preserve exact mixed comparisons, Map alignment and error behavior. If it declines the fragment, keep the bound local implementation.

## 12. Conformance cases

| Case | Expected outcome |
|---|---|
| Round-trip `(+)`, `1 + 2` and `(+)(1, 2)` through JSON | Preserve all three spellings as distinct syntax forms. |
| Decode `{"@blank":null}` at the root | Reject the blank outside an argument slot. |
| Use `$add := (+)` at two numeric signatures | Bind each call independently. |
| Require `Function<(Int, Int), Float>` for `(+)` | Reject the incompatible result type. |
| Pass an ordinary addition closure to `$reduce` | Accept its signature without inferring the singleton operator type. |
| Reduce `[2, 3, 4]` with `(+)` and `(*)` | Select different eligible kernels and return `9` and `24`. |
| Inspect an unresolved operator family | List declared overloads and rules without inventing a unique signature. |
| Inspect `$double` | Report the target and slot types without disclosing the captured value. |
| Bind `(+)(1, 2)` and `(*)(1, 2)` | Distinct kernels despite identical operand types. |
| Alternate calls to `$double` and `$hundred` | One reusable wrapper gives `7.0` and `350.0` for `3.5`. |
| Place a blank on opposite sides of division | Distinct partial types and opposite operand routing. |
| Invoke `$f(_, 7, _)` with one or three arguments | Reject the arity during checking. |
| Match `Any()` against a blank | Fail. Only `Blank()` accepts an unfilled slot. |
| Fail a repeated-variable constraint, then try another rule | The next candidate starts with fresh bindings. |
| Map the scaling callback over an empty `Array<Float>` | Infer `Array<Float>` without inspecting any element. |
| Use `Operator<Gt>` to reduce `Array<Int>` | Reject the callback because its result is `Bool`. |
| Register two applicable rules of equal priority | Report ambiguity independently of registration order. |

The Go snippets are design excerpts. They assume registry builders, descriptor accessors and evaluator adapters in the surrounding Jel implementation.

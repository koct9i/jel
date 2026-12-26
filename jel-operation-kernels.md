# Jel operation kernels in Go

**Design draft 0.1 · 26 December 2026**

Jel binds each operator once, when it checks an expression. A **kernel** is the result of that decision. It records the input and result types, the chosen semantics and a callable implementation. Every evaluation of the checked expression reuses the kernel.

Consider `$latency * 3`, where `$latency` has type `Map<Host, Duration>`. The checker resolves `Duration × Int → Duration`, then wraps that kernel in a Map traversal. The result is `Map<Host, Duration>`, even when the input is empty. The evaluator selects no overloads inside the loop.

## 1. What gets built when

| Stage | Work | Output |
|---|---|---|
| Go compilation | Check generic adapters and instantiate native functions for concrete Go types. | Typed implementations |
| Registry construction | Expand finite overload families, group them by operation and reject duplicate signatures. | Immutable operation table |
| Jel compilation | Resolve operand types, select overloads and construct any parameterized kernels. | Checked expressions with bound kernels |
| Execution planning | Choose local evaluation or delegate an equivalent fragment to a provider. | Execution plan |
| Evaluation | Supply values, run the bound operations and check data-dependent conditions. | Value or error |

The built-in table can be assembled during Go package initialization. A host that adds operations can build a separate registry before compiling programs. A compiled program keeps its registry stable.

## 2. A common representation

The Go snippets illustrate the interfaces and are intended to be read alongside the Jel AST draft. They assume the existing Jel type descriptors and a `Run` holding the evaluation context. The first implementation uses `any` for `Value`.

```go
type Value = any
type BinaryFunc func(*Run, Value, Value) (Value, error)

type Overload struct {
    Left, Right, Result *Type
    Eval                BinaryFunc
}

type Kernel struct {
    Op Op
    Overload
    Form  string   // native, matrix.mul, map.left, map.right, map.zipExact
    Child *Kernel  // element kernel for a lifted operation
}

type Operation struct {
    Overloads []Overload
    Rules     []Rule
    Lift      LiftPolicy
}
```

An **operation** identifies the requested calculation, for example `OpMul`. An **overload** implements one exact signature. A **rule** builds a kernel from types that become known while checking a Jel expression. A **lift** applies a bound operation to collection entries.

Use the operation, canonical Jel type identities, form and child semantics to describe a bound kernel. Go function addresses and slice positions have no semantic meaning. A lifted kernel uses one child to evaluate the binary operation at each key.

## 3. Typed native declarations

A typed handle associates a Jel descriptor with its Go representation. Create these handles in the package that owns the corresponding descriptors.

```go
type Native[T any] struct{ typ *Type }

var (
    Int      = Native[int64]{tInt}
    Float    = Native[float64]{tFloat}
    Bool     = Native[bool]{tBool}
    Duration = Native[time.Duration]{tDuration}
)
```

The constructor ties the three descriptors to the argument and result types of the implementation. All native binary functions share one adapter.

```go
func BinaryE[A, B, R any](
    a Native[A], b Native[B], r Native[R],
    fn func(A, B) (R, error),
) Overload {
    return Overload{
        Left: a.typ, Right: b.typ, Result: r.typ,
        Eval: func(_ *Run, x, y Value) (Value, error) {
            left, okL := x.(A)
            right, okR := y.(B)
            if !okL || !okR {
                return nil, fmt.Errorf("invalid operand representations %T, %T", x, y)
            }
            return fn(left, right)
        },
    }
}

func Binary[A, B, R any](
    a Native[A], b Native[B], r Native[R],
    fn func(A, B) R,
) Overload {
    return BinaryE(a, b, r, func(x A, y B) (R, error) {
        return fn(x, y), nil
    })
}
```

Go catches a `float64` implementation accidentally paired with `Native[int64]`. Jel still distinguishes nominal types that share one Go representation. The assertions above check runtime representation after binding. They never select an overload.

## 4. Build finite families with Go generics

### Mixed arithmetic

Use a generic function for each arithmetic operation and one factory for the four combinations of `Int` and `Float`. The mixed wrappers preserve operand order, which matters for subtraction.

```go
type Number interface{ int64 | float64 }
type Closed[T any] func(T, T) T

func add[T Number](a, b T) T { return a + b }
func sub[T Number](a, b T) T { return a - b }
func mul[T Number](a, b T) T { return a * b }

func Arithmetic(i Closed[int64], f Closed[float64]) []Overload {
    return []Overload{
        Binary(Int, Int, Int, i),
        Binary(Float, Float, Float, f),
        Binary(Int, Float, Float, func(x int64, y float64) float64 {
            return f(float64(x), y)
        }),
        Binary(Float, Int, Float, func(x float64, y int64) float64 {
            return f(x, float64(y))
        }),
    }
}
```

In `Arithmetic(sub, sub)`, Go infers `sub[int64]` for the first argument and `sub[float64]` for the second. The example uses native Go arithmetic. If Jel adopts checked integer overflow, use a fallible integer implementation with `BinaryE`. Division gets its own family when its result type or zero policy differs.

### Scaling a value by a scalar

A factory can also describe two different operand types. Use `Scale` only when swapping the operands preserves the operation, including its error behavior, and the two types are distinct.

```go
func Scale[T, S any](
    t Native[T], s Native[S], fn func(T, S) T,
) []Overload {
    return []Overload{
        Binary(t, s, t, fn),
        Binary(s, t, t, func(y S, x T) T { return fn(x, y) }),
    }
}
```

`Scale(Duration, Int, mulDuration)` supplies both `Duration × Int` and `Int × Duration`. For `Duration / Int`, declare just that direction. Reversing it would change the meaning.

| Family | Signatures | Example |
|---|---|---|
| Closed | `T × T → T` | Integer addition |
| Comparison | `A × B → Bool` | Exact mixed numeric comparison |
| Scale | `T × S → T` and `S × T → T` | Duration times a count |
| Shift | `T × D → T` | Timestamp plus Duration |
| Difference | `T × T → D` | Timestamp minus Timestamp |
| Ratio | `T × T → R` | Duration divided by Duration |

These are reusable declaration patterns. A single irregular signature can use `Binary` or `BinaryE` directly.

## 5. Keep conversion policy local to each operation

For this draft, `Int` uses `int64` and `Float` uses `float64`. Each row supplies an exact signature. The checker performs no search for a chain of casts.

| Operands | `+`, `-`, `*` | `>` | Bitwise operations |
|---|---|---|---|
| Int, Int | Int | Integer comparison | Int |
| Int, Float | Float, promote left | Exact mixed comparison | Reject |
| Float, Int | Float, promote right | Exact mixed comparison | Reject |
| Float, Float | Float | Floating-point comparison | Reject |

An integer converted to `float64` may lose low bits. That rounding is part of mixed arithmetic. A comparison should still distinguish unequal inputs. For an integer `i` and a finite float `f`, `i > f` is equivalent to `i > floor(f)`.

```go
func greaterIntFloat(i int64, f float64) bool {
    if math.IsNaN(f) || f >= 0x1p63 {
        return false
    }
    if f < -0x1p63 {
        return true
    }
    return i > int64(math.Floor(f))
}

func greaterFloatInt(f float64, i int64) bool {
    if math.IsNaN(f) || f < -0x1p63 {
        return false
    }
    if f >= 0x1p63 {
        return true
    }
    return int64(math.Ceil(f)) > i
}
```

The guards cover infinities and prevent an out-of-range conversion. Both directions return false for NaN. Reversing the arguments and negating the result would mishandle unordered comparisons.

With `a = 9007199254740993` and `b = 9007199254740992.0`, `a > b` is true and `a - b` is `0.0`. Consequently, an optimizer must preserve the comparison when simplifying an expression. Rewriting `a > b` as `a - b > 0` changes its answer.

Literal typing happens before final dispatch. A literal may take an expected type when representable. Broad conversions such as parsing a String or changing a nominal key domain remain explicit.

## 6. Construct parameterized kernels during Jel compilation

The operation table combines exact overloads with rules. `Combine` concatenates overload lists. The registry checks for duplicate canonical operand pairs within an operation, even when two declarations use different result types.

```go
var operations = [OpCount]Operation{
    OpAdd: {Overloads: Arithmetic(add, add), Lift: LiftExact},
    OpSub: {Overloads: Arithmetic(sub, sub), Lift: LiftExact},
    OpMul: {
        Overloads: Combine(
            Arithmetic(mul, mul),
            Scale(Duration, Int, mulDuration),
        ),
        Rules: []Rule{MatrixMultiply, MatrixScale, DecimalMultiply},
        Lift:  LiftExact,
    },
    OpGt: {
        Overloads: []Overload{
            Binary(Int, Int, Bool, greater[int64]),
            Binary(Float, Float, Bool, greater[float64]),
            Binary(Int, Float, Bool, greaterIntFloat),
            Binary(Float, Int, Bool, greaterFloatInt),
        },
        Lift: LiftExact,
    },
}

type Rule func(c *Checker, op Op, left, right *Type) (*Kernel, error)
```

`greater` implements native `>` for two values of the same numeric type. The matrix and decimal rules illustrate optional extensions to the type system. The sketches leave their storage and arithmetic implementations to those extensions.

### Resolution order

1. **Exact overload.** Index the operation table by `Op` and scan its short list for the canonical input types. Return the matching native kernel.
2. **Parameterized rule.** Apply rules to the complete operand types. A rule returns `(nil, nil)` outside its domain, a kernel on success, or a diagnostic for invalid arguments within its domain. Reject overlapping matches. An invalid shape is an error.
3. **Map lifting.** If the operation permits lifting and no earlier rule applies, resolve the element operation with implicit lifting disabled. Wrap it in the appropriate traversal.
4. **Unsupported operands.** Report the operation, both operand types and source location. An unconstrained `Any` needs a checked narrowing or an explicit dynamic boundary.

Use disjoint rule domains. For example, `MatrixMultiply` owns matrix–matrix pairs and `MatrixScale` owns matrix–numeric pairs. A mismatch in a matrix product must never fall through to scaling. The checker can cache successful bindings by operation, canonical operand types and lift permission within one registry.

### Example of a shape-dependent rule

For matrices with a fixed numeric element type, `MatrixMultiply` checks the inner dimensions and constructs the result type from the outer dimensions.

```go
func MatrixMultiply(c *Checker, op Op, a, b *Type) (*Kernel, error) {
    if !a.IsMatrix() || !b.IsMatrix() {
        return nil, nil
    }
    if a.Cols != b.Rows {
        return nil, fmt.Errorf("matrix product needs equal inner dimensions, got %d and %d",
            a.Cols, b.Rows)
    }
    out := c.MatrixOf(a.Rows, b.Cols)
    return &Kernel{
        Op: op, Form: "matrix.mul",
        Overload: Overload{
            Left: a, Right: b, Result: out,
            Eval: matrixProduct(a.Rows, a.Cols, b.Cols),
        },
    }, nil
}
```

The resulting `3 × 5` shape for `Matrix<3,4> * Matrix<4,5>` is known before any values are read. A decimal rule can similarly derive precision and scale from both arguments.

## 7. Lift a bound kernel over Maps

Let `F` be an element operation with signature `A × B → R`. A value counts as a scalar for this operation when the relevant rule permits it as a single operand. A matrix can play that role even though it has internal dimensions.

| Operands | Kernel form | What runs for each key `k` | Result |
|---|---|---|---|
| `Map<K,A>` and `B` | `map.left` | `F(left[k], right)` | `Map<K,R>` |
| `A` and `Map<K,B>` | `map.right` | `F(left, right[k])` | `Map<K,R>` |
| `Map<K,A>` and `Map<K,B>` | `map.zipExact` | `F(left[k], right[k])` | `Map<K,R>` |

The non-Map operand is evaluated once per invocation. One-sided lifting preserves the Map's keys and traversal guarantees. Two-sided lifting checks compatible key schemas during compilation and equal key sets during execution. The default binary alignment promises no traversal order. Key types and coordinate identities never undergo implicit conversion.

The wrappers capture `F` once and retain it as `Child` for inspection. A nested Map requires another explicit mapping operation. Structural equality and short-circuit logic have their own rules.

### Worked bindings

| Expression types | Bound computation | Result |
|---|---|---|
| `Map<Host,Duration> * Int` | `map.left(scaleDuration)` | `Map<Host,Duration>` |
| `Int - Map<Host,Float>` | `map.right(subIntFloat)` | `Map<Host,Float>` |
| `Map<Host,Int> > Float` | `map.left(greaterIntFloat)` | `Map<Host,Bool>` |
| `Map<Host,Int> + Map<Host,Float>` | `map.zipExact(addIntFloat)` | `Map<Host,Float>` |
| `Map<Host,Matrix<3,4>> * Matrix<4,5>` | `map.left(matrix.mul)` | `Map<Host,Matrix<3,5>>` |

For the last row, the top-level operand pair matches no matrix rule. Lifting removes the left Map layer, which exposes two matrix types. The checker binds the product once, then wraps it in `map.left`. A `Matrix<6,5>` right operand fails during checking, even if the Map happens to be empty.

## 8. Connect the kernel to the interpreter and Store

The checked binary AST node retains its operation and a pointer to the bound kernel. The source and JSON ASTs keep only syntax. An eager node evaluates its children through the current run, then calls `kernel.Eval(run, left, right)`. Conditional expressions and short-circuit operators control child evaluation themselves.

A Store view supplies values for one evaluation. A provider may accept a typed fragment during planning. Translate the bound operation and its children, including any numeric promotion and alignment policy. When a provider declines, the interpreter can execute that fragment locally or delegate a smaller part. A provider execution failure propagates as an error.

Two cases constrain offloading.

- **Mixed comparison.** A provider that converts both operands to a double may change the result of `greaterIntFloat`.
- **Exact alignment.** Given `$a := map {"x" => 10, "y" => 20}` and `$b := map {"x" => 1}`, `$lookup($a + $b, "x")` must report a support mismatch. Looking up only `"x"` would miss the unmatched key `"y"`. A provider needs to validate both supports or prove they agree in the same snapshot.

## 9. Minimum conformance tests

| Case | Expected behavior |
|---|---|
| Duplicate `Int × Float` overloads for one operation | Registry construction fails. |
| `3 - 0.5` and `0.5 - 3` | `2.5` and `-2.5`. Mixed wrappers preserve direction. |
| `9007199254740993 > 9007199254740992.0` | True locally and on any provider that accepts the comparison. |
| `-2 > -2.5` and `-2.5 > -2` | True and false. |
| Smallest Int compared with `-2⁶³` as Float | Neither value is greater. |
| Largest Int compared with `2⁶³` as Float | The Float is greater. |
| Either side of `>` is NaN | False for both mixed directions. |
| Empty `Map<Host,Duration>` scaled by `3` | Empty result with the same full type. |
| Same key representation, different nominal domains | Checking rejects automatic alignment. |
| Compatible key schemas, unequal key sets | Evaluation reports a support mismatch. |
| `Matrix<3,4> * Matrix<6,5>` | Checking reports inner dimensions 4 and 6. |
| Repeated execution over different Store views | Same bound kernel, fresh values for every run. |

The initial implementation needs typed native adapters, finite families and a checker that can bind one Map layer. Additional parameterized types can add rules without changing the evaluator.

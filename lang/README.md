# Jel language contracts

`github.com/koct9i/jel/lang` defines operation identities and the contracts
shared by expressions, planners and execution engines. It depends on
[types](../types/README.md) and the Go standard library.

`lang.Op` aliases `*types.OperatorType`. Built-in variables such as `lang.OpAdd`
point directly to their immutable definitions. Treat these variables as read-only.
Each descriptor owns its name, source spelling, arity, precedence, evaluation
convention and callable/builtin flags. `Operations()` returns a copy of the
list of shared pointers. Parsing, checking and runtime values use these same
descriptors.

`lang.OpCall` declares generic `()` application. The callee determines whether
the call selects an intrinsic by name, applies a Type value, or invokes a
function, operator, Map or Opt. All forms use `expr.Call` in the Jel syntax tree.

```go
op := lang.OpAdd
fmt.Println(op.Name(), op.Arity()) // Add 2
fmt.Println(op) // operator<Add>
```

`lang` maintains separate indexes for names in type syntax, source spellings
and builtin values. Name resolution belongs at text and JSON boundaries:
`lang.NamedOperator("Add")`, `LookupSource("+")` and `Builtin("map")` recover
the declared instances. Code that already has an operator reads its properties
directly. Dispatch and pattern indexes use descriptor pointers.

`Builtin(name)` returns a `Constant` containing its static `Constant.Type` and
immutable `Value`. The namespace includes operator values such as `map`, type
values such as `int` and `type`, and literal
constants `true`, `false`, `null` and `none`.
The null and none descriptors use explicit `type<null>` and `type<none>`
syntax in expression positions. Their bare names select the literal values.
Parameterized descriptors use type syntax such as `list<int>`. The compiler
extends the namespace with descriptors supplied by its type resolver and with
the program's intrinsic Map. Bare names bypass lexical shadowing; `$name`
selects lexical bindings, and `.name` selects current context fields.

`types.NewOperator(types.OperatorDefinition{...})` creates a new declaration
with syntax metadata. `types.OperatorOf(name)` declares a callable operator
with unspecified arity. Aliases reuse the same descriptor. Two separately
constructed operators remain distinct even when their names match. Custom
operators appearing in serialized signatures resolve through the supplied type
environment, preserving their declaration identity.

Native intrinsic entries use `op.Name()`, for example `intr("Add")(1, 2)`.
Argument and result types distinguish overloads. JSON forms use the declared
source spellings, including `and`, `or` and `not`; the codec handles their payloads.

Evaluation conventions are `types.Eager`, `types.ShortCircuit`,
`types.Contextual` and `types.Annotation`. The types package has no built-in
operator table or dependency on `lang`.

| Contract | Responsibility |
| --- | --- |
| `Expr` | Expose origin, runtime type and subtree metrics |
| `Registry.NewChecker(types)` | Create a session in the supplied type environment |
| `IntrinsicSource.Intrinsics` | Expose the immutable builtin Map of concrete functions |
| `IntrinsicResolver.BindIntrinsic` | Bind a named constructor at a complete signature |
| `Resolver` | Check callable, syntax and field operations and return expression candidates |
| `Implementations` | Offer equivalent expressions and available fusions |
| `Checker` | Combine resolution and implementation selection services |
| `Implementation` | Pair a function expression with local cost facts |
| `Provider.Prepare` | Prepare the function denoted by an executable expression |

`lang.Expr` has `Origin()`, `Type()` and `Metrics()` methods. Both source and
executable expressions implement this interface. `expr.Expr` adds concrete
structure, source links and annotation setters. There is no separate code
annotation: inspect and serialize the selected intrinsic calls in the tree.
Other expression representations can implement `lang.Expr` without depending
on the Jel codec.

`Implementation.Expr` is an expression evaluating to a function. Its signature
accepts the current callable first, followed by the operation arguments. Its
`Signature`, `Callable`, `Args` and `Result` methods derive types from that
expression. `Form`, `Metrics` and `ElementOps` are local planning facts; there
are no implementation functions, child code objects or duplicated signatures
in this record. `Check` validates the callable convention.

The checker consumes `Resolver`. The generic planner consumes `Implementations`
through `Planner.Implementations`. A planner can use an implementation source
without a resolver. Candidates are expressions of the same checked signature;
only winning rewrites call their `Select` function. Signature resolution never
uses cost to resolve semantic ambiguity.

`FuncValue` contains a signature and runtime implementation. It has no
backlink to a compiler or native code tree. Native registration adapters,
including `code.Overload` and the native resolver's binding cache, belong to
[code](../code/README.md). Its subpackages implement the intrinsics, and
[exec](../exec/README.md) prepares and evaluates executable expressions and
bound functions. Expressions and generic planning algorithms depend on shared
contracts. The compiler convenience API delegates execution to `exec`; neither
it nor `exec` imports the concrete registry.

An expression compiler receives its registry explicitly:

```go
compiler := plan.Compiler{Operations: code.Registry{}}
program, err := compiler.Compile(tree, nil, nil)
```

`IntrinsicKeyType` describes `{name: str, signature: type}`.
`IntrinsicMapType` is its Map to heterogeneous functions. Every `Intrinsic`
pairs a name with a `FuncValue`. `Check` validates names, complete
signatures, implementations and constructor results; `Key` creates the
canonical Record. Concrete entries discovered through `IntrinsicResolver`
join a finite immutable program-local Map.

A call with a Str callee selects a function by name and static argument
types. Its optional second type-value operand supplies the result for matching
and is not passed to the function. Constructors receive ordinary child functions and immutable
parameters. `Intrinsic.Factory` promises a pure constructor: it must not invoke
children or read runtime inputs. Preparation may evaluate these constructors.
Ordinary kernels run only during program evaluation.

A known Type value can be called with one value argument. Calling `type`
reflects its argument; other descriptors perform the checked cast `value ~> T`,
including expected types for inference. The compiler lowers both cases to
ordinary executable expressions. Reflection uses the named `TypeOf` intrinsic
for effectful arguments. Explicit type literals use `type<T>`. Kernels are
never executed to discover type-valued callees.

The builtin `opt` (`OpOpt`) infers a payload type. `opt<T>(value)` constructs a
checked optional, and `opt<T>()` constructs absence. Calling an Opt value with
`x()` strictly unwraps it; `x(default)` evaluates the default only on absence.
Lowering represents that choice with a binding, the named
`jel.guard.optPresent.v1` predicate, and explicit branches. Runtime behavior
lives under `code/value`; the executor consumes the resulting ordinary core.

`Provider.Prepare(expression, local)` receives an inspection copy of the actual
executable expression and its local function. It returns an equivalent function,
an acceptance flag and an error. Declining retains the local implementation;
an accepted function must keep its signature. Providers inspect intrinsic names,
types and child expressions, with no dependency on engine binding records.
Preparation is shared by expression identity across source-location wrappers.
Invocation values and `Run` are fresh for every evaluation, and provider errors
are propagated without retrying a different implementation.

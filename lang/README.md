# Jel language contracts

`github.com/koct9i/jel/lang` defines operation identities and the contracts
shared by expressions, planners and execution engines. It depends on
[types](../types/README.md) and the Go standard library.

`Operation` describes a stable identity, display name, source spelling,
arity, precedence and evaluation convention. `Operations` returns a copy
of the built-in definitions. Parsing and formatting use these definitions
for precedence and operator-value recognition. `Builtin` resolves named
functions such as `map`, while lexical scope can shadow those names.

```go
op, ok := lang.LookupOperation(lang.OpAdd)
fmt.Println(op.Name, op.Arity, ok) // Add 2 true
fmt.Println(lang.OperatorType(lang.OpAdd)) // Operator<Add>
```

`lang.OperatorType` supplies the language display name for a runtime operator
descriptor. `lang.NamedOperator("Add")` resolves the name used in type syntax.
`types.OperatorOf` retains an opaque identity. `types.OperatorNamed` lets a
caller provide a display name without changing identity or assignability.
The types package has no operation-name table or dependency on `lang`.

| Contract | Responsibility |
| --- | --- |
| `Expr` | Expose origin, runtime type, subtree metrics and code inspection |
| `Registry.NewChecker` | Create one compilation session |
| `IntrinsicSource.Intrinsics` | Expose the immutable builtin Map of concrete functions |
| `IntrinsicResolver.BindIntrinsic` | Bind an explicitly named constructor at a full signature |
| `Resolver` | Check signatures and return valid baseline code |
| `CodeSource` | Offer equivalent code and available fusions to planning |
| `Checker` | Combine both interfaces for the session factory |
| `Code` | Retain a checked signature, implementation, children and capture routing |
| `Executor` | Invoke an operation under its evaluation convention |
| `Provider`, `CallProvider` | Prepare equivalent binary or general applications |
| `Fusion` | Identify a named constructor for a supported composition |

`lang.Expr` is a read-only interface with `Origin()`, `Type()`, `Metrics()`
and `Code()` methods. Metrics describe the whole executable subtree, and
code inspection returns a copy or nil when no operation is bound.
`expr.Expr` extends it with source-tree links and structural annotation methods.
Both source and lowered executable nodes implement this interface.
Other expression representations can implement the base interface without
depending on concrete syntax nodes.

The expression checker accepts `Resolver`. The [planner](../plan/README.md)
accepts `CodeSource` through `Planner.CodeSource`. Both can use the same engine
session and share its resolved signatures. A consumer implementing only
planning can supply a code source without implementing a resolver.

The package also owns callable values, `Run`, resolved algebraic properties,
structural metric counters and type patterns. Laws belong to resolved
signatures. [plan.CompareMetrics](../plan/cost.go) defines the default cost
ranking. Concrete native operations, collection loops, registry caches and
facts used to establish fusion provenance live in [exec](../exec/README.md).

An expression compiler receives a `lang.Registry` explicitly. Supply
`exec.Registry{}` through `Compiler.Operations` or as the last argument to
`plan.Compile` and `plan.CompileWithTypes` for the built-in engine.

```go
compiler := plan.Compiler{Operations: exec.Registry{}}
program, err := compiler.Compile(tree, types.NeverType, nil)
```

`expr` and `plan` use these contracts without importing the concrete engine.
`exec` retains aliases for common types and pattern helpers, allowing native
declarations to keep using `exec.Code` and `exec.Pattern`.

Treat bound code and its children as immutable. Providers receive
inspection copies and preserve checked values, read order and errors. Each
prepared operation receives fresh invocation values on every run.

`IntrinsicKeyType` describes `{name: String, signature: Type}` and
`IntrinsicMapType` describes its Map to heterogeneous callable values.
Each `Intrinsic` pairs a name with a `FunctionValue`; its signature is part of
the key. `Intrinsic.Check()` validates names, signatures, implementations and
constructor results. Registries and the compiler use this same check.
`Intrinsic.Key()` constructs the canonical name/signature Record. An optional `IntrinsicSource` implemented by a registry provides the
Map as a `types.CollectionView`. A compiler using `$intr` consumes that
contract without importing an execution engine. Compiling executable operations requires their named intrinsic bindings.
A registry may also implement `IntrinsicResolver` for parameterized families.
Concrete entries discovered during compilation join a finite program-local Map.

`Code.Kernel` records a stable name and whether it selects a constructor.
Constructors receive child kernel functions followed by immutable `Parameters`.
`Code.Function()` exposes an unbound function with an explicit callable argument;
`Code.View(target, signature)` binds a callable value. `Intrinsic.Factory` marks
a pure constructor: it returns a Function without invoking children or reading
runtime inputs. `Preparation` binds selected functions through providers while
sharing immutable code and retaining fresh invocation values.

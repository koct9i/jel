# Expression planning and optimization in Jel

**Design draft 0.1 · 27 December 2026**  
Companion to *Implementing the Jel AST in Go*, *Jel operation kernels in Go* and *First-class operators and kernel matching in Jel*.

The planner takes a checked `Expr` tree and returns an executable `Expr` tree. It can replace a subtree with one kernel call, keep its existing implementation or delegate it to a Store provider. The source tree stays available for JSON serialization and diagnostics.

**The checker decides what an expression means. The planner chooses how to run it.** A checked call already has a resolved operation, signature and valid local implementation. Every alternative must implement that same contract.

The Go excerpts describe interfaces and algorithms. They use the companion drafts’ types and omit routine constructors and error plumbing.

## 1. One expression, two execution trees

Assume `$x` is an `Array<Float>` and `$a` and `$b` are `Int` parameters.

```jel
$map($map($x, (*)(_, $a)), (+)(_, $b))
```

The checker resolves both calls to the built-in `MapEach`. The two callbacks bind to `Mul(Float, Int) → Float` and `Add(Float, Int) → Float`. For `$x = [1.5, 3.5]`, `$a = 2` and `$b = 1`, both plans must produce `[4.0, 8.0]`.

| Tree | Expression in internal notation |
|---|---|
| Checked | `MapEach(MapEach(x, mul), add)` |
| Separate vector kernels | `Exec(Shift, Exec(Scale, x, mul), add)` |
| Fused vector kernel | `Exec(ScaleShift, x, mul, add)` |

Here `mul` and `add` stand for the two partial expressions. They remain inputs to the chosen kernel. Their captures come from the current evaluation, so changing `$a` or `$b` does not require replanning.

The fused plan reads the input once and skips the intermediate Array. The two arithmetic operations still have their original rounding points.

## 2. What the pass owns

```go
type Pass interface {
    Rewrite(p *Planner, root Expr) (Expr, error)
}

type Planner struct {
    Registry *Registry
    Snapshot *PlanningSnapshot
    Rules    []Rule

    Facts   map[*Info]Properties
    Stats   map[StatsKey]Stats
    Choices map[PlanKey]*Choice
}
```

Create one planner per compilation. Its snapshot fixes provider capabilities, available statistics, calibration data and anticipated program reuse for that session. A compiled program can outlive the snapshot. Its correctness must hold for every input allowed by the checked types.

| Stage | Reads | Returns |
|---|---|---|
| Check | Bound AST and type environment | Checked tree with resolved signatures and local kernels |
| Simplify | Checked tree and semantic properties | Equivalent checked tree |
| Plan | Simplified tree, statistics and kernel registry | Best available implementation for each requested subtree |
| Emit | Winning choices | Executable tree with kernels assigned |

The first two tree forms use the existing concrete node types. Emission can introduce an internal `Exec` node for eager operations. References, literals, bindings and control flow can retain their original types. The public parser and JSON codec never need to understand `Exec`.

The compiler calls `Plan` after checking and freezes the returned root into the program. Each simplification pass receives the root returned by the preceding pass.

```go
func (p *Planner) Plan(root Expr, passes ...Pass) (Expr, error) {
    for _, pass := range passes {
        next, err := pass.Rewrite(p, root)
        if err != nil {
            return nil, err
        }
        root = next
    }
    q := Request{E: root, Env: p.Snapshot.Root, Want: LayoutNative}
    return p.best(q).emit(), nil
}
```

`LayoutNative` requests the normal runtime representation of the checked result. A planner with no additional rules still produces an executable program using the local implementations.

### Rebuilding an expression

Treat checked nodes as immutable. Visit children in their binding scopes and rebuild a parent only when a child changes. Preserve its origin and bound symbols. Revalidate the operation and type of each newly constructed node before returning it.

A simplification pass can replace a conditional with its selected arm when the condition is a Boolean literal and the arm has the required result type. It must preserve any conversion introduced by checking. It must also leave errors in unreachable branches unobserved.

Run each simplification pass once in a declared order. Revisit a replacement in the same pass only if the rule decreases a defined measure, such as node count. Keep equivalent physical implementations for the planning stage.

## 3. Facts, estimates and work

Use properties to check legality, statistics to estimate input and output sizes, and costs to compare implementations.

### Semantic properties

```go
type Properties struct {
    Pure, Deterministic, Total bool
    Free                      []*Symbol
}
```

Derive properties bottom-up from checked contracts and children. `Total` means the expression cannot raise a Jel error for inputs in its contract. Each flag requires proof. For a higher-order call, distinguish constructing a callback from invoking its body.

Cache these facts by `e.info()`, the address of the embedded `Info`. This identity is local to the checked tree. A new node has a fresh address. Reusing an unchanged subtree preserves its cached facts.

### Result statistics

```go
type Source uint8

const (
    Unknown Source = iota
    Heuristic
    Observed
    Provider
    Exact
)

type Estimate struct {
    Value  float64
    Source Source
}

type Stats struct {
    Items     Estimate // members per collection result
    ItemBytes Estimate // mean payload size per member
    TrueRatio Estimate // fraction of Boolean results that are true
}

type StatsKey struct {
    Node *Info
    Env  *Environment
}
```

`Environment` is an immutable description of the current bindings, input population and expected invocation count per program run. Intern equivalent environments within a session. A predicate evaluated after a filter may see a very different population from the same predicate on the original input.

| Expression | Result estimate | Child evaluation |
|---|---|---|
| `MapEach(xs, f)` | Same item count as `xs` | Construct `f` once and invoke it once per item |
| `Filter(xs, p)` | Input count × estimated true ratio of `p` | Evaluate `p` in the item scope |
| `And(a, b)` | Use a conditional estimate for `b` if available | Evaluate `b` only where `a` is true |
| Exact Map addition | Same support as either input on success | Validate equal supports unless already proven |

For example, filtering 100,000 users at an estimated 20% match rate invokes the predicate 100,000 times and projects about 20,000 names. A scalar predicate returns one Boolean on each invocation.

An empty input and an unknown size are distinct. Propagate unknowns through estimates unless a known fact determines the answer. Preserve the provenance of derived values in the explanation. Statistics can guide a choice but cannot prove type safety, exact key alignment or absence of errors.

### Execution cost

```go
type Cost struct {
    Calls, ElementOps       Estimate
    ReadBytes, WrittenBytes Estimate
    AllocBytes, RemoteBytes Estimate
    SetupNS, RunNS          Estimate
}
```

Each kernel supplies its **local** cost, excluding evaluation of its input expressions. `SetupNS` is paid once when preparing a plan. The remaining fields describe one program run under the requested environment, including expected invocation counts. `Calls` counts kernel entries and `ElementOps` counts scalar work inside them.

Keep the metrics separate. Fusion often saves memory traffic, predicate ordering changes invocation counts, and provider execution introduces transfers. A model can estimate time from these counters or use a measured kernel curve. Avoid charging the same work through both routes. Total allocated bytes and peak live memory are different quantities.

## 4. Matching checked expressions

A physical rule recognizes a connected part of the tree and offers an implementation. Its **inputs** are the expressions that remain to be evaluated below the match.

```go
type Request struct {
    E    Expr
    Env  *Environment
    Want Layout
}

type PlanKey struct {
    StatsKey
    Want Layout
}

type Rule interface {
    Match(p *Planner, q Request) (Offer, bool)
}

type Offer struct {
    Rule   string
    Inputs []Request
    Local  Cost
    Emit   func(inputs []Expr) Expr
}
```

`Want` describes the representation the parent can consume, such as a dense Float array or a scalar value. A kernel requiring dense storage must request it from its child. Include packing or conversion work in the offer if needed. A rule can decline when the required representation is unavailable.

Index rules by resolved root operation and arity. Within a rule, use ordinary Go destructuring helpers. Reuse the type matcher from kernel resolution for signature constraints. A local function named `$map` must not match the built-in.

### Example rule

```go
type FuseScaleShift struct{}

func (FuseScaleShift) Match(p *Planner, q Request) (Offer, bool) {
    inner, add, ok := matchMapRight(q.E, Add)
    if !ok {
        return Offer{}, false
    }
    x, mul, ok := matchMapRight(inner, Mul)
    if !ok || !p.safeToFuse(inner, mul, add) {
        return Offer{}, false
    }
    return p.offer(q, ScaleShiftF64I64, x, mul, add)
}
```

`matchMapRight(e, op)` requires a resolved `MapEach` over an Array and a callback of type `Partial<Operator<op>, _, Int>`. It returns the Array expression and the original callback expression. It checks slot order even for seemingly commutative operators. It can recognize a reference to a typed partial without inspecting its captured value.

`safeToFuse` checks the change in evaluation order. The original expression finishes the first map before constructing `add`. The fused call constructs `add` before iterating. For the first implementation, require pure, deterministic, total callbacks and callback construction, with no observable effects in the removed traversal. Reject a match if interleaving could change which error appears first.

`p.offer` verifies the exact child signatures, rounding rules, requested output layout and kernel availability. It builds input requests for `x`, `mul` and `add`, estimates local work and supplies a constructor for the eventual `Exec`. A missing specialization simply removes that candidate.

The same matcher supports three independent rules. Each row describes exactly which inputs the chosen kernel receives.

| Recognized tree | Kernel | Inputs left to plan |
|---|---|---|
| `MapEach(xs, mul)` | `Scale` | `xs`, `mul` |
| `MapEach(ys, add)` | `Shift` | `ys`, `add` |
| `MapEach(MapEach(xs, mul), add)` | `ScaleShift` | `xs`, `mul`, `add` |

## 5. Choosing between overlapping matches

A child may already have a good vector kernel when a parent discovers a larger fusion. Keep matching against the simplified tree until selection finishes. For each request, compare the ordinary one-node implementation with every legal rule rooted there.

```go
type Choice struct {
    Offer    Offer
    Children []*Choice
    Total    Cost
}

func (p *Planner) best(q Request) *Choice {
    key := q.key() // node identity, environment and required layout
    if c, ok := p.Choices[key]; ok {
        return c
    }

    best := p.price(p.baseline(q))
    for _, rule := range p.rulesFor(q.E) {
        offer, ok := rule.Match(p, q)
        if !ok {
            continue
        }
        candidate := p.price(offer)
        if p.better(candidate, best) {
            best = candidate
        }
    }
    p.Choices[key] = best
    return best
}

func (p *Planner) price(o Offer) *Choice {
    c := &Choice{Offer: o, Total: o.Local}
    for _, input := range o.Inputs {
        child := p.best(input)
        c.Children = append(c.Children, child)
        c.Total = c.Total.Plus(child.Total)
    }
    return c
}
```

The baseline preserves the checked local implementation and requests plans for its direct children. For a literal or reference it returns the original leaf. For a conditional it rebuilds a conditional with planned branches. Each branch request carries its expected invocation count. `Plus` adds these already weighted costs without multiplying by branch probabilities again.

The planner accepts only requests with a feasible baseline. Every recursive request descends to a strict subtree, so the search terminates.

The fused offer covers both `MapEach` nodes. Its input requests skip the inner map entirely. Charging the previously selected `Scale` plan as well would count work that the fused kernel removes.

With a fixed number of rules, bounded pattern depth and one environment and layout per node, planning takes linear time in tree size. More generally, count distinct requests and the offers examined for each. This dynamic program assumes additive costs and a tree. For an explicit `let` binding, charge its producer once and price references as reads. Keep cross-binding fusion out of the first implementation.

### Decision policy

For a calibrated time model and `R ≥ 1` expected runs, minimize the following estimate.

```text
time per run = RunNS + SetupNS / R
gain         = time before − time after
```

Compare alternatives under the same environment and output requirements. Keep the incumbent on a tie. Visit rules in stable registration order. If either estimate is unknown, retain the baseline unless the pass has a defined comparison using known metrics. For instance, a fusion rule may compare bytes directly when element work, setup and layout costs are known to be equivalent.

## 6. Worked estimate

Assume dense eight-byte Float elements, separate fresh output buffers and no other consumer of the intermediate. Both plans read the same callback captures. The following counts cover only the two maps and exclude their common inputs.

| Metric for N elements | Scale then Shift | ScaleShift |
|---|---:|---:|
| Vector kernel calls | 2 | 1 |
| Element operations | 2N | 2N |
| Payload bytes read | 16N | 8N |
| Payload bytes written | 16N | 8N |
| Payload bytes allocated | 16N | 8N |

For a million elements the fused plan saves **16 MB of logical memory traffic** and **8 MB of allocations**. Cache behavior determines how much physical memory traffic changes.

For illustration, suppose the separate kernels take `100 + 4N` ns per run and the fused kernel takes `100 + 2N` ns plus 600 ns of one-time setup. These coefficients are invented to show the decision boundary. A real registry would use benchmarks.

| N | Expected runs | Separate, ns/run | Fused, ns/run | Choice |
|---:|---:|---:|---:|---|
| 128 | 1 | 612 | 956 | Separate |
| 300 | 1 | 1,300 | 1,300 | Separate on tie |
| 1,024 | 1 | 4,196 | 2,748 | Fused |
| 128 | 10 | 612 | 416 | Fused |

The break-even size is `300 / R` elements. For a single run, keep the separate kernels through 300 elements. At 301 elements, the fused plan starts to win under this model.

## 7. Assigning execution kernels

Only the winning choices allocate executable nodes and prepare kernels. The sketch assumes infallible constructors. A provider with fallible preparation must report errors through the emission path before the program is published. The registry can share immutable implementation descriptors across programs.

```go
type Exec struct {
    Info
    Impl *Implementation
    Args []Expr
}

type Implementation struct {
    ID   string
    Eval func(*Run, []Value) (Value, error)
}

func (c *Choice) emit() Expr {
    args := make([]Expr, len(c.Children))
    for i, child := range c.Children {
        args[i] = child.emit()
    }
    return c.Offer.Emit(args)
}
```

For an eager offer, the constructor closes over the selected descriptor and a copy of the checked root’s `Info`. It never closes over data from a particular run.

```go
func bindExec(root Expr, impl *Implementation) func([]Expr) Expr {
    info := *root.info()
    return func(args []Expr) Expr {
        return &Exec{Info: info, Impl: impl, Args: args}
    }
}
```

The copied `Info` preserves type and origin while giving the node a new identity. Retain the origins of covered operations when needed for diagnostics. Existing binary and higher-order kernels can use adapters to this calling convention. A specialized implementation may use a typed loop internally.

The frame carries the current `*Run`. In `Exec.eval`, evaluate `Args` once, left to right, then call `Impl.Eval` with that run and the resulting values.

The fused implementation reads the two `PartialValue` captures once and applies the checked multiply and add in order for every element. Do not contract them into a single floating-point instruction if that changes the result. No overload search occurs in the loop.

Keep lazy expressions such as `and` and conditional branches in nodes that control evaluation themselves. A filter predicate still runs in its item frame. An eager argument list would break both contracts.

### Store providers

A provider may offer a kernel for the same matched subtree. It must support the bound operations, capture routing, key alignment and error behavior. Price preparation, transfer and any local conversion. A provider decline during planning leaves local alternatives available. Propagate an execution failure once the provider starts running.

For example, pushing down `$lookup($a + $b, "x")` still requires validating the complete supports of both Maps. A mismatch at another key must remain observable.

## 8. Invalidation, diagnostics and tests

Rebuilt nodes acquire new `Info` identities. Reuse structural facts for untouched children. Reuse statistics only under the same environment and choices only under the same layout as well. If the registry, model or statistics snapshot changes, start a new planning session. Discard the planner’s caches after emission.

Collect optional elapsed time and row counts per execution site outside the immutable tree. Feed aggregated observations into a future planning snapshot. A measurement of the fused kernel describes the whole fused region.

For an explanation, record the matched rule, origin, estimates, input assumptions and the reason each alternative won or lost. A compact trace for the example could read as follows.

```text
MapEach   Array<Float>   items=1024 (provider estimate)   runs=1
  Shift(Scale(x, mul), add)    4196 ns   allocated=16384 B
  ScaleShift(x, mul, add)      2748 ns   allocated=8192 B   selected
  estimated saving             1448 ns   traffic saved=16384 B
```

Compare the planned program with the checked local evaluator for both results and observable errors. Test the plan shape separately so that silently disabling every optimization cannot pass the suite.

| Case | Expected behavior |
|---|---|
| Empty Array and unknown length | Exact zero stays distinct from missing statistics |
| Two executions with different captures | Same implementation reads the current values each time |
| Shadowed `$map` or reversed partial slots | The scale-and-shift rule declines |
| A later element fails in the first map and an earlier element fails in the second | Preserve the first map’s error |
| A failing expression in a skipped branch | The branch stays unevaluated |
| Parent fusion competes with a specialized child | Compare both full costs and charge the winning region once |
| Same predicate under different filters | Separate statistics for each population |
| Mixed comparison near 2⁵³ or a Map support mismatch | Preserve the checked result or error under local and provider execution |
| Missing fused kernel, unknown costs or tied estimates | Retain a valid baseline |

**First implementation.** Start with one simplification pass, baseline selection, two single-map vector kernels and the fused rule above. Add an explanation trace before calibrating costs. Benchmark across Array sizes and reuse counts, then use those measurements to replace the example coefficients.

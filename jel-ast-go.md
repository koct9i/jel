# Implementing the Jel AST in Go

**Design draft 0.1 · 25 December 2026 · Go 1.27**

The source parser and JSON decoder build the same concrete Go nodes. Each node knows how to resolve its references, check its type and evaluate itself. Generics handle the parts that repeat across those passes. The language rules stay in the node methods.

The running example returns the names of users who meet a minimum age.

```jel
users[age >= $minimum].name
```

```json
{
  ".": [
    {"[]": [{".": "users"}, {">=": [{".": "age"}, {"$": "minimum"}]}]},
    "name"
  ]
}
```

With users Ada (18), Bo (16) and Cy (25), the result is `["Ada","Cy"]` at a minimum of 18 and `["Cy"]` at 21. The same compiled program handles both inputs.

[Node types](#2-concrete-nodes-and-reusable-operations) · [Source](#3-constructing-nodes-from-source) · [JSON](#4-constructing-the-same-nodes-from-json) · [Resolution](#5-name-resolution) · [Checking](#6-type-checking-and-operator-selection) · [Evaluation](#7-evaluation) · [Driver](#8-public-lifecycle-and-example-driver) · [Run the example](#9-running-and-testing-the-example)

## 1. Design and scope

| Stage | Reads | Produces |
|---|---|---|
| Parse or decode | Source tokens or JSON operands | A `Tree` of syntax nodes with source locations |
| Resolve | A tree and a lexical scope | A fresh tree of the same Go types with references bound to symbols |
| Check | Bound nodes and declared types | Inferred types, a comparison implementation and projection decisions |
| Evaluate | A checked `Program` and a fresh frame | A value or an evaluation error |

The parsed tree can be compiled against several environments. Resolution copies each occurrence as it binds names. This combines cloning and binding in one traversal. Checking annotates only the private copy. Evaluation reads the frozen program and keeps all per-run state in frames.

**How to read the code.** The Go blocks form one example program in document order. Section 9 gives a command to extract it. It implements a small subset of Jel covering references, context, nonnegative decimal literals that fit in `int64`, field access, Array filters, projection and `>=`. The surrounding design explains where other Jel forms fit.

The example uses [Go 1.27 generic methods](https://go.dev/doc/go1.27#language) on a concrete `Pair` type. The `Expr` interface has ordinary methods. For Go 1.18 through 1.26, move `Pair.Map` to a package function `mapPair[A, B any](p Pair[A], f func(A) (B, error))` returning `(Pair[B], error)` and change calls from `p.Map(fn)` to `mapPair(p, fn)`.

## 2. Concrete nodes and reusable operations

A Go type identifies the **shape of an expression**. Its Jel type becomes known during checking. The operands of a comparison can have different Go node types, and the same syntax can be checked against different Jel schemas. For this reason the common interface is simply `Expr`.

```go
package main

import (
    "bytes"
    "encoding/json"
    "fmt"
    "strconv"
    "strings"
    "text/scanner"
    "unicode"
)

type Value = any
type Record map[string]Value
type Array []Value

type Type struct {
    name   string
    fields map[string]*Type
    elem   *Type
}

var (
    tInt    = &Type{name: "Int"}
    tString = &Type{name: "String"}
    tBool   = &Type{name: "Bool"}
)

func arrayOf(t *Type) *Type {
    return &Type{name: "Array<" + t.name + ">", elem: t}
}

type Expr interface {
    info() *Info
    resolve(Scope) (Expr, error)
    check() (*Type, error)
    eval(*Frame) (Value, error)
}

type Info struct {
    origin string
    typ    *Type
}

func (i *Info) info() *Info { return i }

func at[N Expr](origin string, n N) N {
    n.info().origin = origin
    return n
}

type Integer struct {
    Info
    N int64
}

type Ref struct {
    Info
    Name string // Empty means the current context, $.
    sym  *Symbol
}

type Field struct {
    Info
    Base Expr
    Name string
    many bool
}

type Binary struct {
    Info
    Pair[Expr]
    Op   string
    impl BinaryFunc
}

type Filter struct {
    Info
    Base, Predicate Expr
    item *Symbol
}
```

Keep the expression fields and semantic annotations distinguishable. For instance, `Binary.Op` belongs to the source program, while `Binary.impl` depends on the operand types. A JSON writer emits the operator and its two syntax operands. It omits `impl`, symbols, inferred types and locations.

### Where generics save code

`at` returns the concrete pointer it receives. The same helper initializes a `*Field` or a `*Filter` without forcing the caller to recover the pointer from an interface.

`Pair.Map` runs one fallible operation on two operands, left to right. It stops at the first error. Each pass supplies its own operation and result type.

```go
type Pair[T any] struct {
    Left, Right T
}

func (p Pair[T]) Map[R any](fn func(T) (R, error)) (Pair[R], error) {
    l, err := fn(p.Left)
    if err != nil {
        return Pair[R]{}, err
    }
    r, err := fn(p.Right)
    if err != nil {
        return Pair[R]{}, err
    }
    return Pair[R]{l, r}, nil
}

func field(pos string, base Expr, name string) *Field {
    return at(pos, &Field{Base: base, Name: name})
}

func currentField(pos, name string) *Field {
    return field(pos, at(pos, &Ref{}), name)
}

func binary(pos, op string, args Pair[Expr]) *Binary {
    return at(pos, &Binary{Pair: args, Op: op})
}

func filter(pos string, args Pair[Expr]) *Filter {
    return at(pos, &Filter{Base: args.Left, Predicate: args.Right})
}
```

| Use of `Pair.Map` | Input | Output |
|---|---|---|
| Decode two JSON operands | `Pair[wire]` | `Pair[Expr]` |
| Resolve a comparison | `Pair[Expr]` | `Pair[Expr]` with bound references |
| Check its operands | `Pair[Expr]` | `Pair[*Type]` |
| Evaluate its operands | `Pair[Expr]` | `Pair[Value]` |

A filter’s second child needs a different scope and runs once per member. The decoder can reuse `Pair.Map` for its operands. The resolver and evaluator must handle the children separately.

## 3. Constructing nodes from source

The example uses `text/scanner` for tokenization and a small recursive-descent grammar. Field access and filtering bind more tightly than the comparison. A full Pratt parser can use the same constructors in its prefix and continuation handlers.

```text
expr  = path [ ">=" path ]
path  = atom { "." identifier | "[" expr "]" }
atom  = identifier | "$" [ identifier ] | integer | "(" expr ")"
```

A bare identifier such as `age` becomes a `Field` whose base is a context reference. A prefixed name such as `$minimum` becomes a lexical `Ref`. The parser needs no knowledge of the user's schema.

```go
type Tree struct{ root Expr }

type parser struct {
    s   scanner.Scanner
    tok rune
    err error
}

func (p *parser) next() { p.tok = p.s.Scan() }

func (p *parser) pos() string {
    return fmt.Sprintf("%d:%d", p.s.Line, p.s.Column)
}

func Parse(src string) (*Tree, error) {
    p := new(parser)
    p.s.Init(strings.NewReader(src))
    p.s.Mode = scanner.ScanIdents | scanner.ScanInts
    p.s.Error = func(s *scanner.Scanner, msg string) {
        if p.err == nil {
            p.err = fmt.Errorf("%s: %s", p.pos(), msg)
        }
    }
    p.next()
    root, err := p.expr()
    if p.err != nil {
        return nil, p.err
    }
    if err != nil {
        return nil, err
    }
    if p.tok != scanner.EOF {
        return nil, fmt.Errorf("%s: unexpected %q", p.pos(), p.s.TokenText())
    }
    return &Tree{root}, nil
}

func (p *parser) expr() (Expr, error) {
    left, err := p.path()
    if err != nil || p.tok != '>' || p.s.Peek() != '=' {
        return left, err
    }
    pos := p.pos()
    p.next() // =
    p.next() // first token of the right operand
    right, err := p.path()
    if err != nil {
        return nil, err
    }
    return binary(pos, ">=", Pair[Expr]{left, right}), nil
}
```

### Building the path

Start with one atom. Each suffix wraps the tree built so far. A bracket opens a nested expression, so the comparison belongs to the predicate and `.name` applies to the complete filter.

```go
func (p *parser) path() (Expr, error) {
    pos, text := p.pos(), p.s.TokenText()
    var x Expr
    switch p.tok {
    case scanner.Ident:
        x = currentField(pos, text)
        p.next()
    case '$':
        p.next()
        name := ""
        if p.tok == scanner.Ident {
            name = p.s.TokenText()
            p.next()
        }
        x = at(pos, &Ref{Name: name})
    case scanner.Int:
        n, err := strconv.ParseInt(text, 10, 64)
        if err != nil {
            return nil, fmt.Errorf("%s: %w", pos, err)
        }
        x = at(pos, &Integer{N: n})
        p.next()
    case '(':
        p.next()
        inner, err := p.expr()
        if err != nil {
            return nil, err
        }
        if p.tok != ')' {
            return nil, fmt.Errorf("%s: expected )", p.pos())
        }
        x = inner
        p.next()
    default:
        return nil, fmt.Errorf("%s: expected expression", pos)
    }
    for {
        pos = p.pos()
        switch p.tok {
        case '.':
            p.next()
            if p.tok != scanner.Ident {
                return nil, fmt.Errorf("%s: expected field", p.pos())
            }
            x = field(pos, x, p.s.TokenText())
            p.next()
        case '[':
            p.next()
            pred, err := p.expr()
            if err != nil {
                return nil, err
            }
            if p.tok != ']' {
                return nil, fmt.Errorf("%s: expected ]", p.pos())
            }
            x = filter(pos, Pair[Expr]{x, pred})
            p.next()
        default:
            return x, nil
        }
    }
}
```

## 4. Constructing the same nodes from JSON

The JSON reader dispatches on the single operator key. It checks arity and payload shape before constructing the node. It reads a field label as a string and a base as an expression, even when both occur in the same JSON array.

| Jel | JSON | Constructor result |
|---|---|---|
| `age` | `{".":"age"}` | `Field(Ref(""), "age")` |
| `$minimum` | `{"$":"minimum"}` | `Ref("minimum")` |
| `$` | `{"$":null}` | `Ref("")` |
| `age >= 18` | `{">=":[{".":"age"},18]}` | `Binary(">=", Field(Ref(""), "age"), Integer(18))` |
| `users[active]` | `{"[]":[{".":"users"},{".":"active"}]}` | `Filter(currentField("users"), currentField("active"))` |

A `wire` value carries a raw JSON fragment and its diagnostic path. The decoder reads the operator key as a token so that a second key, including a duplicate, cannot overwrite the first. The initial `json.Valid` check covers the entire document. Each nested fragment then comes from a validated payload.

```go
type wire struct {
    raw  json.RawMessage
    path string
}

func DecodeJSON(data []byte) (*Tree, error) {
    if !json.Valid(data) {
        return nil, fmt.Errorf("invalid JSON")
    }
    root, err := decode(wire{data, "#"})
    if err != nil {
        return nil, err
    }
    return &Tree{root}, nil
}

func ident(s string) bool {
    for i, r := range s {
        if r != '_' && !unicode.IsLetter(r) && !(i > 0 && unicode.IsDigit(r)) {
            return false
        }
    }
    return s != ""
}
```

### Reading an operator

A compact path may have several labels. Decode the first operand once, then wrap it in a `Field` for every subsequent label. For `[]` and `>=`, both payload elements are expressions.

```go
func decode(w wire) (Expr, error) {
    raw := bytes.TrimSpace(w.raw)
    pos := w.path
    if len(raw) == 0 {
        return nil, fmt.Errorf("%s: missing expression", pos)
    }
    if raw[0] != '{' {
        n, err := strconv.ParseInt(string(raw), 10, 64)
        if err != nil || n < 0 || raw[0] == '-' {
            return nil, fmt.Errorf("%s: expected operator or nonnegative integer literal", pos)
        }
        return at(pos, &Integer{N: n}), nil
    }

    d := json.NewDecoder(bytes.NewReader(raw))
    if _, err := d.Token(); err != nil {
        return nil, err
    }
    key, err := d.Token()
    op, ok := key.(string)
    if err != nil || !ok {
        return nil, fmt.Errorf("%s: expected operator key", pos)
    }
    var payload json.RawMessage
    if err := d.Decode(&payload); err != nil {
        return nil, err
    }
    if d.More() {
        return nil, fmt.Errorf("%s: expected exactly one key", pos)
    }
    pos += "/" + op

    var name string
    if op == "$" {
        if string(payload) == "null" {
            return at(pos, &Ref{}), nil
        }
        if json.Unmarshal(payload, &name) != nil || !ident(name) {
            return nil, fmt.Errorf("%s: invalid variable name", pos)
        }
        return at(pos, &Ref{Name: name}), nil
    }
    if op == "." && json.Unmarshal(payload, &name) == nil && ident(name) {
        return currentField(pos, name), nil
    }

    var args []json.RawMessage
    if json.Unmarshal(payload, &args) != nil || len(args) < 2 {
        return nil, fmt.Errorf("%s: expected at least two operands", pos)
    }
    if op == "." {
        base, err := decode(wire{args[0], pos + "/0"})
        if err != nil {
            return nil, err
        }
        for i, rawName := range args[1:] {
            loc := fmt.Sprintf("%s/%d", pos, i+1)
            var label string
            if json.Unmarshal(rawName, &label) != nil || !ident(label) {
                return nil, fmt.Errorf("%s: expected field name", loc)
            }
            base = field(loc, base, label)
        }
        return base, nil
    }
    if (op != "[]" && op != ">=") || len(args) != 2 {
        return nil, fmt.Errorf("%s: unsupported operator or wrong arity", pos)
    }
    inputs := Pair[wire]{wire{args[0], pos + "/0"}, wire{args[1], pos + "/1"}}
    operands, err := inputs.Map(decode)
    if err != nil {
        return nil, err
    }
    if op == "[]" {
        return filter(pos, operands), nil
    }
    return binary(pos, op, operands), nil
}
```

Both readers now produce the following shape. The empty reference name represents `$`. The two empty references will bind to different symbols.

```text
Field(
  Filter(
    Field(Ref(""), "users"),
    Binary(">=", Field(Ref(""), "age"), Ref("minimum"))
  ),
  "name"
)
```

The full JSON grammar also accepts ordinary Records, Arrays, other literals and special forms. Add its object classification rule **before** dispatching on a single reserved key. Under `@literal`, construct constant data recursively without dispatching on any operator. Under `@record`, interpret the field values as expressions. The companion draft *Jel AST in JSON*, version 0.1, defines those forms.

## 5. Name resolution

A symbol represents a declaration. Each reference points to that symbol. Its runtime value lives in an evaluation frame. The root scope provides the input context and external names, and a filter introduces a new context only for its predicate.

| Occurrence | Binding | Type in this example |
|---|---|---|
| Implicit `$` in `users` | Root context | `Root` |
| Implicit `$` in `age` | Filter item | `User` |
| `$minimum` | External symbol | `Int` |
| `name` after the filter | Field label on the filtered result | Projected to `Array<String>` |

The resolver handles lexical names and context references. It leaves Record field lookup to the checker, which knows the base type.

```go
type Symbol struct {
    name string
    typ  *Type
}

type Scope struct {
    current *Symbol
    names   map[string]*Symbol
}

func (n *Integer) resolve(s Scope) (Expr, error) {
    return at(n.origin, &Integer{N: n.N}), nil
}

func (n *Ref) resolve(s Scope) (Expr, error) {
    sym := s.current
    if n.Name != "" {
        sym = s.names[n.Name]
    }
    if sym == nil {
        return nil, fmt.Errorf("%s: undefined $%s", n.origin, n.Name)
    }
    return at(n.origin, &Ref{Name: n.Name, sym: sym}), nil
}

func (n *Field) resolve(s Scope) (Expr, error) {
    base, err := n.Base.resolve(s)
    if err != nil {
        return nil, err
    }
    return field(n.origin, base, n.Name), nil
}

func (n *Binary) resolve(s Scope) (Expr, error) {
    pair, err := n.Pair.Map(func(e Expr) (Expr, error) {
        return e.resolve(s)
    })
    if err != nil {
        return nil, err
    }
    return binary(n.origin, n.Op, pair), nil
}

func (n *Filter) resolve(s Scope) (Expr, error) {
    base, err := n.Base.resolve(s)
    if err != nil {
        return nil, err
    }
    item := &Symbol{name: "$"}
    s.current = item // Scope is a local copy. The external name map is read-only.
    pred, err := n.Predicate.resolve(s)
    if err != nil {
        return nil, err
    }
    out := filter(n.origin, Pair[Expr]{base, pred})
    out.item = item
    return out, nil
}
```

The new item symbol has no type yet. The checker must first discover the element type of the filter's input. When adding blocks or functions, create a child lexical scope for local declarations instead of writing to a shared name map.

## 6. Type checking and operator selection

The checker traverses the bound tree and stores the result type on each node. A filter checks its input before assigning the item type and checking the predicate. A field projection inspects at most one collection layer.

The scalar adapter converts a typed Go comparison into a common runtime function. Go checks the native function signature. Jel chooses the overload using its own type descriptors. The same Go representation could later support several nominal Jel types.

```go
type BinaryFunc func(Value, Value) (Value, error)

func adapt[A, B, R any](fn func(A, B) R) BinaryFunc {
    return func(x, y Value) (Value, error) {
        a, okA := x.(A)
        b, okB := y.(B)
        if !okA || !okB {
            return nil, fmt.Errorf("unexpected operand representations %T and %T", x, y)
        }
        return fn(a, b), nil
    }
}

func check(e Expr) (*Type, error) {
    t, err := e.check()
    if err != nil {
        return nil, err
    }
    e.info().typ = t
    return t, nil
}

func (n *Integer) check() (*Type, error) { return tInt, nil }

func (n *Ref) check() (*Type, error) {
    if n.sym.typ == nil {
        return nil, fmt.Errorf("%s: missing type for %s", n.origin, n.sym.name)
    }
    return n.sym.typ, nil
}

func (n *Field) check() (*Type, error) {
    base, err := check(n.Base)
    if err != nil {
        return nil, err
    }
    n.many = base.elem != nil
    if n.many {
        base = base.elem
    }
    result := base.fields[n.Name]
    if result == nil {
        return nil, fmt.Errorf("%s: %s has no field %q", n.origin, base.name, n.Name)
    }
    if n.many {
        return arrayOf(result), nil
    }
    return result, nil
}
```

### Choosing the comparison

The comparison passes the same check function to both children. The filter below it uses a different sequence because the predicate depends on the type of the input.

```go
func (n *Binary) check() (*Type, error) {
    args, err := n.Pair.Map(check)
    if err != nil {
        return nil, err
    }
    switch {
    case n.Op == ">=" && args.Left == tInt && args.Right == tInt:
        n.impl = adapt(func(a, b int64) bool { return a >= b })
    case n.Op == ">=" && args.Left == tString && args.Right == tString:
        n.impl = adapt(func(a, b string) bool { return a >= b })
    default:
        return nil, fmt.Errorf("%s: unsupported %s %s %s",
            n.origin, args.Left.name, n.Op, args.Right.name)
    }
    return tBool, nil
}

func (n *Filter) check() (*Type, error) {
    base, err := check(n.Base)
    if err != nil {
        return nil, err
    }
    if base.elem == nil {
        return nil, fmt.Errorf("%s: filter requires an Array", n.origin)
    }
    n.item.typ = base.elem
    pred, err := check(n.Predicate)
    if err != nil {
        return nil, err
    }
    if pred != tBool {
        return nil, fmt.Errorf("%s: predicate must be Bool, got %s",
            n.Predicate.info().origin, pred.name)
    }
    return base, nil
}
```

The result of checking `users[age >= $minimum].name` is `Array<String>` even for an empty input. Only the three shared primitive descriptors use pointer identity for equality in this example. A general checker needs structural equality for composite types and declared identity for nominal types.

## 7. Evaluation

A frame associates a symbol with a value for one invocation. The filter extends the frame for each item. A reference walks outward by symbol identity, so a nested filter cannot accidentally capture an unrelated variable with the same spelling.

```go
type Frame struct {
    parent *Frame
    sym    *Symbol
    value  Value
}

func (n *Integer) eval(f *Frame) (Value, error) { return n.N, nil }

func (n *Ref) eval(f *Frame) (Value, error) {
    for f != nil {
        if f.sym == n.sym {
            return f.value, nil
        }
        f = f.parent
    }
    return nil, fmt.Errorf("%s: no value for $%s", n.origin, n.Name)
}

func (n *Field) eval(f *Frame) (Value, error) {
    base, err := n.Base.eval(f)
    if err != nil {
        return nil, err
    }
    get := func(v Value) (Value, error) {
        r, ok := v.(Record)
        if !ok {
            return nil, fmt.Errorf("%s: expected Record, got %T", n.origin, v)
        }
        x, found := r[n.Name]
        if !found {
            return nil, fmt.Errorf("%s: missing field %q", n.origin, n.Name)
        }
        return x, nil
    }
    if !n.many {
        return get(base)
    }
    items, ok := base.(Array)
    if !ok {
        return nil, fmt.Errorf("%s: expected Array, got %T", n.origin, base)
    }
    out := make(Array, len(items))
    for i, item := range items {
        out[i], err = get(item)
        if err != nil {
            return nil, err
        }
    }
    return out, nil
}
```

### Evaluating the predicate

With a minimum of 18, the Ada frame binds the item symbol to Ada’s Record. The age reference reads 18 from that frame, while the minimum reference finds 18 in the enclosing frame. The comparison succeeds and the filter appends the original Record.

```go
func (n *Binary) eval(f *Frame) (Value, error) {
    args, err := n.Pair.Map(func(e Expr) (Value, error) {
        return e.eval(f)
    })
    if err != nil {
        return nil, err
    }
    return n.impl(args.Left, args.Right)
}

func (n *Filter) eval(f *Frame) (Value, error) {
    base, err := n.Base.eval(f)
    if err != nil {
        return nil, err
    }
    items, ok := base.(Array)
    if !ok {
        return nil, fmt.Errorf("%s: expected Array, got %T", n.origin, base)
    }
    out := make(Array, 0, len(items))
    for _, item := range items {
        inner := &Frame{parent: f, sym: n.item, value: item}
        result, err := n.Predicate.eval(inner)
        if err != nil {
            return nil, err
        }
        keep, ok := result.(bool)
        if !ok {
            return nil, fmt.Errorf("%s: predicate returned %T", n.origin, result)
        }
        if keep {
            out = append(out, item)
        }
    }
    return out, nil
}
```

`Pair.Map` is appropriate for the eager comparison. Short-circuit operators must decide whether to visit the right operand after evaluating the left one. Keep that decision in a separate logical node.

## 8. Public lifecycle and example driver

`Tree.Compile` returns a program only after resolution and checking succeed. A failed compilation discards the private copy. `Program.Eval` creates fresh bindings on every call. This example treats every declared external variable as a required input. The host supplies immutable schemas and values that match their declarations. A production JSON input boundary should validate data against that schema before evaluation.

```go
type Program struct {
    root  Expr
    scope Scope
}

func (t *Tree) Compile(input *Type, names map[string]*Type) (*Program, error) {
    s := Scope{
        current: &Symbol{name: "$", typ: input},
        names:   make(map[string]*Symbol),
    }
    for name, typ := range names {
        s.names[name] = &Symbol{name: name, typ: typ}
    }
    root, err := t.root.resolve(s)
    if err != nil {
        return nil, err
    }
    if _, err := check(root); err != nil {
        return nil, err
    }
    return &Program{root, s}, nil
}

func (p *Program) Type() *Type { return p.root.info().typ }

func (p *Program) Eval(input Value, vars Record) (Value, error) {
    f := &Frame{sym: p.scope.current, value: input}
    for name, sym := range p.scope.names {
        v, ok := vars[name]
        if !ok {
            return nil, fmt.Errorf("missing value for $%s", name)
        }
        f = &Frame{parent: f, sym: sym, value: v}
    }
    return p.root.eval(f)
}
```

### Running both readers against the same data

The example driver uses `must` to stop on an unexpected error. Parser, checker and evaluator methods return errors to their caller.

```go
func must[T any](v T, err error) T {
    if err != nil {
        panic(err)
    }
    return v
}

func main() {
    src := "users[age >= $minimum].name"
    data := `{".":[{"[]":[{".":"users"},{">=":[{".":"age"},{"$":"minimum"}]}]},"name"]}`
    source := must(Parse(src))
    decoded := must(DecodeJSON([]byte(data)))

    user := &Type{name: "User", fields: map[string]*Type{
        "age": tInt, "name": tString,
    }}
    root := &Type{name: "Root", fields: map[string]*Type{
        "users": arrayOf(user),
    }}
    names := map[string]*Type{"minimum": tInt}
    input := Record{"users": Array{
        Record{"name": "Ada", "age": int64(18)},
        Record{"name": "Bo", "age": int64(16)},
        Record{"name": "Cy", "age": int64(25)},
    }}

    want := []string{`["Ada","Cy"]`, `["Cy"]`, `[]`}
    for _, tree := range []*Tree{source, decoded} {
        program := must(tree.Compile(root, names))
        if program.Type().name != "Array<String>" {
            panic("unexpected result type")
        }
        fmt.Println(program.Type().name)
        for i, minimum := range []int64{18, 21, 30} {
            result := must(program.Eval(input, Record{"minimum": minimum}))
            got := string(must(json.Marshal(result)))
            if got != want[i] {
                panic(fmt.Sprintf("minimum %d: got %s, want %s", minimum, got, want[i]))
            }
            fmt.Println(minimum, got)
        }
    }
}
```

## 9. Running and testing the example

**Verification status.** The source and JSON fixtures were checked for structural agreement, and the expected values were calculated independently. The Go example still needs a compiler run.

From the directory containing `jel-ast-go.md`, extract the Go blocks into a temporary directory. The program uses only the Go standard library.

```sh
workdir=$(mktemp -d)
awk '/^```go$/ { emit=1; next } /^```$/ { emit=0 } emit' jel-ast-go.md > "$workdir/main.go"
go run "$workdir/main.go"
```

The driver checks the output type and compares each result with the expected JSON. A successful run should print the following lines, first for the source parser and then for the JSON decoder.

```text
Array<String>
18 ["Ada","Cy"]
21 ["Cy"]
30 []
Array<String>
18 ["Ada","Cy"]
21 ["Cy"]
30 []
```

The three thresholds exercise the inclusive comparison, preservation of a singleton Array and preservation of an empty Array. They also reveal accidental reuse of a previous evaluation's bindings.

### Additional cases for a conformance suite

| Case | Expected behavior |
|---|---|
| Parse `users[age >= 18].name` and decode the corresponding JSON with the number `18` | Both select Ada and Cy without an external variable. |
| Decode `{">=":[1]}` | Reject the missing operand during decoding. |
| Decode `{"$":"x","$":"y"}` | Reject the duplicate key before binding. |
| Compile the running example without declaring `minimum` | Resolution reports an undefined variable. |
| Declare `minimum` as `String` | Checking rejects `Int >= String`. |
| Compile `users[age].name` | Checking rejects an integer predicate. |
| Compile `users[age >= $minimum].missing` | Checking reports an unknown field on `User`. |
| Declare `minimum` but omit its runtime value | Evaluation reports the missing input. |
| Compile twice from the same tree with different declarations | A failed second compilation leaves the first program usable. |

When the encoder is added, compare canonical JSON from both readers before and after compilation. Equality should ignore source coordinates and semantic annotations. This catches structural differences that identical sample results might hide.

## 10. Extending the implementation

| Feature | Reusable mechanism | Rule specific to Jel |
|---|---|---|
| Calls and Array literals | A fallible `List[T].Map` analogous to `Pair.Map` | Preserve argument order and check callable signatures. A named call and general application construct the same `Call`. |
| Blocks and functions | A typed parameter or binding list | Introduce names in lexical order. Capture frames for closures. |
| Map literals | A list of key and value pairs | Check key capabilities and report collisions using Jel key equality. |
| Projection on Maps | A projection strategy selected by the checker | Retain keys and traversal guarantees when transforming values. |
| Arithmetic on Maps | Adapt scalar implementations and select a lifting strategy | Validate compatible key schemas statically. Check exact support at evaluation time. |
| Pipelines | An ordered list of call stages | Account for the incoming argument before checking each stage's arity. |
| Type expressions | A separate syntax family for types | Resolve nominal identities before choosing overloads. |

Keep node methods together by family in one Go package. A practical first split is `expr.go`, `parse.go`, `decode.go`, `reference.go`, `navigation.go`, `operator.go` and `program.go`. Move native type descriptors and host integration into supporting packages when their APIs settle.

The key ownership rule is simple. **The tree owns syntax, the program owns checked symbols and operations, and each evaluation owns its frames.** That separation keeps the same node definitions useful for two input formats, repeated compilation and concurrent execution.

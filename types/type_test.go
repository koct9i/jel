package types_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/koct9i/jel/types"
)

func TestResolver(t *testing.T) {
	var r types.Resolver
	for _, name := range []string{"Any", "Never", "Number", "Int", "Float", "Decimal", "String", "Bool", "Null", "Unit", "Timestamp", "Duration", "Type"} {
		got, err := r.Resolve(name)
		if err != nil || got.Name() != name || string(got.Kind()) != name {
			t.Errorf("resolve %s = %v, %v", name, got, err)
		}
	}
	host := types.Nominal("infra.Host", types.StringType)
	names := map[string]types.Type{"infra.Host": host, "Alias": host}
	r, err := types.NewResolver(names)
	if err != nil {
		t.Fatal(err)
	}
	names["infra.Host"] = types.IntType
	for _, name := range []string{"infra.Host", "Alias"} {
		if got, err := r.Resolve(name); err != nil || got != host {
			t.Fatalf("%q lost declaration identity: %v, %v", name, got, err)
		}
	}
	if name, found := r.NameOf(host); !found || name != "Alias" {
		t.Fatal("did not choose a deterministic declaration reference", name, found)
	}
	if name, found := r.NameOf(types.Nominal("infra.Host", types.StringType)); found {
		t.Fatal("matched a different nominal declaration", name)
	}
	if host.Representation() != types.StringType || host.Equal(types.StringType) ||
		host.Equal(types.Nominal("infra.Host", types.StringType)) {
		t.Fatal("nominal identity must follow the declaration")
	}
	key := types.RecordOf(map[string]types.Type{"host": host, "time": types.TimestampType})
	value, err := r.Resolve("Option", types.FloatType)
	if err != nil {
		t.Fatal(err)
	}
	m, err := r.Resolve("Map", key, value)
	if err != nil {
		t.Fatal(err)
	}
	if m.Key().Field("host") != host || m.Value().Element() != types.FloatType ||
		m.String() != "Map<{host: infra.Host, time: Timestamp}, Option<Float>>" {
		t.Fatalf("unexpected Map schema %v", m)
	}
	set, err := r.Resolve("Set", key)
	if err != nil || !set.Equal(types.MapOf(key, types.UnitType)) {
		t.Fatalf("Set = %v, %v", set, err)
	}
	fn, err := r.Resolve("->", key, m)
	if err != nil || !fn.Equal(types.FunctionOf(key, m)) {
		t.Fatalf("function signature %v, %v", fn, err)
	}
}

func TestResolverRejectsInvalidTypes(t *testing.T) {
	for name, typ := range map[string]types.Type{
		"Int": types.StringType, "Map": types.IntType, "a..b": types.IntType, "": types.IntType,
		"Missing": types.UnresolvedType, "Unset": new(types.ArrayType), "Bad": types.OptionOf(types.InvalidType),
		"BadName": types.Nominal("a b", types.IntType),
	} {
		if _, err := types.NewResolver(map[string]types.Type{name: typ}); err == nil {
			t.Errorf("accepted declaration %q", name)
		}
	}
	var r types.Resolver
	for _, tc := range []struct {
		name string
		args []types.Type
	}{
		{"PartialFunction", []types.Type{types.IntType, types.StringType}},
		{"Unknown", nil}, {"Array", nil}, {"Tuple", nil}, {"Map", []types.Type{types.IntType}},
		{"Int", []types.Type{types.BoolType}}, {"&", []types.Type{types.IntType}},
		{"|", []types.Type{types.InvalidType, types.UnresolvedType}}, {"Bag", []types.Type{types.InvalidType}},
		{"Function", []types.Type{types.BoolType, types.UnresolvedType}}, {"Set", []types.Type{types.AnyType}},
	} {
		if got, err := r.Resolve(tc.name, tc.args...); err == nil || got != types.InvalidType {
			t.Errorf("accepted %s%v: %v", tc.name, tc.args, got)
		}
	}
	for _, key := range []types.Type{
		types.AnyType, types.FloatType, types.ArrayOf(types.IntType),
		types.TupleOf(types.IntType, types.FloatType),
		types.RecordOf(map[string]types.Type{"id": types.AnyType}),
	} {
		if _, err := r.Resolve("Map", key, types.IntType); err == nil || !strings.Contains(err.Error(), "keyable") {
			t.Errorf("Map key %s: %v", key, err)
		}
	}
}

func TestStructuralTypes(t *testing.T) {
	a := types.TupleOf(types.IntType, types.StringType)
	args := a.Args()
	args[0] = types.BoolType
	if !a.Equal(types.TupleOf(types.IntType, types.StringType)) || a.Equal(types.TupleOf(types.StringType, types.IntType)) {
		t.Fatal("tuple order or immutability lost")
	}
	u := types.UnionOf(types.IntType, types.UnionOf(types.StringType, types.IntType))
	if !u.Equal(types.UnionOf(types.StringType, types.IntType)) || len(u.Args()) != 2 {
		t.Fatalf("union members %s", u)
	}
	x := types.IntersectionOf(types.IntType, types.NumberType)
	if !x.Equal(types.IntersectionOf(types.NumberType, types.IntType)) || x.Equal(u) {
		t.Fatalf("intersection members %s", x)
	}
	if !types.UnionOf(types.IntType, types.IntType).Equal(types.IntType) {
		t.Fatal("duplicate member retained")
	}
}

func TestAssignability(t *testing.T) {
	host := types.Nominal("Host", types.StringType)
	other := types.Nominal("Other", types.StringType)
	record := func(a types.Type) types.Type { return types.RecordOf(map[string]types.Type{"x": a}) }
	for _, tc := range []struct {
		src, dst types.Type
		ok       bool
	}{
		{types.NeverType, host, true}, {host, types.AnyType, true}, {types.AnyType, host, false},
		{types.IntType, types.NumberType, true}, {types.NumberType, types.IntType, false},
		{types.FloatType, types.NumberType, true}, {types.DecimalType, types.NumberType, true},
		{types.Nominal("ID", types.IntType), types.NumberType, false},
		{types.DecimalType, types.FloatType, false}, {types.DurationType, types.NumberType, false},
		{types.IntType, types.FloatType, false}, {types.StringType, host, false}, {host, other, false},
		{types.ArrayOf(types.NeverType), types.ArrayOf(host), true},
		{types.ArrayOf(types.AnyType), types.ArrayOf(types.IntType), false},
		{types.BagOf(types.IntType), types.BagOf(types.NumberType), true},
		{types.OptionOf(types.IntType), types.ArrayOf(types.NumberType), false},
		{types.TupleOf(types.IntType, host), types.TupleOf(types.NumberType, host), true},
		{record(types.IntType), record(types.NumberType), true}, {record(types.IntType), types.RecordOf(nil), false},
		{types.MapOf(host, types.IntType), types.MapOf(host, types.NumberType), true},
		{types.MapOf(host, types.IntType), types.MapOf(other, types.IntType), false},
		{types.FunctionOf(types.NumberType, types.IntType), types.FunctionOf(types.IntType, types.NumberType), true},
		{types.FunctionOf(types.IntType, types.NumberType), types.FunctionOf(types.NumberType, types.IntType), false},
		{types.FunctionOf(types.NumberType, types.OptionOf(types.IntType)), types.FunctionOf(types.IntType, types.OptionOf(types.NumberType)), true},
		{types.FunctionOf(types.NumberType, types.OptionOf(types.IntType)), types.FunctionOf(types.IntType, types.NumberType), false},
		{types.UnionOf(types.IntType, types.DecimalType), types.NumberType, true},
		{types.UnionOf(types.IntType, types.StringType), types.NumberType, false},
		{types.IntType, types.IntersectionOf(types.NumberType, types.IntType), true},
		{types.StringType, types.UnionOf(types.NullType, types.StringType), true},
	} {
		if got := tc.src.AssignableTo(tc.dst); got != tc.ok {
			t.Errorf("%s assignable to %s = %v, want %v", tc.src, tc.dst, got, tc.ok)
		}
	}
}

func TestAssignmentAcrossMemberSets(t *testing.T) {
	narrow := types.UnionOf(types.IntType, types.StringType)
	wide := types.UnionOf(types.NumberType, types.StringType)
	if !narrow.AssignableTo(wide) || wide.AssignableTo(narrow) {
		t.Fatal("each source alternative must match a destination alternative")
	}
	both := types.IntersectionOf(types.IntType, types.StringType)
	required := types.IntersectionOf(types.NumberType, types.StringType)
	if !both.AssignableTo(required) || required.AssignableTo(both) {
		t.Fatal("each destination requirement must match a source member")
	}
	// The nested union satisfies the whole destination across two branches.
	nested := types.IntersectionOf(narrow, types.BoolType)
	if !nested.AssignableTo(wide) || nested.AssignableTo(types.NumberType) {
		t.Fatal("lost the union inside the intersection")
	}
	// Conversely, only the entire source satisfies the first alternative.
	if !both.AssignableTo(types.UnionOf(required, types.BoolType)) {
		t.Fatal("lost the intersection inside the destination union")
	}
	if !narrow.AssignableTo(types.IntersectionOf(wide, types.AnyType)) ||
		narrow.AssignableTo(types.IntersectionOf(types.NumberType, types.AnyType)) {
		t.Fatal("each source alternative must meet every destination requirement")
	}
}

func TestHostValidation(t *testing.T) {
	if _, err := json.Marshal(types.IntType); err == nil {
		t.Fatal("a runtime type must not silently become an empty Record")
	}
	for _, tc := range []struct {
		typ       types.Type
		good, bad any
	}{
		{types.IntType, int64(42), 42},
		{types.TimestampType, time.Unix(0, 0), int64(0)},
		{types.DurationType, time.Minute, int64(60)},
		{types.NumberType, float64(1.5), "1.5"},
		{types.DecimalType, json.Number("1234567890.000001"), json.Number("01")},
		{types.UnitType, struct{}{}, nil},
		{types.TypeType, types.MapOf(types.IntType, types.AnyType), types.ArrayOf(types.InvalidType)},
		{types.Nominal("Host", types.StringType), "localhost", nil},
		{types.UnionOf(types.StringType, types.NullType), nil, int64(0)},
		{types.IntersectionOf(types.NumberType, types.IntType), int64(1), float64(1)},
	} {
		if err := tc.typ.Validate(tc.good); err != nil {
			t.Errorf("%s: %v", tc.typ, err)
		}
		if err := tc.typ.Validate(tc.bad); err == nil {
			t.Errorf("%s accepted %#v", tc.typ, tc.bad)
		}
	}
	schema := types.RecordOf(map[string]types.Type{"a/b~": types.ArrayOf(types.IntType)})
	err := schema.Validate(types.Record{"a/b~": types.Array{int64(1), "bad"}})
	if err == nil || !strings.Contains(err.Error(), "$/a~1b~0/1") {
		t.Fatalf("nested path: %v", err)
	}
}

// Distinct constructors can have the same argument shapes. They must keep
// their exact Go type and Jel semantics through resolution and normalization.
func TestExactDescriptors(t *testing.T) {
	var r types.Resolver
	resolve := func(name string, args ...types.Type) types.Type {
		t.Helper()
		typ, err := r.Resolve(name, args...)
		if err != nil {
			t.Fatal(err)
		}
		return typ
	}
	if _, ok := resolve("Int").(*types.Int); !ok {
		t.Fatal("Int lost its concrete descriptor")
	}
	array := resolve("Array", types.IntType)
	bag := resolve("Bag", types.IntType)
	opt := resolve("Option", types.IntType)
	if _, ok := array.(*types.ArrayType); !ok {
		t.Fatal("expected an ArrayType")
	}
	if _, ok := bag.(*types.BagType); !ok {
		t.Fatal("expected a BagType")
	}
	if _, ok := opt.(*types.OptionType); !ok {
		t.Fatal("expected an OptionType")
	}
	if err := array.Validate([]any{int64(1)}); err != nil {
		t.Fatal(err)
	}
	for _, other := range []types.Type{bag, opt} {
		if array.Equal(other) || other.Equal(array) || array.AssignableTo(other) || other.AssignableTo(array) {
			t.Errorf("Array and %v are interchangeable", other)
		}
		if err := other.Validate([]any{int64(1)}); err == nil {
			t.Errorf("%v accepted an Array", other)
		}
	}
	f := resolve("->", types.IntType, types.StringType)
	fn, ok := f.(*types.FunctionType)
	if !ok || fn.Argument() != types.IntType || fn.Result() != types.StringType {
		t.Fatalf("bad signature %v", f)
	}
	for _, other := range []types.Type{resolve("Function", types.IntType, resolve("Option", types.StringType)), resolve("Map", types.IntType, types.StringType)} {
		if f.Equal(other) || f.AssignableTo(other) || other.AssignableTo(f) {
			t.Fatalf("function confused with %T", other)
		}
	}
	if got := resolve("|", array, types.ArrayOf(types.IntType)); got != array {
		t.Fatalf("singleton lost identity: %T", got)
	}
	for _, typ := range []types.Type{array, bag, opt, f, types.Nominal("ID", types.IntType), types.RecordOf(nil), types.TupleOf(array), types.UnionOf(array, opt)} {
		if typ.Name() != typ.String() || typ.Name() == "" {
			t.Errorf("inconsistent display for %T", typ)
		}
		if err := types.TypeType.Validate(typ); err != nil {
			t.Error(err)
		}
		if _, err := json.Marshal(typ); err == nil {
			t.Errorf("unexpected JSON encoding for %T", typ)
		}
	}
}

func TestNilDescriptorsPanic(t *testing.T) {
	var r types.Resolver
	for _, tc := range []struct {
		name string
		call func(types.Type)
	}{
		{"Valid", func(x types.Type) { x.Valid() }},
		{"Check", func(x types.Type) { x.Check() }},
		{"Equal", func(x types.Type) { types.IntType.Equal(x) }},
		{"AssignableTo", func(x types.Type) { types.NeverType.AssignableTo(x) }},
		{"Array", func(x types.Type) { types.ArrayOf(x) }},
		{"Map", func(x types.Type) { types.MapOf(types.IntType, x) }},
		{"Record", func(x types.Type) { types.RecordOf(map[string]types.Type{"x": x}) }},
		{"Tuple", func(x types.Type) { types.TupleOf(x) }},
		{"Union", func(x types.Type) { types.UnionOf(x) }},
		{"Intersection", func(x types.Type) { types.IntersectionOf(x) }},
		{"Function", func(x types.Type) { types.FunctionOf(x, types.IntType) }},
		{"Nominal", func(x types.Type) { types.Nominal("ID", x) }},
		{"NewResolver", func(x types.Type) { types.NewResolver(map[string]types.Type{"X": x}) }},
		{"Resolve", func(x types.Type) { r.Resolve("Option", x) }},
	} {
		for label, x := range map[string]types.Type{"nil": nil, "typedNil": (*types.ArrayType)(nil)} {
			t.Run(tc.name+"/"+label, func(t *testing.T) {
				defer func() {
					if recover() == nil {
						t.Fatal("expected a panic for a nil Type")
					}
				}()
				tc.call(x)
			})
		}
	}
}

func TestDescriptorValidity(t *testing.T) {
	for _, valid := range []types.Type{
		types.AnyType, types.NeverType, types.NullType, types.UnitType,
		types.TypeType, types.ArrayOf(types.NeverType), types.RecordOf(nil),
		types.MapOf(types.StringType, types.OptionOf(types.IntType)),
		types.UnionOf(types.IntType, types.StringType),
	} {
		if !valid.Valid() || valid.Check() != nil {
			t.Errorf("expected valid type %v", valid)
		}
	}
	if types.UnresolvedType.Kind() != types.KindUnresolved || types.InvalidType.Kind() != types.KindInvalid ||
		types.UnresolvedType.Equal(types.InvalidType) {
		t.Fatal("pending and invalid states must be distinguishable")
	}
	for _, bad := range []types.Type{
		types.UnresolvedType, types.InvalidType, new(types.ArrayType),
		types.ArrayOf(types.UnresolvedType), types.FunctionOf(types.InvalidType, types.IntType),
		types.RecordOf(map[string]types.Type{"id": types.UnresolvedType}),
		types.MapOf(types.FloatType, types.StringType), types.Nominal("", types.IntType),
		types.UnionOf(types.AnyType, types.InvalidType),
		types.IntersectionOf(types.UnresolvedType, types.NeverType),
	} {
		if bad.Valid() || bad.Check() == nil {
			t.Errorf("accepted invalid descriptor %T", bad)
		}
		if bad.AssignableTo(bad) || bad.AssignableTo(types.AnyType) || types.NeverType.AssignableTo(bad) {
			t.Errorf("assignment accepted invalid descriptor %T", bad)
		}
		if bad.Validate(nil) == nil || types.TypeType.Validate(bad) == nil {
			t.Errorf("accepted %T at the host boundary", bad)
		}
		if _, err := types.NewResolver(map[string]types.Type{"Alias": bad}); err == nil {
			t.Errorf("accepted alias for %T", bad)
		}
	}
	schema := types.ArrayOf(types.RecordOf(map[string]types.Type{"x": types.UnresolvedType}))
	if err := schema.Check(); err == nil || !strings.Contains(err.Error(), `Array argument 1: field "x": unresolved type`) {
		t.Fatalf("missing invalid component path: %v", err)
	}
}

func TestMissingTypeProperties(t *testing.T) {
	record := types.RecordOf(map[string]types.Type{"present": types.NullType, "pending": types.UnresolvedType})
	if record.Field("present") != types.NullType || record.Field("pending") != types.UnresolvedType {
		t.Fatal("lost the distinction between null and pending")
	}
	for _, prop := range []types.Type{
		record.Field("missing"), types.StringType.Field("x"),
		types.NullType.Element(), types.IntType.Key(), types.IntType.Value(),
		types.BoolType.Representation(),
		new(types.ArrayType).Element(), new(types.MapType).Value(),
		new(types.FunctionType).Result(), new(types.NominalType).Representation(),
		new(types.PartialType).Target(),
	} {
		if prop != types.InvalidType || prop.Valid() {
			t.Fatalf("expected explicit invalid type, got %v", prop)
		}
	}
	if slots := new(types.PartialType).Slots(); len(slots) != 0 {
		t.Fatalf("expected no partial slots, got %v", slots)
	}
	var r types.Resolver
	for _, placeholder := range []types.Type{types.UnresolvedType, types.InvalidType} {
		if placeholder.Keyable() {
			t.Errorf("%s is keyable", placeholder)
		}
		if _, err := r.Resolve(placeholder.Name()); err == nil {
			t.Errorf("placeholder %v is a Jel primitive", placeholder)
		}
		if _, err := r.Resolve("Array", placeholder); err == nil {
			t.Errorf("accepted Array<%v>", placeholder)
		}
	}
}

func TestOpaqueOperatorIdentity(t *testing.T) {
	raw := types.OperatorOf("application.operator")
	named := types.OperatorNamed("application.operator", "ReadableName")
	other := types.OperatorNamed("different.operator", "ReadableName")
	if err := named.Check(); err != nil {
		t.Fatal(err)
	}
	if raw.Name() != "application.operator" || named.String() != "Operator<ReadableName>" || !raw.Equal(named) || !named.Equal(raw) || !named.AssignableTo(raw) || named.Equal(other) {
		t.Fatal(raw, named, other)
	}
	if types.OperatorNamed("", "MissingIdentity").Valid() {
		t.Fatal("accepted an empty operator identity")
	}
}

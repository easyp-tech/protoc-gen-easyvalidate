package validateruntime

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func TestZeroAllocHotPathState(t *testing.T) {
	cfg := DefaultFailFastConfig()
	allocs := testing.AllocsPerRun(200, func() {
		st := NewState(cfg)
		st.PushField(FieldPathElement{FieldNumber: 1, FieldName: "user"})
		st.PushField(FieldPathElement{FieldNumber: 2, FieldName: "email"})
		if !IsEmail("alice@example.com") {
			st.AddViolation("string.email", "string.email", "VAL_STRING_EMAIL", "invalid email", false, false)
		}
		st.PopField()
		st.PopField()
		if st.Err() != nil {
			t.Fatal("unexpected error")
		}
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op on valid hot path, got %v", allocs)
	}
}

func TestFormatValidatorsIdentity(t *testing.T) {
	assertBoolCases(t, "IsEmail", IsEmail, []boolCase{
		{"alice+1@example.com", true},
		{".@example.com", true},
		{"a@0.1.2", true},
		{"", false},
		{"bad@", false},
		{"a@b.", false},
		{"a@.b", false},
		{"a@b@c", false},
		{"a@-b.com", false},
		{"a@b-.com", false},
		{"a@b..c", false},
		{"a b@c.com", false},
	})
	assertBoolCases(t, "IsUUID", IsUUID, []boolCase{
		{"550e8400-e29b-41d4-a716-446655440000", true},
		{"550e8400e29b41d4a716446655440000", false},
		{"550e8400x29b-41d4-a716-446655440000", false},
		{"550e8400-e29b-41d4-a716-44665544000g", false},
	})
	assertBoolCases(t, "IsTUUID", IsTUUID, []boolCase{
		{"550e8400e29b41d4a716446655440000", true},
		{"550e8400-e29b-41d4-a716-446655440000", false},
		{"550e8400e29b41d4a71644665544000g", false},
	})
	assertBoolCases(t, "IsULID", IsULID, []boolCase{
		{"01ARZ3NDEKTSV4RRFFQ69G5FAV", true},
		{"01arz3ndektsv4rrffq69g5fav", true},
		{"short", false},
		{"81ARZ3NDEKTSV4RRFFQ69G5FAV", false},
		{"01ARZ3NDEKTSV4RRFFQ69G5FAI", false},
		{"01ARZ3NDEKTSV4RRFFQ69G5FA!", false},
	})
	if !IsUUIDBytes(make([]byte, 16)) || IsUUIDBytes(make([]byte, 15)) {
		t.Fatal("IsUUIDBytes failed")
	}
}

func TestFormatValidatorsNetwork(t *testing.T) {
	assertBoolCases(t, "IsHostname", IsHostname, []boolCase{
		{"api.easyp.tech", true},
		{"api.easyp.tech.", true},
		{"", false},
		{".", false},
		{"..", false},
		{".example.com", false},
		{"-bad.com", false},
		{"bad-.com", false},
		{"a..b.com", false},
		{"123.456", false},
		{"bad_host.com", false},
		{strings.Repeat("a", 64) + ".com", false},
	})
	assertBoolCases(t, "IsIP", IsIP, []boolCase{{"192.168.1.1", true}, {"::1", true}})
	assertBoolCases(t, "IsIPv4", IsIPv4, []boolCase{{"192.168.1.1", true}, {"::1", false}})
	assertBoolCases(t, "IsIPv6", IsIPv6, []boolCase{
		{"2001:db8::1", true}, {"::1%eth0", true}, {"", false}, {"::1%", false}, {"::1%\x00", false},
	})
	assertBoolCases(t, "IsAddress", IsAddress, []boolCase{
		{"1.2.3.4", true}, {"easyp.tech", true}, {"bad host", false},
	})
	if !IsIPVersion("1.2.3.4", 0) || !IsIPVersion("1.2.3.4", 4) || !IsIPVersion("::1", 6) ||
		IsIPVersion("1.2.3.4", 6) || IsIPVersion("1.2.3.4", 9) {
		t.Fatal("IsIPVersion failed")
	}
	if !IsIPBytes(make([]byte, 4)) || !IsIPBytes(make([]byte, 16)) || IsIPBytes(make([]byte, 3)) ||
		!IsIPv4Bytes(make([]byte, 4)) || !IsIPv6Bytes(make([]byte, 16)) {
		t.Fatal("IsIPBytes failed")
	}
	if !IsIPPrefix("10.0.0.0/8") || !IsIPv4Prefix("10.0.0.0/8") || !IsIPv6Prefix("2001:db8::/32") ||
		IsIPPrefix("10.0.0.1/8") || IsIPPrefix("10.0.0.0%z/8") || IsIPPrefix("bad") ||
		!IsIPWithPrefixLen("10.0.0.1/8") || !IsIPv4WithPrefixLen("10.0.0.1/8") || !IsIPv6WithPrefixLen("2001:db8::1/32") ||
		IsIPPrefixCheck("10.0.0.0/8", 6, true) || IsIPPrefixCheck("2001:db8::/32", 4, true) || IsIPPrefixCheck("10.0.0.0/8", 5, true) {
		t.Fatal("IsIPPrefix failed")
	}
}

func TestFormatValidatorsHostAndURI(t *testing.T) {
	assertBoolCases(t, "IsHostAndPort(req)", func(str string) bool { return IsHostAndPort(str, true) }, []boolCase{
		{"example.com:443", true},
		{"127.0.0.1:0", true},
		{"[2001:db8::1]:8080", true},
		{"example.com", false},
		{"example.com:080", false},
		{"example.com:99999", false},
		{"example.com:abc", false},
		{"[bad]:80", false},
		{"bad host:80", false},
	})
	assertBoolCases(t, "IsHostAndPort(opt)", func(str string) bool { return IsHostAndPort(str, false) }, []boolCase{
		{"[::1%eth0]", true},
		{"[::0%00]]", true},
		{"example.com", true},
		{"", false},
		{"[::1", false},
		{"[::1]x", false},
	})
	assertBoolCases(t, "IsURI", IsURI, []boolCase{
		{"https://user:pass@easyp.tech:443/docs/%20a?q=1#top", true},
		{"https://[::1%25eth0%C3%A9]:80/p", true},
		{"https://[v1.fe80::a+en1]/p", true},
		{"urn:isbn:0451450523", true},
		{"", false},
		{"1http://a", false},
		{"/relative/path", false},
		{"https://[::1%eth0]", false},
		{"https://[::1%25]", false},
		{"https://[::1%25%c3x%96]", false},
		{"https://foo%c3x%96", false},
		{"https://foo:abc/p", false},
		{"https://user%zz@host/p", false},
		{"https://host/bad%zz", false},
		{"https://host/?bad%zz", false},
		{"https://host/#bad%zz", false},
		{"https://[v1.bad space]/p", false},
		{"https://[v.]", false},
	})
	assertBoolCases(t, "IsURIRef", IsURIRef, []boolCase{
		{"", true},
		{"/relative/path", true},
		{"https://easyp.tech", true},
		{"a/b:c", true},
		{":", false},
		{"1a:b", false},
	})
}

func TestFormatValidatorsProtoHTTPAndMisc(t *testing.T) {
	assertBoolCases(t, "IsProtobufFQN", IsProtobufFQN, []boolCase{
		{"orders.v1.Order", true},
		{"", false},
		{".orders.v1.Order", false},
		{"orders..Order", false},
		{"1bad", false},
		{"a.b!", false},
	})
	assertBoolCases(t, "IsProtobufDotFQN", IsProtobufDotFQN, []boolCase{
		{".orders.v1.Order", true}, {"orders.v1.Order", false},
	})
	assertBoolCases(t, "IsHTTPHeaderName(strict)", func(str string) bool { return IsHTTPHeaderName(str, true) }, []boolCase{
		{"X-Request-Id", true}, {":path", true}, {"", false}, {":", false}, {"Bad Header", false},
	})
	assertBoolCases(t, "IsHTTPHeaderName(loose)", func(str string) bool { return IsHTTPHeaderName(str, false) }, []boolCase{
		{"Loose Header", true}, {"bad\r\n", false},
	})
	assertBoolCases(t, "IsHTTPHeaderValue(strict)", func(str string) bool { return IsHTTPHeaderValue(str, true) }, []boolCase{
		{"hello\tworld", true}, {"bad\r\nheader", false}, {"bad\x7f", false},
	})
	assertBoolCases(t, "IsHTTPHeaderValue(loose)", func(str string) bool { return IsHTTPHeaderValue(str, false) }, []boolCase{
		{"loose\x7f", true}, {"bad\n", false},
	})
	if !IsFinite32(1.5) || IsFinite32(float32(math.NaN())) || IsFinite32(float32(math.Inf(1))) ||
		!IsFinite64(1.5) || IsFinite64(math.NaN()) || IsFinite64(math.Inf(-1)) {
		t.Fatal("IsFinite failed")
	}
	if !IsInfFloat64(math.Inf(1), 0) || !IsInfFloat64(math.Inf(1), 1) || IsInfFloat64(math.Inf(1), -1) ||
		!IsInfFloat64(math.Inf(-1), -1) || IsInfFloat64(1.0, 0) {
		t.Fatal("IsInfFloat64 failed")
	}
	if !IsValidUTF8([]byte("ok")) || IsValidUTF8([]byte{0xff}) || UTF8Len("привет") != 6 {
		t.Fatal("UTF8 helpers failed")
	}
}

func TestUniqueFieldMaskAndCELFormat(t *testing.T) {
	if !UniqueComparable([]int32{1, 2, 3}) || UniqueComparable([]int32{1, 2, 1}) || !UniqueComparable([]int32{1}) {
		t.Fatal("UniqueComparable small failed")
	}
	big := make([]int32, 32)
	for i := range big {
		big[i] = int32(i)
	}
	if !UniqueComparable(big) {
		t.Fatal("UniqueComparable large unique failed")
	}
	big[31] = 0
	if UniqueComparable(big) {
		t.Fatal("UniqueComparable large dup failed")
	}
	if !UniqueBytes([][]byte{[]byte("a"), []byte("b")}) || UniqueBytes([][]byte{[]byte("a"), []byte("a")}) || !UniqueBytes([][]byte{[]byte("a")}) {
		t.Fatal("UniqueBytes small failed")
	}
	bigB := make([][]byte, 20)
	for i := range bigB {
		bigB[i] = []byte{byte(i)}
	}
	if !UniqueBytes(bigB) {
		t.Fatal("UniqueBytes large unique failed")
	}
	bigB[19] = []byte{0}
	if UniqueBytes(bigB) {
		t.Fatal("UniqueBytes large dup failed")
	}
	if !FieldMaskEqual([]string{"a", "b"}, []string{"a", "b"}) || FieldMaskEqual([]string{"a"}, []string{"a", "b"}) || FieldMaskEqual([]string{"a"}, []string{"b"}) {
		t.Fatal("FieldMaskEqual failed")
	}
	if !FieldMaskMatchesAny("a.b", []string{"a"}) || !FieldMaskMatchesAny("a", []string{"a"}) || FieldMaskMatchesAny("ab", []string{"a"}) {
		t.Fatal("FieldMaskMatchesAny failed")
	}
	got := CELFormat("hi %s %d %d %d %d %f %x %X %% %z %s", "ed", int64(1), uint64(2), int32(3), uint32(4), 1.5, 10, 10, "extra")
	if !strings.Contains(got, "hi ed 1 2 3 4 1.500000 a A % extra %s") {
		t.Fatalf("CELFormat unexpected: %q", got)
	}
}

func TestStateOptionsAndOverflow(t *testing.T) {
	fixedNow := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	cfg := BuildConfig(
		WithFailFast(false),
		WithProtoFieldMask(&fieldmaskpb.FieldMask{Paths: []string{"a.b"}}),
		WithSkippedFields("a.skip"),
		WithContexts("create"),
		WithShadowRules(true),
		WithNow(fixedNow),
	)
	if cfg.FailFast || !cfg.IncludeShadow || !cfg.HasNow || !cfg.Now.Equal(fixedNow) {
		t.Fatalf("unexpected BuildConfig: %+v", cfg)
	}
	st := NewState(cfg)
	if !st.Now().Equal(fixedNow) {
		t.Fatal("Now mismatch")
	}
	stNow := NewState(DefaultAllConfig())
	if stNow.Now().IsZero() {
		t.Fatal("lazy Now() returned zero")
	}

	// Push >8 path elements and >4 skip scopes to cover overflow slices.
	for i := range 10 {
		st.PushField(FieldPathElement{FieldNumber: int32(i + 1), FieldName: "f"})
	}
	for range 6 {
		st.PushSkips([]string{"hidden"})
	}
	if !st.ShouldSkipField("hidden") {
		t.Fatal("expected overflow skip scope to match")
	}
	st.SetTopIndex(3)
	st.AddViolation("r1", "r1", "C1", "msg1", false, false)
	st.SetTopBoolKey(true)
	st.AddViolation("r2", "r2", "", "msg2", true, false)
	st.SetTopIntKey(-5)
	st.SetTopUintKey(7)
	st.SetTopStringKey("k")
	st.AddViolation("r3", "r3", "C3", "msg3", false, true)
	st.ClearTopSubscript()
	for range 6 {
		st.PopSkips()
	}
	st.PopSkips()
	for range 10 {
		st.PopField()
	}
	st.PopField()
	st.AddViolation("msg.rule", "", "C_MSG", "msg err", false, false)

	assertValidationError(t, st.Err())
}

func assertValidationError(t *testing.T, err error) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if !ve.HasCode("C1") || ve.HasCode("NOPE") || !ve.HasRuleID("r2") || ve.HasRuleID("nope") {
		t.Fatal("HasCode/HasRuleID mismatch")
	}
	if len(ve.Codes()) != 4 || len(ve.Unwrap()) != 4 || len(ve.FieldViolations()) != 4 {
		t.Fatalf("unexpected counts: codes=%d unwrap=%d fv=%d", len(ve.Codes()), len(ve.Unwrap()), len(ve.FieldViolations()))
	}
	if !strings.Contains(ve.Error(), "[C1]") || !strings.Contains(ve.Error(), "[C_MSG]") {
		t.Fatalf("unexpected Error string: %s", ve.Error())
	}
}

func TestValidationErrorFormattingAndRuntimeError(t *testing.T) {
	var nilVE *ValidationError
	if nilVE.HasCode("x") || nilVE.HasRuleID("x") || nilVE.Codes() != nil ||
		nilVE.Unwrap() != nil || nilVE.FieldViolations() != nil || nilVE.Error() != "validation error" {
		t.Fatal("nil ValidationError methods failed")
	}
	single := &ValidationError{Violations: []*Violation{{Message: "only msg"}}}
	if single.Error() != "validation error: only msg" {
		t.Fatalf("unexpected single error: %q", single.Error())
	}
	gotPath := FormatFieldPath([]FieldPathElement{
		{FieldName: "a", Subscript: SubscriptIntKey, IntKey: -2},
		{FieldName: "b", Subscript: SubscriptUintKey, UintKey: 9},
		{FieldName: "c", Subscript: SubscriptBoolKey, BoolKey: false},
		{FieldName: "d", Subscript: SubscriptIndex, Index: 1},
		{FieldName: "e", Subscript: SubscriptStringKey, StringKey: "x"},
	})
	if gotPath != `a[-2].b[9].c[false].d[1].e["x"]` {
		t.Fatalf("FormatFieldPath mismatch: %q", gotPath)
	}

	stRE := NewState(DefaultFailFastConfig())
	stRE.SetRuntimeError("invalid utf8")
	var re *RuntimeError
	if !errors.As(stRE.Err(), &re) || !strings.Contains(re.Error(), "invalid utf8") {
		t.Fatalf("expected RuntimeError, got %v", stRE.Err())
	}
}

func TestFieldMaskAndContexts(t *testing.T) {
	st := NewState(BuildConfig(
		WithFieldMask("user.email", "tags"),
		WithSkippedFields("user.internal"),
	))
	if st.ShouldSkipField("user") || !st.ShouldSkipField("other") {
		t.Fatal("root FieldMask skip mismatch")
	}
	st.PushField(FieldPathElement{FieldNumber: 1, FieldName: "user"})
	if st.ShouldSkipField("email") || !st.ShouldSkipField("name") || !st.ShouldSkipField("internal") {
		t.Fatal("nested FieldMask/SkippedFields mismatch")
	}

	known := []string{"create", "patch"}
	mask := ResolveContextMask([]string{"create"}, nil, known)
	if !ContextAllows(mask, 1<<0, 0) || ContextAllows(mask, 1<<1, 0) || ContextAllows(mask, 0, 1<<0) {
		t.Fatal("ContextAllows bitmask mismatch")
	}
	if ResolveContextMask(nil, []string{"patch"}, known) != 1<<1 || ResolveContextMask(nil, nil, known) != 0 {
		t.Fatal("ResolveContextMask default fallback mismatch")
	}
}

func TestScopedSkipsZeroAlloc(t *testing.T) {
	staticSkips := []string{"internal_note", "meta.secret"}
	allocs := testing.AllocsPerRun(200, func() {
		s2 := NewState(DefaultFailFastConfig())
		s2.PushField(FieldPathElement{FieldNumber: 7, FieldName: "shipping"})
		s2.PushSkips(staticSkips)
		if !s2.ShouldSkipField("internal_note") || s2.ShouldSkipField("city") {
			t.Fatal("relative skip mismatch")
		}
		s2.PushField(FieldPathElement{FieldNumber: 4, FieldName: "meta"})
		if !s2.ShouldSkipField("secret") {
			t.Fatal("expected nested meta.secret skip")
		}
		s2.PopField()
		s2.PopSkips()
		s2.PopField()
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op with PushSkips/PopSkips, got %v", allocs)
	}
}

type boolCase struct {
	input string
	want  bool
}

func assertBoolCases(t *testing.T, name string, fn func(string) bool, cases []boolCase) {
	t.Helper()
	for _, tc := range cases {
		if got := fn(tc.input); got != tc.want {
			t.Fatalf("%s(%q) = %v, want %v", name, tc.input, got, tc.want)
		}
	}
}

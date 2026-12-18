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

func TestFormatValidators(t *testing.T) {
	if !IsEmail("alice+1@example.com") || !IsEmail(".@example.com") || !IsEmail("a@0.1.2") || IsEmail("") || IsEmail("bad@") || IsEmail("a@b.") || IsEmail("a@b@c") || IsEmail("a@-b.com") || IsEmail("a@b-.com") || IsEmail("a@b..c") || IsEmail("a b@c.com") {
		t.Fatal("IsEmail failed")
	}
	if !IsUUID("550e8400-e29b-41d4-a716-446655440000") || IsUUID("550e8400e29b41d4a716446655440000") || IsUUID("550e8400x29b-41d4-a716-446655440000") || IsUUID("550e8400-e29b-41d4-a716-44665544000g") {
		t.Fatal("IsUUID failed")
	}
	if !IsTUUID("550e8400e29b41d4a716446655440000") || IsTUUID("550e8400-e29b-41d4-a716-446655440000") || IsTUUID("550e8400e29b41d4a71644665544000g") {
		t.Fatal("IsTUUID failed")
	}
	if !IsUUIDBytes(make([]byte, 16)) || IsUUIDBytes(make([]byte, 15)) {
		t.Fatal("IsUUIDBytes failed")
	}
	if !IsULID("01ARZ3NDEKTSV4RRFFQ69G5FAV") || !IsULID("01arz3ndektsv4rrffq69g5fav") || IsULID("short") || IsULID("81ARZ3NDEKTSV4RRFFQ69G5FAV") || IsULID("01ARZ3NDEKTSV4RRFFQ69G5FAI") || IsULID("01ARZ3NDEKTSV4RRFFQ69G5FA!") {
		t.Fatal("IsULID failed")
	}
	if !IsHostname("api.easyp.tech") || !IsHostname("api.easyp.tech.") || IsHostname("") || IsHostname(".") || IsHostname("-bad.com") || IsHostname("bad-.com") || IsHostname("a..b.com") || IsHostname("123.456") || IsHostname("bad_host.com") || IsHostname(strings.Repeat("a", 64)+".com") {
		t.Fatal("IsHostname failed")
	}
	if !IsIP("192.168.1.1") || !IsIP("::1") || !IsIPv4("192.168.1.1") || IsIPv4("::1") || !IsIPv6("2001:db8::1") || !IsIPv6("::1%eth0") || IsIPv6("") || IsIPv6("::1%") || IsIPv6("::1%\x00") {
		t.Fatal("IsIP failed")
	}
	if !IsIPVersion("1.2.3.4", 0) || !IsIPVersion("1.2.3.4", 4) || !IsIPVersion("::1", 6) || IsIPVersion("1.2.3.4", 6) || IsIPVersion("1.2.3.4", 9) {
		t.Fatal("IsIPVersion failed")
	}
	if !IsIPBytes(make([]byte, 4)) || !IsIPBytes(make([]byte, 16)) || IsIPBytes(make([]byte, 3)) || !IsIPv4Bytes(make([]byte, 4)) || !IsIPv6Bytes(make([]byte, 16)) {
		t.Fatal("IsIPBytes failed")
	}
	if !IsIPPrefix("10.0.0.0/8") || !IsIPv4Prefix("10.0.0.0/8") || !IsIPv6Prefix("2001:db8::/32") || IsIPPrefix("10.0.0.1/8") || IsIPPrefix("10.0.0.0%z/8") || IsIPPrefix("bad") || !IsIPWithPrefixLen("10.0.0.1/8") || !IsIPv4WithPrefixLen("10.0.0.1/8") || !IsIPv6WithPrefixLen("2001:db8::1/32") || IsIPPrefixCheck("10.0.0.0/8", 6, true) || IsIPPrefixCheck("2001:db8::/32", 4, true) || IsIPPrefixCheck("10.0.0.0/8", 5, true) {
		t.Fatal("IsIPPrefix failed")
	}
	if !IsAddress("1.2.3.4") || !IsAddress("easyp.tech") || IsAddress("bad host") {
		t.Fatal("IsAddress failed")
	}
	if !IsHostAndPort("example.com:443", true) || !IsHostAndPort("127.0.0.1:0", true) || !IsHostAndPort("[2001:db8::1]:8080", true) || !IsHostAndPort("[::1%eth0]", false) || !IsHostAndPort("[::0%00]]", false) || IsHostAndPort("", false) || IsHostAndPort("example.com", true) || !IsHostAndPort("example.com", false) || IsHostAndPort("example.com:080", true) || IsHostAndPort("example.com:99999", true) || IsHostAndPort("example.com:abc", true) || IsHostAndPort("[::1", false) || IsHostAndPort("[::1]x", false) || IsHostAndPort("[bad]:80", true) || IsHostAndPort("bad host:80", true) {
		t.Fatal("IsHostAndPort failed")
	}
	if !IsURI("https://user:pass@easyp.tech:443/docs/%20a?q=1#top") || !IsURI("https://[::1%25eth0%C3%A9]:80/p") || !IsURI("https://[v1.fe80::a+en1]/p") || !IsURI("urn:isbn:0451450523") || IsURI("") || IsURI("1http://a") || IsURI("/relative/path") || IsURI("https://[::1%eth0]") || IsURI("https://[::1%25]") || IsURI("https://[::1%25%c3x%96]") || IsURI("https://foo%c3x%96") || IsURI("https://foo:abc/p") || IsURI("https://user%zz@host/p") || IsURI("https://host/bad%zz") || IsURI("https://host/?bad%zz") || IsURI("https://host/#bad%zz") || IsURI("https://[v1.bad space]/p") || IsURI("https://[v.]") {
		t.Fatal("IsURI failed")
	}
	if !IsURIRef("") || !IsURIRef("/relative/path") || !IsURIRef("https://easyp.tech") || !IsURIRef("a/b:c") || IsURIRef(":") || IsURIRef("1a:b") {
		t.Fatal("IsURIRef failed")
	}
	if !IsProtobufFQN("orders.v1.Order") || IsProtobufFQN("") || IsProtobufFQN(".orders.v1.Order") || IsProtobufFQN("orders..Order") || IsProtobufFQN("1bad") || IsProtobufFQN("a.b!") || !IsProtobufDotFQN(".orders.v1.Order") || IsProtobufDotFQN("orders.v1.Order") {
		t.Fatal("IsProtobufFQN failed")
	}
	if !IsHTTPHeaderName("X-Request-Id", true) || !IsHTTPHeaderName(":path", true) || IsHTTPHeaderName("", true) || IsHTTPHeaderName(":", true) || IsHTTPHeaderName("Bad Header", true) || !IsHTTPHeaderName("Loose Header", false) || IsHTTPHeaderName("bad\r\n", false) {
		t.Fatal("IsHTTPHeaderName failed")
	}
	if !IsHTTPHeaderValue("hello\tworld", true) || IsHTTPHeaderValue("bad\r\nheader", true) || IsHTTPHeaderValue("bad\x7f", true) || !IsHTTPHeaderValue("loose\x7f", false) || IsHTTPHeaderValue("bad\n", false) {
		t.Fatal("IsHTTPHeaderValue failed")
	}
	if !IsFinite32(1.5) || IsFinite32(float32(math.NaN())) || IsFinite32(float32(math.Inf(1))) || !IsFinite64(1.5) || IsFinite64(math.NaN()) || IsFinite64(math.Inf(-1)) {
		t.Fatal("IsFinite failed")
	}
	if !IsInfFloat64(math.Inf(1), 0) || !IsInfFloat64(math.Inf(1), 1) || IsInfFloat64(math.Inf(1), -1) || !IsInfFloat64(math.Inf(-1), -1) || IsInfFloat64(1.0, 0) {
		t.Fatal("IsInfFloat64 failed")
	}
	if !IsValidUTF8([]byte("ok")) || IsValidUTF8([]byte{0xff}) || UTF8Len("привет") != 6 {
		t.Fatal("UTF8 helpers failed")
	}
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
	if got := CELFormat("hi %s %d %d %d %d %f %x %X %% %z %s", "ed", int64(1), uint64(2), int32(3), uint32(4), 1.5, 10, 10, "extra"); !strings.Contains(got, "hi ed 1 2 3 4 1.500000 a A % extra %s") {
		t.Fatalf("CELFormat unexpected: %q", got)
	}
}

func TestStateOverflowErrorsAndOptions(t *testing.T) {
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
	// Default Now() lazy load when HasNow is false.
	stNow := NewState(DefaultAllConfig())
	if stNow.Now().IsZero() {
		t.Fatal("lazy Now() returned zero")
	}

	// Push >8 path elements and >4 skip scopes to cover overflow slices.
	for i := 0; i < 10; i++ {
		st.PushField(FieldPathElement{FieldNumber: int32(i + 1), FieldName: "f"})
	}
	for i := 0; i < 6; i++ {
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
	for i := 0; i < 6; i++ {
		st.PopSkips()
	}
	st.PopSkips() // safe no-op on empty
	for i := 0; i < 10; i++ {
		st.PopField()
	}
	st.PopField() // safe no-op on empty

	// Message-level violation (empty FieldPath).
	st.AddViolation("msg.rule", "", "C_MSG", "msg err", false, false)

	err := st.Err()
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

	// Single-violation Error formatting & nil safety.
	var nilVE *ValidationError
	if nilVE.HasCode("x") || nilVE.HasRuleID("x") || nilVE.Codes() != nil || nilVE.Unwrap() != nil || nilVE.FieldViolations() != nil || nilVE.Error() != "validation error" {
		t.Fatal("nil ValidationError methods failed")
	}
	single := &ValidationError{Violations: []*Violation{{Message: "only msg"}}}
	if single.Error() != "validation error: only msg" {
		t.Fatalf("unexpected single error: %q", single.Error())
	}
	if FormatFieldPath([]FieldPathElement{
		{FieldName: "a", Subscript: SubscriptIntKey, IntKey: -2},
		{FieldName: "b", Subscript: SubscriptUintKey, UintKey: 9},
		{FieldName: "c", Subscript: SubscriptBoolKey, BoolKey: false},
		{FieldName: "d", Subscript: SubscriptIndex, Index: 1},
		{FieldName: "e", Subscript: SubscriptStringKey, StringKey: "x"},
	}) != `a[-2].b[9].c[false].d[1].e["x"]` {
		t.Fatal("FormatFieldPath mismatch")
	}

	// RuntimeError propagation.
	stRE := NewState(DefaultFailFastConfig())
	stRE.SetRuntimeError("invalid utf8")
	var re *RuntimeError
	if !errors.As(stRE.Err(), &re) || !strings.Contains(re.Error(), "invalid utf8") {
		t.Fatalf("expected RuntimeError, got %v", stRE.Err())
	}
}

func TestFieldMaskAndContextsZeroAlloc(t *testing.T) {
	st := NewState(BuildConfig(
		WithFieldMask("user.email", "tags"),
		WithSkippedFields("user.internal"),
	))
	if st.ShouldSkipField("user") {
		t.Fatal("user is ancestor of user.email and must not be skipped")
	}
	if !st.ShouldSkipField("other") {
		t.Fatal("other is not in FieldMask and must be skipped")
	}
	st.PushField(FieldPathElement{FieldNumber: 1, FieldName: "user"})
	if st.ShouldSkipField("email") {
		t.Fatal("user.email must not be skipped")
	}
	if !st.ShouldSkipField("name") {
		t.Fatal("user.name must be skipped")
	}
	if !st.ShouldSkipField("internal") {
		t.Fatal("user.internal must be skipped")
	}

	known := []string{"create", "patch"}
	mask := ResolveContextMask([]string{"create"}, nil, known)
	if !ContextAllows(mask, 1<<0, 0) || ContextAllows(mask, 1<<1, 0) || ContextAllows(mask, 0, 1<<0) {
		t.Fatal("ContextAllows bitmask mismatch")
	}
	if ResolveContextMask(nil, []string{"patch"}, known) != 1<<1 || ResolveContextMask(nil, nil, known) != 0 {
		t.Fatal("ResolveContextMask default fallback mismatch")
	}

	staticSkips := []string{"internal_note", "meta.secret"}
	allocs := testing.AllocsPerRun(200, func() {
		s2 := NewState(DefaultFailFastConfig())
		s2.PushField(FieldPathElement{FieldNumber: 7, FieldName: "shipping"})
		s2.PushSkips(staticSkips)
		if !s2.ShouldSkipField("internal_note") {
			t.Fatal("expected relative internal_note skip")
		}
		if s2.ShouldSkipField("city") {
			t.Fatal("city must not be skipped")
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

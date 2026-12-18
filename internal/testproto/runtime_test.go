package testproto_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	allrulesv1 "github.com/easyp-tech/protoc-gen-easyvalidate/internal/testproto/allrules/v1"
	opaquev1 "github.com/easyp-tech/protoc-gen-easyvalidate/internal/testproto/opaque/v1"
	pgvlegacyv1 "github.com/easyp-tech/protoc-gen-easyvalidate/internal/testproto/pgvlegacy/v1"
	proto2compatv1 "github.com/easyp-tech/protoc-gen-easyvalidate/internal/testproto/proto2compat/v1"
	"github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime"
)

func validOrder() *allrulesv1.CreateOrderRequest {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	return &allrulesv1.CreateOrderRequest{
		Id:          "550e8400-e29b-41d4-a716-446655440000",
		Email:       "alice@easyp.tech",
		AmountCents: 1500,
		Status:      allrulesv1.OrderStatus_ORDER_STATUS_PAID,
		Tags:        []string{"vip-user", "fast-track"},
		Quantities:  map[string]int32{"sku1": 2},
		Shipping: &allrulesv1.Address{
			City:       "Tbilisi",
			PostalCode: "01001",
			// InternalNote intentionally empty -> skipped via static skipped_fields!
		},
		PromoCode:  "not-vip", // shadow rule: ignored unless WithShadowRules(true)
		Payment:    &allrulesv1.CreateOrderRequest_CardToken{CardToken: "tok_12345678"},
		CreatedAt:  timestamppb.New(t0),
		DeliverBy:  timestamppb.New(t0.Add(time.Hour)),
		Ttl:        durationpb.New(5 * time.Minute),
		Nickname:   wrapperspb.String("alice"),
		Payload:    &anypb.Any{TypeUrl: "type.googleapis.com/google.protobuf.Empty"},
		UpdateMask: nil,
		Weights:    []float64{1.5, 2.25},
	}
}

func TestAllRulesValidAndZeroAlloc(t *testing.T) {
	req := validOrder()
	if err := req.ValidateWithOptions(validateruntime.WithContexts("create")); err != nil {
		t.Fatalf("expected valid order in create context, got: %v", err)
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("expected valid order on Validate(), got: %v", err)
	}
	if err := req.ValidateAll(); err != nil {
		t.Fatalf("expected valid order on ValidateAll(), got: %v", err)
	}

	// Verify 0 heap allocations on valid hot path (without skipped_fields path).
	simple := &allrulesv1.CreateOrderRequest{
		AmountCents: 100,
		Status:      allrulesv1.OrderStatus_ORDER_STATUS_DRAFT,
		Tags:        []string{"ab"},
		Payment:     &allrulesv1.CreateOrderRequest_CardToken{CardToken: "tok_12345678"},
		Weights:     []float64{1.0, 2.0, 3.0},
	}
	allocs := testing.AllocsPerRun(200, func() {
		if err := simple.Validate(); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op on valid message, got %v", allocs)
	}
}

func TestContextsFieldMaskShadowAndUniqueCodes(t *testing.T) {
	// 1. Context "create" enforces email (required), skips id (which is only in "patch").
	req := validOrder()
	req.Id = "not-a-uuid"
	req.Email = "bad-email"
	err := req.ValidateWithOptions(validateruntime.WithContexts("create"), validateruntime.WithFailFast(false))
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if !ve.HasCode(allrulesv1.CodeOrdCustomerEmailInvalid) {
		t.Fatalf("expected code %s, got %v", allrulesv1.CodeOrdCustomerEmailInvalid, ve.Codes())
	}
	if !ve.HasRuleID("string.email") {
		t.Fatalf("expected protovalidate RuleID string.email, got %+v", ve.Violations)
	}
	if ve.HasCode(allrulesv1.CodeOrdOrderIdInvalid) {
		t.Fatalf("id should not be checked in create context, got %v", ve.Codes())
	}

	// 2. Context "patch" enforces id (UUID), skips email.
	err = req.ValidateWithOptions(validateruntime.WithContexts("patch"), validateruntime.WithFailFast(false))
	if !errors.As(err, &ve) || !ve.HasCode(allrulesv1.CodeOrdOrderIdInvalid) || ve.HasCode(allrulesv1.CodeOrdCustomerEmailInvalid) {
		t.Fatalf("unexpected patch context errors: %v", err)
	}

	// 3. Shadow rule activates ONLY when WithShadowRules(true).
	okOrder := validOrder()
	if err := okOrder.ValidateWithOptions(validateruntime.WithShadowRules(false)); err != nil {
		t.Fatalf("shadow rule must not fire when disabled: %v", err)
	}
	err = okOrder.ValidateWithOptions(validateruntime.WithShadowRules(true))
	if !errors.As(err, &ve) || !ve.HasCode(allrulesv1.CodeOrdPromoShadowPrefix) {
		t.Fatalf("expected shadow violation %s, got %v", allrulesv1.CodeOrdPromoShadowPrefix, err)
	}

	// 4. Declarative FieldMaskField on message: only validates masked fields!
	partial := &allrulesv1.CreateOrderRequest{
		AmountCents: -5, // invalid, but NOT in update_mask
		Status:      allrulesv1.OrderStatus_ORDER_STATUS_PAID,
		UpdateMask:  &fieldmaskpb.FieldMask{Paths: []string{"status"}},
		Payment:     &allrulesv1.CreateOrderRequest_CardToken{CardToken: "tok_12345678"},
	}
	if err := partial.Validate(); err != nil {
		t.Fatalf("expected partial masked order to pass, got %v", err)
	}

	// 5. Nested rule & CEL message rule & NaN check.
	bad := validOrder()
	bad.Shipping.PostalCode = "ABC"
	bad.DeliverBy = bad.CreatedAt
	bad.Weights = []float64{math.NaN()}
	err = bad.ValidateAll()
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if !ve.HasCode(allrulesv1.CodeOrdPostalCodeFormat) {
		t.Fatalf("expected nested rule code %s, got %v", allrulesv1.CodeOrdPostalCodeFormat, ve.Codes())
	}
	if !ve.HasCode(allrulesv1.CodeOrdTimeWindowInvalid) {
		t.Fatalf("expected CEL code %s, got %v", allrulesv1.CodeOrdTimeWindowInvalid, ve.Codes())
	}
	if !ve.HasRuleID("double.finite") {
		t.Fatalf("expected double.finite violation, got %+v", ve.Violations)
	}
}

func TestMutualRecursionAndEmitEmpty(t *testing.T) {
	a := &allrulesv1.NodeA{
		Name: "root",
		Next: &allrulesv1.NodeB{
			Back: &allrulesv1.NodeA{Name: ""},
		},
	}
	err := a.Validate()
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) || len(ve.Violations) != 1 || ve.Violations[0].FieldPathString() != "next.back.name" {
		t.Fatalf("expected violation at next.back.name, got %v", err)
	}

	var p allrulesv1.Ping
	if err := p.Validate(); err != nil {
		t.Fatalf("Ping.Validate() = %v, want nil", err)
	}
}

func TestOpaqueAPIGeneratedCode(t *testing.T) {
	u := opaquev1.OpaqueUser_builder{
		Email:  proto.String("dev@easyp.tech"),
		Age:    proto.Int32(30),
		Handle: proto.String("@edgar"),
	}.Build()
	if err := u.Validate(); err != nil {
		t.Fatalf("expected valid OpaqueUser, got %v", err)
	}

	allocs := testing.AllocsPerRun(200, func() {
		if err := u.Validate(); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op on valid OpaqueUser, got %v", allocs)
	}

	bad := opaquev1.OpaqueUser_builder{
		Email:  proto.String("bad"),
		Age:    proto.Int32(10),
		Handle: proto.String("@x"),
	}.Build()
	err := bad.ValidateAll()
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if !ve.HasCode(opaquev1.CodeOpaqueEmailInvalid) || !ve.HasCode(opaquev1.CodeOpaqueContactRule) || !ve.HasRuleID("int32.gte_lte") {
		t.Fatalf("unexpected opaque violations: %v", err)
	}
}

func TestProto2Compat(t *testing.T) {
	okMsg := &proto2compatv1.LegacyProto2{
		Email: proto.String("p2@easyp.tech"),
	}
	if err := okMsg.Validate(); err != nil {
		t.Fatalf("expected valid proto2 msg with unset optional fields, got %v", err)
	}
	badMsg := &proto2compatv1.LegacyProto2{
		Name:  proto.String("x"),
		Count: proto.Int32(0),
	}
	err := badMsg.ValidateAll()
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) || len(ve.Violations) != 3 {
		t.Fatalf("expected 3 proto2 violations, got %v", err)
	}
}

func TestLegacyPGVCompatMode(t *testing.T) {
	okUser := &pgvlegacyv1.LegacyUser{
		Email:    "legacy@easyp.tech",
		Nickname: "", // ignore_empty = true -> allowed!
		Age:      25,
		Role:     pgvlegacyv1.LegacyRole_LEGACY_ROLE_USER,
		Sub:      &pgvlegacyv1.LegacySub{Code: "ABC"},
		Skipped:  &pgvlegacyv1.LegacySub{Code: ""}, // message.skip = true -> skipped!
		Auth:     &pgvlegacyv1.LegacyUser_ApiKey{ApiKey: "ak_secret"},
	}
	if err := okUser.Validate(); err != nil {
		t.Fatalf("expected valid PGV legacy user, got %v", err)
	}

	badUser := &pgvlegacyv1.LegacyUser{
		Email:    "bad",
		Nickname: "ab", // non-empty -> violates min_len=4
		Age:      12,
		Role:     pgvlegacyv1.LegacyRole(99),
		Sub:      nil, // message.required = true
	}
	err := badUser.ValidateAll()
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if !ve.HasCode(pgvlegacyv1.CodePgvUserEmailInvalid) || !ve.HasCode("VAL_ONEOF_REQUIRED") || !ve.HasRuleID("enum.defined_only") || !ve.HasRuleID("required") {
		t.Fatalf("unexpected PGV legacy violations: %v", err)
	}

	disabled := &pgvlegacyv1.DisabledMsg{Email: "not-an-email"}
	if err := disabled.Validate(); err != nil {
		t.Fatalf("DisabledMsg must skip validation, got %v", err)
	}
}

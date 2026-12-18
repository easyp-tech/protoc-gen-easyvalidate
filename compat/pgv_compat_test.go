package compat_test

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	pgvcompatv1 "github.com/easyp-tech/protoc-gen-easyvalidate/compat/gen/pgvcompat/v1"
	"github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime"
)

func TestPGVCompatSemantics(t *testing.T) {
	t.Parallel()
	emptyAlias := ""
	valid := &pgvcompatv1.LegacyAccount{
		Email:       "owner@easyp.tech",
		Alias:       &emptyAlias, // PGV ignore_empty=true skips explicit empty string on proto3 optional!
		Seats:       5,
		Kind:        pgvcompatv1.AccountKind_ACCOUNT_KIND_BUSINESS,
		Spec:        &pgvcompatv1.NestedSpec{Sku: "SKU-1"},
		IgnoredSpec: &pgvcompatv1.NestedSpec{Sku: ""}, // message.skip=true
		Credential:  &pgvcompatv1.LegacyAccount_Token{Token: "secret-token-123"},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid PGV account, got %v", err)
	}

	// Non-empty alias < 4 chars must fail min_len.
	shortAlias := "ab"
	invalid := &pgvcompatv1.LegacyAccount{
		Email: "not-an-email",
		Alias: &shortAlias,
		Seats: 0,
		Kind:  pgvcompatv1.AccountKind(42),
		Spec:  nil, // message.required=true
	}
	err := invalid.ValidateAll()
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	for _, wantCode := range []string{
		pgvcompatv1.CodePgvAcctEmailBad, // orthogonal (val.v1.field).code on PGV field!
		"VAL_STRING_MIN_LEN",
		"VAL_INT32_GTE_LTE",
		"VAL_ENUM_DEFINED_ONLY",
		"VAL_REQUIRED",
		"VAL_ONEOF_REQUIRED",
	} {
		if !ve.HasCode(wantCode) {
			t.Fatalf("expected PGV violation code %q, got %v", wantCode, ve.Codes())
		}
	}

	// Disabled message must always return nil.
	dis := &pgvcompatv1.LegacyDisabled{Email: "bad"}
	if err := dis.Validate(); err != nil {
		t.Fatalf("expected LegacyDisabled to skip validation, got %v", err)
	}
	_ = proto.String
}

package basicgo_test

import (
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	ordersv1 "github.com/easyp-tech/protoc-gen-easyvalidate/examples/basic_go/gen/orders/v1"
	"github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime"
)

func TestBasicGoExample(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	// 1. Create context: id is NOT required, customer_email IS required, shipping.internal_notes is skipped.
	createReq := &ordersv1.CreateOrderRequest{
		CustomerEmail: "buyer@easyp.tech",
		TotalCents:    4200,
		Status:        ordersv1.OrderStatus_ORDER_STATUS_PENDING,
		Shipping:      &ordersv1.ShippingAddress{City: "Tbilisi"},
		CreatedAt:     timestamppb.New(now),
		DeliverBy:     timestamppb.New(now.Add(2 * time.Hour)),
	}
	if err := createReq.ValidateWithOptions(validateruntime.WithContexts("create")); err != nil {
		t.Fatalf("create request should be valid: %v", err)
	}

	// 2. Patch request with FieldMask: validates ONLY fields in update_mask!
	patchReq := &ordersv1.CreateOrderRequest{
		Id:         "550e8400-e29b-41d4-a716-446655440000",
		TotalCents: 9900,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"id", "total_cents"}},
	}
	if err := patchReq.ValidateWithOptions(validateruntime.WithContexts("patch")); err != nil {
		t.Fatalf("patch request with FieldMask should be valid: %v", err)
	}

	// 3. Invalid request surfaces exported unique error codes & protovalidate-compatible RuleIDs.
	bad := &ordersv1.CreateOrderRequest{
		CustomerEmail: "bad",
		TotalCents:    0,
		CreatedAt:     timestamppb.New(now),
		DeliverBy:     timestamppb.New(now.Add(-time.Minute)),
	}
	err := bad.ValidateWithOptions(
		validateruntime.WithFailFast(false),
		validateruntime.WithContexts("create"),
	)
	var ve *validateruntime.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	for _, wantCode := range []string{
		ordersv1.CodeOrdCustomerEmailInvalid,
		ordersv1.CodeOrdTotalOutOfRange,
		ordersv1.CodeOrdDeliveryWindowInvalid,
	} {
		if !ve.HasCode(wantCode) {
			t.Fatalf("expected error code %q, got %v", wantCode, ve.Codes())
		}
	}
}

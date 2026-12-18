package benchmarks_test

import (
	"testing"
	"time"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/types/known/timestamppb"

	benchv1 "github.com/easyp-tech/protoc-gen-easyvalidate/benchmarks/gen/bench/v1"
)

func mustProtovalidate(b *testing.B) protovalidate.Validator {
	b.Helper()
	v, err := protovalidate.New()
	if err != nil {
		b.Fatalf("protovalidate.New: %v", err)
	}

	return v
}

func makeSmallUser() *benchv1.SmallUser {
	return &benchv1.SmallUser{
		Id:    "550e8400-e29b-41d4-a716-446655440000",
		Email: "alice@easyp.tech",
		Name:  "Alice Developer",
		Age:   30,
		Role:  benchv1.Role_ROLE_ADMIN,
	}
}

func makeLargeBatch(n int) *benchv1.LargeBatch {
	items := make([]*benchv1.OrderItem, n)
	for i := range n {
		items[i] = &benchv1.OrderItem{
			ItemId:     "550e8400-e29b-41d4-a716-446655440000",
			Sku:        "SKU-1024",
			PriceCents: 1999,
			Quantity:   2,
			Tags:       []string{"fast", "prio", "sale"},
		}
	}

	return &benchv1.LargeBatch{
		BatchId:       "550e8400-e29b-41d4-a716-446655440000",
		CustomerEmail: "buyer@easyp.tech",
		Items:         items,
	}
}

func makeCustomCELOrder() *benchv1.CustomCELOrder {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	scores := make([]int32, 32)
	for i := range scores {
		scores[i] = int32(i + 1)
	}

	return &benchv1.CustomCELOrder{
		CreatedAt:     timestamppb.New(now),
		DeliverBy:     timestamppb.New(now.Add(2 * time.Hour)),
		SubtotalCents: 50000,
		DiscountCents: 5000,
		Scores:        scores,
	}
}

func makeNumericBulk(n int) *benchv1.NumericBulk {
	vals := make([]float64, n)
	for i := range n {
		vals[i] = float64(i) * 0.25
	}

	return &benchv1.NumericBulk{Values: vals}
}

func BenchmarkSmallUser(b *testing.B) {
	msg := makeSmallUser()
	pv := mustProtovalidate(b)
	if err := msg.Validate(); err != nil {
		b.Fatal(err)
	}
	if err := pv.Validate(msg); err != nil {
		b.Fatal(err)
	}

	b.Run("EasyValidate", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := msg.Validate(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Protovalidate_v1_4_1", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := pv.Validate(msg); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkLargeBatch1000(b *testing.B) {
	msg := makeLargeBatch(1000)
	pv := mustProtovalidate(b)
	if err := msg.Validate(); err != nil {
		b.Fatal(err)
	}
	if err := pv.Validate(msg); err != nil {
		b.Fatal(err)
	}

	b.Run("EasyValidate", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := msg.Validate(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Protovalidate_v1_4_1", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := pv.Validate(msg); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkCustomCEL(b *testing.B) {
	msg := makeCustomCELOrder()
	pv := mustProtovalidate(b)
	if err := msg.Validate(); err != nil {
		b.Fatal(err)
	}
	if err := pv.Validate(msg); err != nil {
		b.Fatal(err)
	}

	b.Run("EasyValidate_AOT", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := msg.Validate(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Protovalidate_v1_4_1_CEL", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := pv.Validate(msg); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkNumericBulk10000(b *testing.B) {
	msg := makeNumericBulk(10000)
	pv := mustProtovalidate(b)
	if err := msg.Validate(); err != nil {
		b.Fatal(err)
	}
	if err := pv.Validate(msg); err != nil {
		b.Fatal(err)
	}

	b.Run("EasyValidate", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := msg.Validate(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Protovalidate_v1_4_1", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := pv.Validate(msg); err != nil {
				b.Fatal(err)
			}
		}
	})
}

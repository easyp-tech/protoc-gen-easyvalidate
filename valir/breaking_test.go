package valir

import (
	"testing"
)

func TestDiffBreakingRulesAndCodes(t *testing.T) {
	t.Parallel()
	u64 := func(v uint64) *uint64 { return &v }
	i32 := func(v int32) *int32 { return &v }
	str := func(v string) *string { return &v }

	prev := &File{
		Path: "orders.proto",
		Messages: []*Message{
			{
				Name:     "Order",
				FullName: "orders.Order",
				Fields: []*Field{
					{
						Name:   "email",
						Number: 1,
						Rules: &FieldRules{
							Required: false,
							Code:     "ORD_EMAIL_BAD",
							String: &StringRules{
								MinLen: u64(5),
								MaxLen: u64(100),
								In:     []string{"a@b.com", "c@d.com"},
								NotIn:  []string{"banned@b.com"},
							},
						},
					},
					{
						Name:   "amount",
						Number: 2,
						Rules: &FieldRules{
							Int32: &NumericRules[int32]{
								RulePrefix: "int32",
								Gt:         i32(0),
								Lte:        i32(1000),
							},
						},
					},
					{
						Name:   "note",
						Number: 3,
						Rules: &FieldRules{
							String: &StringRules{Pattern: str("^[a-z]+$")},
						},
					},
				},
			},
		},
	}

	// 1. Relaxing constraints is backward-compatible (0 breaking findings).
	relaxed := &File{
		Path: "orders.proto",
		Messages: []*Message{
			{
				Name:     "Order",
				FullName: "orders.Order",
				Fields: []*Field{
					{
						Name:   "email",
						Number: 1,
						Rules: &FieldRules{
							Required: false,
							Code:     "ORD_EMAIL_BAD",
							String: &StringRules{
								MinLen: u64(3),                                    // relaxed (5 -> 3)
								MaxLen: u64(200),                                  // relaxed (100 -> 200)
								In:     []string{"a@b.com", "c@d.com", "e@f.com"}, // widened
								NotIn:  nil,                                       // relaxed
							},
						},
					},
					{
						Name:   "amount",
						Number: 2,
						Rules: &FieldRules{
							Int32: &NumericRules[int32]{
								RulePrefix: "int32",
								Gt:         i32(-10),  // relaxed
								Lte:        i32(5000), // relaxed
							},
						},
					},
					{
						Name:   "note",
						Number: 3,
						Rules:  &FieldRules{String: &StringRules{}}, // removed pattern = relaxed
					},
				},
			},
		},
	}
	if findings := Diff(prev, relaxed); len(findings) != 0 {
		t.Fatalf("expected 0 breaking findings on relaxed rules, got %+v", findings)
	}

	// 2. Tightening constraints or renaming custom error code MUST be flagged.
	tightened := &File{
		Path: "orders.proto",
		Messages: []*Message{
			{
				Name:     "Order",
				FullName: "orders.Order",
				Fields: []*Field{
					{
						Name:   "email",
						Number: 1,
						Rules: &FieldRules{
							Required: true,            // breaking: false -> true
							Code:     "ORD_EMAIL_NEW", // breaking: custom code renamed
							String: &StringRules{
								MinLen: u64(8),                                 // breaking: 5 -> 8
								MaxLen: u64(50),                                // breaking: 100 -> 50
								In:     []string{"a@b.com"},                    // breaking: removed allowed value
								NotIn:  []string{"banned@b.com", "spam@b.com"}, // breaking: added forbidden value
							},
						},
					},
					{
						Name:   "amount",
						Number: 2,
						Rules: &FieldRules{
							Int32: &NumericRules[int32]{
								RulePrefix: "int32",
								Gt:         i32(10),  // breaking: tightened lower bound
								Lte:        i32(500), // breaking: tightened upper bound
							},
						},
					},
					{
						Name:   "note",
						Number: 3,
						Rules: &FieldRules{
							String: &StringRules{Pattern: str("^[a-z]{3,}$")}, // breaking: pattern changed
						},
					},
				},
			},
		},
	}
	findings := Diff(prev, tightened)
	if len(findings) < 7 {
		t.Fatalf("expected >= 7 breaking findings on tightened rules & renamed code, got %d: %+v", len(findings), findings)
	}
	hasCodeBreaking := false
	for _, f := range findings {
		if f.RuleID == "code" || f.RuleID == "code_breaking" {
			hasCodeBreaking = true
		}
	}
	if !hasCodeBreaking {
		t.Fatalf("expected code_breaking finding for renamed custom code, got %+v", findings)
	}
}

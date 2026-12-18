package valir

import "testing"

func TestDefaultAndResolveCode(t *testing.T) {
	t.Parallel()
	if got := DefaultCode("string.min_len"); got != "VAL_STRING_MIN_LEN" {
		t.Fatalf("DefaultCode(string.min_len) = %q, want VAL_STRING_MIN_LEN", got)
	}
	if got := DefaultCode("my.custom-rule"); got != "VAL_MY_CUSTOM_RULE" {
		t.Fatalf("DefaultCode(my.custom-rule) = %q, want VAL_MY_CUSTOM_RULE", got)
	}
	code, custom := ResolveCode("ORD_", "", nil, "string.email")
	if code != "ORD_STRING_EMAIL" || custom {
		t.Fatalf("ResolveCode prefix = (%q, %v), want (ORD_STRING_EMAIL, false)", code, custom)
	}
	code, custom = ResolveCode("ORD_", "EMAIL_BAD", map[string]string{"string.email": "CUSTOM_EMAIL"}, "string.email")
	if code != "ORD_CUSTOM_EMAIL" || !custom {
		t.Fatalf("ResolveCode rule override = (%q, %v), want (ORD_CUSTOM_EMAIL, true)", code, custom)
	}
	if got := GoConstName("USER_EMAIL_INVALID"); got != "CodeUserEmailInvalid" {
		t.Fatalf("GoConstName = %q, want CodeUserEmailInvalid", got)
	}
}

func TestDiffBreakingVsRelaxation(t *testing.T) {
	t.Parallel()
	u3, u5, u10 := uint64(3), uint64(5), uint64(10)
	mk := func(minLen, maxLen *uint64, req bool, in []string, code string) *File {
		return &File{
			Path: "orders.proto",
			Messages: []*Message{{
				Name:     "Order",
				FullName: "orders.v1.Order",
				Fields: []*Field{{
					Name:   "id",
					Number: 1,
					Rules: &FieldRules{
						Required: req,
						Code:     code,
						String: &StringRules{
							MinLen: minLen,
							MaxLen: maxLen,
							In:     in,
						},
					},
				}},
			}},
		}
	}

	// Relaxing constraints: 0 breaking findings.
	prev := mk(&u5, &u10, true, []string{"a", "b"}, "ORD_ID")
	relaxed := mk(&u3, nil, false, []string{"a", "b", "c"}, "ORD_ID")
	if findings := Diff(prev, relaxed); len(findings) != 0 {
		t.Fatalf("expected 0 breaking findings on relaxation, got %v", findings)
	}

	// Tightening constraints + changing custom code: breaking findings reported.
	tight := mk(&u10, &u5, true, []string{"a"}, "ORD_ID_V2")
	findings := Diff(mk(&u3, &u10, false, []string{"a", "b"}, "ORD_ID"), tight)
	if len(findings) < 5 {
		t.Fatalf("expected >=5 breaking findings on tightening, got %d: %v", len(findings), findings)
	}
}

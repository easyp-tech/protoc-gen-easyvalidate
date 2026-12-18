package compat_test

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"
	"pgregory.net/rapid"

	oraclev1 "github.com/easyp-tech/protoc-gen-easyvalidate/compat/gen/oracle/v1"
	oracle2v1 "github.com/easyp-tech/protoc-gen-easyvalidate/compat/gen/oracle2/v1"
	oracle2023v1 "github.com/easyp-tech/protoc-gen-easyvalidate/compat/gen/oracle2023/v1"
	"github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime"
)

type violationKey struct {
	Field  string
	RuleID string
}

func assertOracleParity(t *rapid.T, pv protovalidate.Validator, msg proto.Message, ev validateruntime.ValidatorAll) {
	t.Helper()

	pvErr := pv.Validate(msg)
	evErr := ev.ValidateAll()

	if pvErr == nil && evErr == nil {
		return
	}
	if (pvErr == nil) != (evErr == nil) {
		t.Fatalf("validity mismatch:\n  protovalidate: %v\n  easyvalidate:  %v", pvErr, evErr)
	}

	var pvVE *protovalidate.ValidationError
	if !errors.As(pvErr, &pvVE) {
		t.Fatalf("unexpected non-ValidationError from protovalidate: %v", pvErr)
	}
	var evVE *validateruntime.ValidationError
	if !errors.As(evErr, &evVE) {
		t.Fatalf("unexpected non-ValidationError from easyvalidate: %v", evErr)
	}

	want := make([]violationKey, 0, len(pvVE.Violations))
	for _, v := range pvVE.Violations {
		want = append(want, violationKey{
			Field:  protovalidate.FieldPathString(v.Proto.GetField()),
			RuleID: v.Proto.GetRuleId(),
		})
	}
	got := make([]violationKey, 0, len(evVE.Violations))
	for _, v := range evVE.Violations {
		if v.Code == "" {
			t.Fatalf("easyvalidate violation missing unique Code: %+v", v)
		}
		got = append(got, violationKey{
			Field:  v.FieldPathString(),
			RuleID: v.RuleID,
		})
	}

	cmpKey := func(a, b violationKey) int {
		if a.Field != b.Field {
			if a.Field < b.Field {
				return -1
			}
			return 1
		}
		if a.RuleID < b.RuleID {
			return -1
		}
		if a.RuleID > b.RuleID {
			return 1
		}
		return 0
	}
	slices.SortFunc(want, cmpKey)
	slices.SortFunc(got, cmpKey)

	if !slices.Equal(want, got) {
		t.Fatalf("violation mismatch:\n  want (protovalidate): %+v\n  got  (easyvalidate):  %+v", want, got)
	}
}

func TestOracleParityProto3(t *testing.T) {
	pv, err := protovalidate.New()
	if err != nil {
		t.Fatalf("protovalidate.New: %v", err)
	}

	emails := []string{"", "alice@example.com", "bob+1@easyp.tech", "not-an-email", "bad@"}
	uuids := []string{"", "550e8400-e29b-41d4-a716-446655440000", "not-a-uuid", "550e8400e29b41d4a716446655440000"}
	tags := []string{"", "ok_tag", "ab", "BAD TAG!", "valid-123"}
	urls := []string{"", "https://easyp.tech/docs", "/relative", "http://[::1]:8080/x"}
	hosts := []string{"", "api.easyp.tech", "-bad.host", "123.456"}
	ratios := []float64{-0.5, 0.0, 0.5, 1.0, 1.5, math.NaN(), math.Inf(1), math.Inf(-1)}

	rapid.Check(t, func(rt *rapid.T) {
		msg := &oraclev1.OraclePayload{
			Id:       rapid.SampledFrom(uuids).Draw(rt, "id"),
			Email:    rapid.SampledFrom(emails).Draw(rt, "email"),
			MinVal:   rapid.Int32Range(-10, 1200).Draw(rt, "min_val"),
			MaxVal:   rapid.Int32Range(-10, 1200).Draw(rt, "max_val"),
			Ratio:    rapid.SampledFrom(ratios).Draw(rt, "ratio"),
			Priority: oraclev1.Priority(rapid.Int32Range(0, 4).Draw(rt, "priority")),
		}

		if rapid.Bool().Draw(rt, "has_opt_tag") {
			s := rapid.SampledFrom(tags).Draw(rt, "opt_tag")
			msg.OptTag = &s
		}

		nLabels := rapid.IntRange(0, 7).Draw(rt, "n_labels")
		for i := 0; i < nLabels; i++ {
			msg.Labels = append(msg.Labels, rapid.SampledFrom([]string{"", "a", "dup", "ok", "toolonglabel12345"}).Draw(rt, "label"))
		}

		nCounts := rapid.IntRange(0, 6).Draw(rt, "n_counts")
		if nCounts > 0 {
			msg.Counts = make(map[string]int32, nCounts)
			for i := 0; i < nCounts; i++ {
				k := rapid.SampledFrom([]string{"", "k1", "k2", "k3", "k4", "k5"}).Draw(rt, "mk")
				v := rapid.Int32Range(-2, 5).Draw(rt, "mv")
				msg.Counts[k] = v
			}
		}

		if rapid.Bool().Draw(rt, "has_child") {
			msg.Child = &oraclev1.OracleChild{
				Name:  rapid.SampledFrom([]string{"", "a", "valid", "01234567890123456789"}).Draw(rt, "child_name"),
				Score: rapid.Int32Range(-5, 120).Draw(rt, "child_score"),
			}
		}

		if rapid.Bool().Draw(rt, "has_ttl") {
			sec := rapid.Int64Range(-10, 4000).Draw(rt, "ttl_sec")
			msg.Ttl = durationpb.New(time.Duration(sec) * time.Second)
		}

		if rapid.Bool().Draw(rt, "has_created_at") {
			sec := rapid.SampledFrom([]int64{1500000000, 1577836800, 1700000000}).Draw(rt, "created_at")
			msg.CreatedAt = timestamppb.New(time.Unix(sec, 0).UTC())
		}

		if rapid.Bool().Draw(rt, "has_note") {
			msg.Note = wrapperspb.String(rapid.SampledFrom([]string{"", "short note", "0123456789012345678901234567890123456789"}).Draw(rt, "note"))
		}

		if rapid.Bool().Draw(rt, "has_extra") {
			if rapid.Bool().Draw(rt, "extra_empty") {
				a, _ := anypb.New(&emptypb.Empty{})
				msg.Extra = a
			} else {
				a, _ := anypb.New(wrapperspb.String("x"))
				msg.Extra = a
			}
		}

		if rapid.Bool().Draw(rt, "has_mask") {
			msg.Mask = &fieldmaskpb.FieldMask{
				Paths: rapid.SampledFrom([][]string{{"email"}, {"secret"}, {"secret.token"}, {"email", "ratio"}}).Draw(rt, "mask"),
			}
		}

		switch rapid.IntRange(0, 2).Draw(rt, "target_arm") {
		case 1:
			msg.Target = &oraclev1.OraclePayload_Url{Url: rapid.SampledFrom(urls).Draw(rt, "url")}
		case 2:
			msg.Target = &oraclev1.OraclePayload_Host{Host: rapid.SampledFrom(hosts).Draw(rt, "host")}
		}

		assertOracleParity(rt, pv, msg, msg)
	})
}

func TestOracleParityRecursive(t *testing.T) {
	pv, err := protovalidate.New()
	if err != nil {
		t.Fatalf("protovalidate.New: %v", err)
	}
	rapid.Check(t, func(rt *rapid.T) {
		depth := rapid.IntRange(1, 5).Draw(rt, "depth")
		var cur *oraclev1.OracleNode
		for i := 0; i < depth; i++ {
			cur = &oraclev1.OracleNode{
				Label: rapid.SampledFrom([]string{"", "n"}).Draw(rt, "label"),
				Next:  cur,
			}
		}
		assertOracleParity(rt, pv, cur, cur)
	})
}

func TestOracleParityProto2(t *testing.T) {
	pv, err := protovalidate.New()
	if err != nil {
		t.Fatalf("protovalidate.New: %v", err)
	}
	rapid.Check(t, func(rt *rapid.T) {
		msg := &oracle2v1.Proto2Oracle{
			Email: proto.String(rapid.SampledFrom([]string{"", "ok@easyp.tech", "bad"}).Draw(rt, "email")),
		}
		if rapid.Bool().Draw(rt, "has_tag") {
			msg.Tag = proto.String(rapid.SampledFrom([]string{"", "x", "valid", "012345678901"}).Draw(rt, "tag"))
		}
		if rapid.Bool().Draw(rt, "has_retries") {
			msg.Retries = proto.Int32(rapid.Int32Range(-2, 15).Draw(rt, "retries"))
		}
		assertOracleParity(rt, pv, msg, msg)
	})
}

func TestOracleParityEditions2023Opaque(t *testing.T) {
	pv, err := protovalidate.New()
	if err != nil {
		t.Fatalf("protovalidate.New: %v", err)
	}
	rapid.Check(t, func(rt *rapid.T) {
		b := oracle2023v1.OpaqueOracle_builder{}
		if rapid.Bool().Draw(rt, "has_email") {
			b.Email = proto.String(rapid.SampledFrom([]string{"", "alice@easyp.tech", "bad"}).Draw(rt, "email"))
		}
		if rapid.Bool().Draw(rt, "has_age") {
			b.Age = proto.Int32(rapid.Int32Range(0, 150).Draw(rt, "age"))
		}
		switch rapid.IntRange(0, 2).Draw(rt, "contact_arm") {
		case 1:
			b.Phone = proto.String(rapid.SampledFrom([]string{"", "123", "+995555123456"}).Draw(rt, "phone"))
		case 2:
			b.Handle = proto.String(rapid.SampledFrom([]string{"", "nope", "@easyp"}).Draw(rt, "handle"))
		}
		msg := b.Build()
		assertOracleParity(rt, pv, msg, msg)
	})
}

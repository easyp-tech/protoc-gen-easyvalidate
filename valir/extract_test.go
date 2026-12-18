package valir

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/pgv"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/valv1"
)

func buildTestFileDescriptor(t *testing.T, fdp *descriptorpb.FileDescriptorProto) protoreflect.FileDescriptor {
	t.Helper()
	fds := &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto),
			protodesc.ToFileDescriptorProto(durationpb.File_google_protobuf_duration_proto),
			protodesc.ToFileDescriptorProto(timestamppb.File_google_protobuf_timestamp_proto),
			protodesc.ToFileDescriptorProto(fieldmaskpb.File_google_protobuf_field_mask_proto),
			protodesc.ToFileDescriptorProto(valv1.File_val_v1_val_proto),
			protodesc.ToFileDescriptorProto(bufvalidate.File_buf_validate_validate_proto),
			protodesc.ToFileDescriptorProto(pgv.File_validate_validate_proto),
			fdp,
		},
	}
	files, err := protodesc.NewFiles(fds)
	if err != nil {
		t.Fatalf("protodesc.NewFiles: %v", err)
	}
	fd, err := files.FindFileByPath(fdp.GetName())
	if err != nil {
		t.Fatalf("FindFileByPath: %v", err)
	}
	return fd
}

func fieldOpts(exts ...func(*descriptorpb.FieldOptions)) *descriptorpb.FieldOptions {
	o := &descriptorpb.FieldOptions{}
	for _, fn := range exts {
		fn(o)
	}
	return o
}

func TestExtractAllThreeDialectsAndAllRuleTypes(t *testing.T) {
	now := timestamppb.New(time.Unix(1700000000, 0).UTC())
	dur1 := durationpb.New(time.Second)
	dur10 := durationpb.New(10 * time.Second)

	// Build a descriptor covering all 22 types across val.v1, buf.validate, and PGV.
	fileOpts := &descriptorpb.FileOptions{}
	proto.SetExtension(fileOpts, valv1.E_File, &valv1.FileRules{
		CodePrefix:      proto.String("ALL_"),
		DefaultContexts: []string{"default"},
	})
	msgOpts := &descriptorpb.MessageOptions{}
	proto.SetExtension(msgOpts, valv1.E_Message, &valv1.MessageRules{
		Cel:           []*valv1.Rule{{Id: "m.cel", Code: proto.String("MSG_CEL"), Expression: "true"}},
		CelExpression: []string{"true"},
		Oneof:         []*valv1.MessageOneofRule{{Fields: []string{"f_str", "f_bool"}, Required: proto.Bool(true), Code: proto.String("MO_REQ")}},
	})
	proto.SetExtension(msgOpts, bufvalidate.E_Message, &bufvalidate.MessageRules{
		Cel:           []*bufvalidate.Rule{{Id: proto.String("b.cel"), Expression: proto.String("true")}},
		CelExpression: []string{"true"},
	})

	oneofOpts := &descriptorpb.OneofOptions{}
	proto.SetExtension(oneofOpts, valv1.E_Oneof, &valv1.OneofRules{
		Required:     proto.Bool(true),
		Code:         proto.String("OO_REQ"),
		ErrorMessage: proto.String("pick one"),
		Contexts:     []string{"default"},
	})

	fdp := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("all/v1/all.proto"),
		Package: proto.String("all.v1"),
		Syntax:  proto.String("proto3"),
		Dependency: []string{
			"google/protobuf/duration.proto",
			"google/protobuf/timestamp.proto",
			"google/protobuf/field_mask.proto",
			"val/v1/val.proto",
			"buf/validate/validate.proto",
			"validate/validate.proto",
		},
		Options: fileOpts,
		EnumType: []*descriptorpb.EnumDescriptorProto{{
			Name: proto.String("Kind"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("KIND_UNSPECIFIED"), Number: proto.Int32(0)},
				{Name: proto.String("KIND_A"), Number: proto.Int32(1)},
			},
		}},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name:    proto.String("ValAll"),
				Options: msgOpts,
				OneofDecl: []*descriptorpb.OneofDescriptorProto{
					{Name: proto.String("choice"), Options: oneofOpts},
				},
				Field: []*descriptorpb.FieldDescriptorProto{
					{Name: proto.String("f_float"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_FLOAT.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Float{Float: &valv1.FloatRules{Finite: proto.Bool(true), GreaterThan: &valv1.FloatRules_Gte{Gte: 0}, LessThan: &valv1.FloatRules_Lte{Lte: 10}, In: []float32{1, 2}, NotIn: []float32{9}}}})
					})},
					{Name: proto.String("f_double"), Number: proto.Int32(2), Type: descriptorpb.FieldDescriptorProto_TYPE_DOUBLE.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Double{Double: &valv1.DoubleRules{Const: proto.Float64(1.5), Finite: proto.Bool(true)}}})
					})},
					{Name: proto.String("f_i32"), Number: proto.Int32(3), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Int32{Int32: &valv1.Int32Rules{GreaterThan: &valv1.Int32Rules_Gt{Gt: 0}, LessThan: &valv1.Int32Rules_Lt{Lt: 10}}}})
					})},
					{Name: proto.String("f_i64"), Number: proto.Int32(4), Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Int64{Int64: &valv1.Int64Rules{Const: proto.Int64(5)}}})
					})},
					{Name: proto.String("f_u32"), Number: proto.Int32(5), Type: descriptorpb.FieldDescriptorProto_TYPE_UINT32.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Uint32{Uint32: &valv1.UInt32Rules{GreaterThan: &valv1.UInt32Rules_Gte{Gte: 1}}}})
					})},
					{Name: proto.String("f_u64"), Number: proto.Int32(6), Type: descriptorpb.FieldDescriptorProto_TYPE_UINT64.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Uint64{Uint64: &valv1.UInt64Rules{LessThan: &valv1.UInt64Rules_Lte{Lte: 9}}}})
					})},
					{Name: proto.String("f_s32"), Number: proto.Int32(7), Type: descriptorpb.FieldDescriptorProto_TYPE_SINT32.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Sint32{Sint32: &valv1.SInt32Rules{In: []int32{1, 2}}}})
					})},
					{Name: proto.String("f_s64"), Number: proto.Int32(8), Type: descriptorpb.FieldDescriptorProto_TYPE_SINT64.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Sint64{Sint64: &valv1.SInt64Rules{NotIn: []int64{0}}}})
					})},
					{Name: proto.String("f_fix32"), Number: proto.Int32(9), Type: descriptorpb.FieldDescriptorProto_TYPE_FIXED32.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Fixed32{Fixed32: &valv1.Fixed32Rules{Const: proto.Uint32(4)}}})
					})},
					{Name: proto.String("f_fix64"), Number: proto.Int32(10), Type: descriptorpb.FieldDescriptorProto_TYPE_FIXED64.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Fixed64{Fixed64: &valv1.Fixed64Rules{GreaterThan: &valv1.Fixed64Rules_Gt{Gt: 1}}}})
					})},
					{Name: proto.String("f_sf32"), Number: proto.Int32(11), Type: descriptorpb.FieldDescriptorProto_TYPE_SFIXED32.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Sfixed32{Sfixed32: &valv1.SFixed32Rules{LessThan: &valv1.SFixed32Rules_Lt{Lt: 5}}}})
					})},
					{Name: proto.String("f_sf64"), Number: proto.Int32(12), Type: descriptorpb.FieldDescriptorProto_TYPE_SFIXED64.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Sfixed64{Sfixed64: &valv1.SFixed64Rules{GreaterThan: &valv1.SFixed64Rules_Gte{Gte: -5}}}})
					})},
					{Name: proto.String("f_bool"), Number: proto.Int32(13), Type: descriptorpb.FieldDescriptorProto_TYPE_BOOL.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Bool{Bool: &valv1.BoolRules{Const: proto.Bool(true)}}})
					})},
					{Name: proto.String("f_str"), Number: proto.Int32(14), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{
							Code:         proto.String("STR_BAD"),
							RuleCodes:    map[string]string{"string.min_len": "STR_SHORT"},
							RuleMessages: map[string]string{"string.min_len": "too short"},
							Type: &valv1.FieldRules_String_{String_: &valv1.StringRules{
								MinLen: proto.Uint64(2), MaxLen: proto.Uint64(10),
								MinBytes: proto.Uint64(2), MaxBytes: proto.Uint64(20),
								Pattern: proto.String("^[a-z]+$"), Prefix: proto.String("a"), Suffix: proto.String("z"),
								Contains: proto.String("b"), NotContains: proto.String("x"),
								WellKnown: &valv1.StringRules_Email{Email: true},
							}},
						})
					})},
					{Name: proto.String("f_bytes"), Number: proto.Int32(15), Type: descriptorpb.FieldDescriptorProto_TYPE_BYTES.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Bytes{Bytes: &valv1.BytesRules{
							MinLen: proto.Uint64(1), MaxLen: proto.Uint64(32), Pattern: proto.String("^abc$"),
							Prefix: []byte("a"), Suffix: []byte("c"), Contains: []byte("b"),
							In: [][]byte{[]byte("abc")}, NotIn: [][]byte{[]byte("xyz")},
							WellKnown: &valv1.BytesRules_Uuid{Uuid: true},
						}}})
					})},
					{Name: proto.String("f_enum"), Number: proto.Int32(16), Type: descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(), TypeName: proto.String(".all.v1.Kind"), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Enum{Enum: &valv1.EnumRules{DefinedOnly: proto.Bool(true), In: []int32{1}, NotIn: []int32{0}}}})
					})},
					{Name: proto.String("f_rep"), Number: proto.Int32(17), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Repeated{Repeated: &valv1.RepeatedRules{MinItems: proto.Uint64(1), MaxItems: proto.Uint64(5), Unique: proto.Bool(true), Items: &valv1.FieldRules{Type: &valv1.FieldRules_String_{String_: &valv1.StringRules{MinLen: proto.Uint64(1)}}}}}})
					})},
					{Name: proto.String("f_dur"), Number: proto.Int32(18), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.Duration"), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Duration{Duration: &valv1.DurationRules{GreaterThan: &valv1.DurationRules_Gt{Gt: dur1}, LessThan: &valv1.DurationRules_Lte{Lte: dur10}, In: []*durationpb.Duration{dur10}}}})
					})},
					{Name: proto.String("f_ts"), Number: proto.Int32(19), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.Timestamp"), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_Timestamp{Timestamp: &valv1.TimestampRules{GreaterThan: &valv1.TimestampRules_Gte{Gte: now}, Within: dur10}}})
					})},
					{Name: proto.String("f_fm"), Number: proto.Int32(20), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.FieldMask"), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Type: &valv1.FieldRules_FieldMask{FieldMask: &valv1.FieldMaskRules{Const: &fieldmaskpb.FieldMask{Paths: []string{"a"}}, In: []string{"a"}, NotIn: []string{"b"}}}})
					})},
					{Name: proto.String("f_oneof_a"), Number: proto.Int32(21), OneofIndex: proto.Int32(0), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						// Orthogonal merge: buf.validate type rule + val.v1 metadata!
						proto.SetExtension(o, bufvalidate.E_Field, &bufvalidate.FieldRules{Type: &bufvalidate.FieldRules_String_{String_: &bufvalidate.StringRules{WellKnown: &bufvalidate.StringRules_Ulid{Ulid: true}}}})
						proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Code: proto.String("OO_ULID_BAD"), ErrorMessage: proto.String("bad ulid")})
					})},
					{Name: proto.String("f_pgv"), Number: proto.Int32(22), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, pgv.E_Rules, &pgv.FieldRules{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{
							MinLen: proto.Uint64(2), MaxLen: proto.Uint64(16), IgnoreEmpty: proto.Bool(true),
							WellKnown: &pgv.StringRules_Hostname{Hostname: true},
						}}})
					})},
					{Name: proto.String("f_pgv_num"), Number: proto.Int32(23), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
						proto.SetExtension(o, pgv.E_Rules, &pgv.FieldRules{Type: &pgv.FieldRules_Int32{Int32: &pgv.Int32Rules{Gte: proto.Int32(1), Lte: proto.Int32(10), IgnoreEmpty: proto.Bool(true)}}})
					})},
				},
			},
		},
	}

	fd := buildTestFileDescriptor(t, fdp)
	files, diags := ExtractFiles([]protoreflect.FileDescriptor{fd}, ExtractOptions{CompatPGV: true, UniqueCodes: UniqueCodesError})
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if len(files) != 1 || len(files[0].Messages) != 1 || !files[0].Messages[0].HasValidation {
		t.Fatalf("expected 1 validated message, got %+v", files)
	}
	if len(files[0].Assets.Regexes) != 2 {
		t.Fatalf("expected 2 hoisted regexes, got %d", len(files[0].Assets.Regexes))
	}
	if len(files[0].ExportedCodes) < 5 {
		t.Fatalf("expected >=5 exported codes, got %+v", files[0].ExportedCodes)
	}
}

func TestExtractDiagnosticsConflictsDupCodesAndInvalidRules(t *testing.T) {
	msgOpts := &descriptorpb.MessageOptions{}
	proto.SetExtension(msgOpts, valv1.E_Message, &valv1.MessageRules{
		FieldMaskField: proto.String("missing_fm"),
		Oneof:          []*valv1.MessageOneofRule{{Fields: []string{"no_such_field"}}},
		Nested:         []*valv1.NestedFieldRule{{Path: "missing.path", Rules: &valv1.FieldRules{Required: proto.Bool(true)}}},
	})

	fdp := &descriptorpb.FileDescriptorProto{
		Name:       proto.String("bad/v1/bad.proto"),
		Package:    proto.String("bad.v1"),
		Syntax:     proto.String("proto3"),
		Dependency: []string{"val/v1/val.proto", "buf/validate/validate.proto"},
		MessageType: []*descriptorpb.DescriptorProto{{
			Name:    proto.String("BadMsg"),
			Options: msgOpts,
			Field: []*descriptorpb.FieldDescriptorProto{
				// Conflicting type rules across dialects + duplicate code
				{Name: proto.String("a"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
					proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Code: proto.String("DUP_CODE"), Type: &valv1.FieldRules_String_{String_: &valv1.StringRules{MinLen: proto.Uint64(5), MaxLen: proto.Uint64(2), Pattern: proto.String("[invalid")}}})
					proto.SetExtension(o, bufvalidate.E_Field, &bufvalidate.FieldRules{Type: &bufvalidate.FieldRules_String_{String_: &bufvalidate.StringRules{MinLen: proto.Uint64(3)}}})
				})},
				// Type mismatch (int32 rule on string) + duplicate code
				{Name: proto.String("b"), Number: proto.Int32(2), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Options: fieldOpts(func(o *descriptorpb.FieldOptions) {
					proto.SetExtension(o, valv1.E_Field, &valv1.FieldRules{Code: proto.String("DUP_CODE"), Type: &valv1.FieldRules_Int32{Int32: &valv1.Int32Rules{GreaterThan: &valv1.Int32Rules_Gt{Gt: 1}}}})
				})},
			},
		}},
	}
	fd := buildTestFileDescriptor(t, fdp)
	_, diags := ExtractFiles([]protoreflect.FileDescriptor{fd}, ExtractOptions{UniqueCodes: UniqueCodesError})
	if len(diags) < 6 {
		t.Fatalf("expected >=6 diagnostics for invalid/conflicting/dup rules, got %d: %v", len(diags), diags)
	}
}

func TestExtractBufAndPGVAllExtractorsAndDiffAllTypes(t *testing.T) {
	now := timestamppb.New(time.Unix(1700000000, 0).UTC())
	dur1 := durationpb.New(time.Second)
	dur10 := durationpb.New(10 * time.Second)

	// Exercise buf.validate extractors for all 22 types.
	_ = extractBufFloat(&bufvalidate.FloatRules{Const: proto.Float32(1), LessThan: &bufvalidate.FloatRules_Lt{Lt: 5}, GreaterThan: &bufvalidate.FloatRules_Gt{Gt: 0}, In: []float32{1}, NotIn: []float32{2}, Finite: proto.Bool(true)})
	_ = extractBufFloat(&bufvalidate.FloatRules{LessThan: &bufvalidate.FloatRules_Lte{Lte: 5}, GreaterThan: &bufvalidate.FloatRules_Gte{Gte: 0}})
	_ = extractBufDouble(&bufvalidate.DoubleRules{Const: proto.Float64(1), LessThan: &bufvalidate.DoubleRules_Lt{Lt: 5}, GreaterThan: &bufvalidate.DoubleRules_Gt{Gt: 0}})
	_ = extractBufDouble(&bufvalidate.DoubleRules{LessThan: &bufvalidate.DoubleRules_Lte{Lte: 5}, GreaterThan: &bufvalidate.DoubleRules_Gte{Gte: 0}})
	_ = extractBufInt32("int32", &bufvalidate.Int32Rules{LessThan: &bufvalidate.Int32Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.Int32Rules_Gt{Gt: 0}})
	_ = extractBufInt32("int32", &bufvalidate.Int32Rules{LessThan: &bufvalidate.Int32Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.Int32Rules_Gte{Gte: 0}})
	_ = extractBufInt64("int64", &bufvalidate.Int64Rules{LessThan: &bufvalidate.Int64Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.Int64Rules_Gt{Gt: 0}})
	_ = extractBufInt64("int64", &bufvalidate.Int64Rules{LessThan: &bufvalidate.Int64Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.Int64Rules_Gte{Gte: 0}})
	_ = extractBufUInt32("uint32", &bufvalidate.UInt32Rules{LessThan: &bufvalidate.UInt32Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.UInt32Rules_Gt{Gt: 0}})
	_ = extractBufUInt32("uint32", &bufvalidate.UInt32Rules{LessThan: &bufvalidate.UInt32Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.UInt32Rules_Gte{Gte: 0}})
	_ = extractBufUInt64("uint64", &bufvalidate.UInt64Rules{LessThan: &bufvalidate.UInt64Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.UInt64Rules_Gt{Gt: 0}})
	_ = extractBufUInt64("uint64", &bufvalidate.UInt64Rules{LessThan: &bufvalidate.UInt64Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.UInt64Rules_Gte{Gte: 0}})
	_ = extractBufSInt32("sint32", &bufvalidate.SInt32Rules{LessThan: &bufvalidate.SInt32Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.SInt32Rules_Gt{Gt: 0}})
	_ = extractBufSInt32("sint32", &bufvalidate.SInt32Rules{LessThan: &bufvalidate.SInt32Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.SInt32Rules_Gte{Gte: 0}})
	_ = extractBufSInt64("sint64", &bufvalidate.SInt64Rules{LessThan: &bufvalidate.SInt64Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.SInt64Rules_Gt{Gt: 0}})
	_ = extractBufSInt64("sint64", &bufvalidate.SInt64Rules{LessThan: &bufvalidate.SInt64Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.SInt64Rules_Gte{Gte: 0}})
	_ = extractBufFixed32("fixed32", &bufvalidate.Fixed32Rules{LessThan: &bufvalidate.Fixed32Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.Fixed32Rules_Gt{Gt: 0}})
	_ = extractBufFixed32("fixed32", &bufvalidate.Fixed32Rules{LessThan: &bufvalidate.Fixed32Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.Fixed32Rules_Gte{Gte: 0}})
	_ = extractBufFixed64("fixed64", &bufvalidate.Fixed64Rules{LessThan: &bufvalidate.Fixed64Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.Fixed64Rules_Gt{Gt: 0}})
	_ = extractBufFixed64("fixed64", &bufvalidate.Fixed64Rules{LessThan: &bufvalidate.Fixed64Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.Fixed64Rules_Gte{Gte: 0}})
	_ = extractBufSFixed32("sfixed32", &bufvalidate.SFixed32Rules{LessThan: &bufvalidate.SFixed32Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.SFixed32Rules_Gt{Gt: 0}})
	_ = extractBufSFixed32("sfixed32", &bufvalidate.SFixed32Rules{LessThan: &bufvalidate.SFixed32Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.SFixed32Rules_Gte{Gte: 0}})
	_ = extractBufSFixed64("sfixed64", &bufvalidate.SFixed64Rules{LessThan: &bufvalidate.SFixed64Rules_Lt{Lt: 5}, GreaterThan: &bufvalidate.SFixed64Rules_Gt{Gt: 0}})
	_ = extractBufSFixed64("sfixed64", &bufvalidate.SFixed64Rules{LessThan: &bufvalidate.SFixed64Rules_Lte{Lte: 5}, GreaterThan: &bufvalidate.SFixed64Rules_Gte{Gte: 0}})

	for _, wk := range []any{
		&bufvalidate.StringRules_Email{Email: true},
		&bufvalidate.StringRules_Hostname{Hostname: true},
		&bufvalidate.StringRules_Ip{Ip: true},
		&bufvalidate.StringRules_Ipv4{Ipv4: true},
		&bufvalidate.StringRules_Ipv6{Ipv6: true},
		&bufvalidate.StringRules_Uri{Uri: true},
		&bufvalidate.StringRules_UriRef{UriRef: true},
		&bufvalidate.StringRules_Address{Address: true},
		&bufvalidate.StringRules_Uuid{Uuid: true},
		&bufvalidate.StringRules_Tuuid{Tuuid: true},
		&bufvalidate.StringRules_IpWithPrefixlen{IpWithPrefixlen: true},
		&bufvalidate.StringRules_Ipv4WithPrefixlen{Ipv4WithPrefixlen: true},
		&bufvalidate.StringRules_Ipv6WithPrefixlen{Ipv6WithPrefixlen: true},
		&bufvalidate.StringRules_IpPrefix{IpPrefix: true},
		&bufvalidate.StringRules_Ipv4Prefix{Ipv4Prefix: true},
		&bufvalidate.StringRules_Ipv6Prefix{Ipv6Prefix: true},
		&bufvalidate.StringRules_HostAndPort{HostAndPort: true},
		&bufvalidate.StringRules_Ulid{Ulid: true},
		&bufvalidate.StringRules_ProtobufFqn{ProtobufFqn: true},
		&bufvalidate.StringRules_ProtobufDotFqn{ProtobufDotFqn: true},
		&bufvalidate.StringRules_WellKnownRegex{WellKnownRegex: bufvalidate.KnownRegex_KNOWN_REGEX_HTTP_HEADER_NAME},
		&bufvalidate.StringRules_WellKnownRegex{WellKnownRegex: bufvalidate.KnownRegex_KNOWN_REGEX_HTTP_HEADER_VALUE},
	} {
		sr := &bufvalidate.StringRules{}
		switch x := wk.(type) {
		case *bufvalidate.StringRules_Email:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Hostname:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ip:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ipv4:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ipv6:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Uri:
			sr.WellKnown = x
		case *bufvalidate.StringRules_UriRef:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Address:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Uuid:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Tuuid:
			sr.WellKnown = x
		case *bufvalidate.StringRules_IpWithPrefixlen:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ipv4WithPrefixlen:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ipv6WithPrefixlen:
			sr.WellKnown = x
		case *bufvalidate.StringRules_IpPrefix:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ipv4Prefix:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ipv6Prefix:
			sr.WellKnown = x
		case *bufvalidate.StringRules_HostAndPort:
			sr.WellKnown = x
		case *bufvalidate.StringRules_Ulid:
			sr.WellKnown = x
		case *bufvalidate.StringRules_ProtobufFqn:
			sr.WellKnown = x
		case *bufvalidate.StringRules_ProtobufDotFqn:
			sr.WellKnown = x
		case *bufvalidate.StringRules_WellKnownRegex:
			sr.WellKnown = x
		}
		_ = extractBufString(sr)
	}
	for _, br := range []*bufvalidate.BytesRules{
		{Const: []byte("a"), Prefix: []byte("a"), Suffix: []byte("a"), Contains: []byte("a"), WellKnown: &bufvalidate.BytesRules_Ip{Ip: true}},
		{WellKnown: &bufvalidate.BytesRules_Ipv4{Ipv4: true}},
		{WellKnown: &bufvalidate.BytesRules_Ipv6{Ipv6: true}},
		{WellKnown: &bufvalidate.BytesRules_Uuid{Uuid: true}},
	} {
		_ = extractBufBytes(br)
	}
	_ = extractBufDuration(&bufvalidate.DurationRules{Const: dur1, LessThan: &bufvalidate.DurationRules_Lt{Lt: dur10}, GreaterThan: &bufvalidate.DurationRules_Gt{Gt: dur1}, In: []*durationpb.Duration{dur1}, NotIn: []*durationpb.Duration{dur10}})
	_ = extractBufDuration(&bufvalidate.DurationRules{LessThan: &bufvalidate.DurationRules_Lte{Lte: dur10}, GreaterThan: &bufvalidate.DurationRules_Gte{Gte: dur1}})
	_ = extractBufTimestamp(&bufvalidate.TimestampRules{Const: now, LessThan: &bufvalidate.TimestampRules_Lt{Lt: now}, GreaterThan: &bufvalidate.TimestampRules_Gt{Gt: now}, Within: dur10})
	_ = extractBufTimestamp(&bufvalidate.TimestampRules{LessThan: &bufvalidate.TimestampRules_Lte{Lte: now}, GreaterThan: &bufvalidate.TimestampRules_Gte{Gte: now}})
	_ = extractBufTimestamp(&bufvalidate.TimestampRules{LessThan: &bufvalidate.TimestampRules_LtNow{LtNow: true}, GreaterThan: &bufvalidate.TimestampRules_GtNow{GtNow: true}})

	for _, fr := range []*bufvalidate.FieldRules{
		{Ignore: bufvalidate.Ignore_IGNORE_IF_ZERO_VALUE.Enum(), Type: &bufvalidate.FieldRules_Float{Float: &bufvalidate.FloatRules{}}},
		{Ignore: bufvalidate.Ignore_IGNORE_ALWAYS.Enum(), Type: &bufvalidate.FieldRules_Double{Double: &bufvalidate.DoubleRules{}}},
		{Type: &bufvalidate.FieldRules_Int32{Int32: &bufvalidate.Int32Rules{}}},
		{Type: &bufvalidate.FieldRules_Int64{Int64: &bufvalidate.Int64Rules{}}},
		{Type: &bufvalidate.FieldRules_Uint32{Uint32: &bufvalidate.UInt32Rules{}}},
		{Type: &bufvalidate.FieldRules_Uint64{Uint64: &bufvalidate.UInt64Rules{}}},
		{Type: &bufvalidate.FieldRules_Sint32{Sint32: &bufvalidate.SInt32Rules{}}},
		{Type: &bufvalidate.FieldRules_Sint64{Sint64: &bufvalidate.SInt64Rules{}}},
		{Type: &bufvalidate.FieldRules_Fixed32{Fixed32: &bufvalidate.Fixed32Rules{}}},
		{Type: &bufvalidate.FieldRules_Fixed64{Fixed64: &bufvalidate.Fixed64Rules{}}},
		{Type: &bufvalidate.FieldRules_Sfixed32{Sfixed32: &bufvalidate.SFixed32Rules{}}},
		{Type: &bufvalidate.FieldRules_Sfixed64{Sfixed64: &bufvalidate.SFixed64Rules{}}},
		{Type: &bufvalidate.FieldRules_Bool{Bool: &bufvalidate.BoolRules{Const: proto.Bool(true)}}},
		{Type: &bufvalidate.FieldRules_String_{String_: &bufvalidate.StringRules{}}},
		{Type: &bufvalidate.FieldRules_Bytes{Bytes: &bufvalidate.BytesRules{}}},
		{Type: &bufvalidate.FieldRules_Enum{Enum: &bufvalidate.EnumRules{DefinedOnly: proto.Bool(true)}}},
		{Type: &bufvalidate.FieldRules_Repeated{Repeated: &bufvalidate.RepeatedRules{MinItems: proto.Uint64(1)}}},
		{Type: &bufvalidate.FieldRules_Map{Map: &bufvalidate.MapRules{MinPairs: proto.Uint64(1)}}},
		{Type: &bufvalidate.FieldRules_Any{Any: &bufvalidate.AnyRules{In: []string{"x"}}}},
		{Type: &bufvalidate.FieldRules_Duration{Duration: &bufvalidate.DurationRules{}}},
		{Type: &bufvalidate.FieldRules_Timestamp{Timestamp: &bufvalidate.TimestampRules{}}},
		{Type: &bufvalidate.FieldRules_FieldMask{FieldMask: &bufvalidate.FieldMaskRules{Const: &fieldmaskpb.FieldMask{Paths: []string{"a"}}}}},
	} {
		_ = extractBufFieldRules(fr, nil)
	}

	// Exercise PGV extractors across all PGV types.
	for _, pr := range []*pgv.FieldRules{
		{Message: &pgv.MessageRules{Required: proto.Bool(true)}, Type: &pgv.FieldRules_Float{Float: &pgv.FloatRules{Gt: proto.Float32(0), IgnoreEmpty: proto.Bool(true)}}},
		{Message: &pgv.MessageRules{Skip: proto.Bool(true)}, Type: &pgv.FieldRules_Double{Double: &pgv.DoubleRules{Lte: proto.Float64(1), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Int32{Int32: &pgv.Int32Rules{Lt: proto.Int32(5), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Int64{Int64: &pgv.Int64Rules{Gte: proto.Int64(0), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Uint32{Uint32: &pgv.UInt32Rules{Gt: proto.Uint32(0), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Uint64{Uint64: &pgv.UInt64Rules{Lte: proto.Uint64(10), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Sint32{Sint32: &pgv.SInt32Rules{Const: proto.Int32(1), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Sint64{Sint64: &pgv.SInt64Rules{Const: proto.Int64(1), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Fixed32{Fixed32: &pgv.Fixed32Rules{Const: proto.Uint32(1), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Fixed64{Fixed64: &pgv.Fixed64Rules{Const: proto.Uint64(1), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Sfixed32{Sfixed32: &pgv.SFixed32Rules{Const: proto.Int32(1), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Sfixed64{Sfixed64: &pgv.SFixed64Rules{Const: proto.Int64(1), IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_Bool{Bool: &pgv.BoolRules{Const: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_Email{Email: true}, IgnoreEmpty: proto.Bool(true)}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_Ip{Ip: true}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_Ipv4{Ipv4: true}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_Ipv6{Ipv6: true}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_Uri{Uri: true}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_UriRef{UriRef: true}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_Address{Address: true}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_Uuid{Uuid: true}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_WellKnownRegex{WellKnownRegex: pgv.KnownRegex_HTTP_HEADER_NAME}}}},
		{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{WellKnown: &pgv.StringRules_WellKnownRegex{WellKnownRegex: pgv.KnownRegex_HTTP_HEADER_VALUE}}}},
		{Type: &pgv.FieldRules_Bytes{Bytes: &pgv.BytesRules{Const: []byte("x"), Prefix: []byte("x"), Suffix: []byte("x"), Contains: []byte("x"), IgnoreEmpty: proto.Bool(true), WellKnown: &pgv.BytesRules_Ip{Ip: true}}}},
		{Type: &pgv.FieldRules_Bytes{Bytes: &pgv.BytesRules{WellKnown: &pgv.BytesRules_Ipv4{Ipv4: true}}}},
		{Type: &pgv.FieldRules_Bytes{Bytes: &pgv.BytesRules{WellKnown: &pgv.BytesRules_Ipv6{Ipv6: true}}}},
		{Type: &pgv.FieldRules_Enum{Enum: &pgv.EnumRules{DefinedOnly: proto.Bool(true), In: []int32{1}}}},
		{Type: &pgv.FieldRules_Repeated{Repeated: &pgv.RepeatedRules{MinItems: proto.Uint64(1), Unique: proto.Bool(true), IgnoreEmpty: proto.Bool(true), Items: &pgv.FieldRules{Type: &pgv.FieldRules_Int32{Int32: &pgv.Int32Rules{Gt: proto.Int32(0)}}}}}},
		{Type: &pgv.FieldRules_Map{Map: &pgv.MapRules{MinPairs: proto.Uint64(1), NoSparse: proto.Bool(true), IgnoreEmpty: proto.Bool(true), Keys: &pgv.FieldRules{Type: &pgv.FieldRules_String_{String_: &pgv.StringRules{MinLen: proto.Uint64(1)}}}, Values: &pgv.FieldRules{Type: &pgv.FieldRules_Int32{Int32: &pgv.Int32Rules{Gt: proto.Int32(0)}}}}}},
		{Type: &pgv.FieldRules_Any{Any: &pgv.AnyRules{Required: proto.Bool(true), In: []string{"a"}}}},
		{Type: &pgv.FieldRules_Duration{Duration: &pgv.DurationRules{Required: proto.Bool(true), Const: dur1, Lt: dur10, Gt: dur1, Lte: dur10, Gte: dur1, In: []*durationpb.Duration{dur1}, NotIn: []*durationpb.Duration{dur10}}}},
		{Type: &pgv.FieldRules_Timestamp{Timestamp: &pgv.TimestampRules{Required: proto.Bool(true), Const: now, Lt: now, Lte: now, Gt: now, Gte: now, LtNow: proto.Bool(true), GtNow: proto.Bool(true), Within: dur10}}},
	} {
		_ = extractPGVFieldRules(pr)
	}

	// Exercise val.v1 well-known string & bytes branches.
	for _, wk := range []any{
		&valv1.StringRules_Hostname{Hostname: true},
		&valv1.StringRules_Ip{Ip: true},
		&valv1.StringRules_Ipv4{Ipv4: true},
		&valv1.StringRules_Ipv6{Ipv6: true},
		&valv1.StringRules_Uri{Uri: true},
		&valv1.StringRules_UriRef{UriRef: true},
		&valv1.StringRules_Address{Address: true},
		&valv1.StringRules_Uuid{Uuid: true},
		&valv1.StringRules_Tuuid{Tuuid: true},
		&valv1.StringRules_IpWithPrefixlen{IpWithPrefixlen: true},
		&valv1.StringRules_Ipv4WithPrefixlen{Ipv4WithPrefixlen: true},
		&valv1.StringRules_Ipv6WithPrefixlen{Ipv6WithPrefixlen: true},
		&valv1.StringRules_IpPrefix{IpPrefix: true},
		&valv1.StringRules_Ipv4Prefix{Ipv4Prefix: true},
		&valv1.StringRules_Ipv6Prefix{Ipv6Prefix: true},
		&valv1.StringRules_HostAndPort{HostAndPort: true},
		&valv1.StringRules_Ulid{Ulid: true},
		&valv1.StringRules_ProtobufFqn{ProtobufFqn: true},
		&valv1.StringRules_ProtobufDotFqn{ProtobufDotFqn: true},
		&valv1.StringRules_WellKnownRegex{WellKnownRegex: valv1.KnownRegex_KNOWN_REGEX_HTTP_HEADER_NAME},
		&valv1.StringRules_WellKnownRegex{WellKnownRegex: valv1.KnownRegex_KNOWN_REGEX_HTTP_HEADER_VALUE},
	} {
		sr := &valv1.StringRules{}
		switch x := wk.(type) {
		case *valv1.StringRules_Hostname:
			sr.WellKnown = x
		case *valv1.StringRules_Ip:
			sr.WellKnown = x
		case *valv1.StringRules_Ipv4:
			sr.WellKnown = x
		case *valv1.StringRules_Ipv6:
			sr.WellKnown = x
		case *valv1.StringRules_Uri:
			sr.WellKnown = x
		case *valv1.StringRules_UriRef:
			sr.WellKnown = x
		case *valv1.StringRules_Address:
			sr.WellKnown = x
		case *valv1.StringRules_Uuid:
			sr.WellKnown = x
		case *valv1.StringRules_Tuuid:
			sr.WellKnown = x
		case *valv1.StringRules_IpWithPrefixlen:
			sr.WellKnown = x
		case *valv1.StringRules_Ipv4WithPrefixlen:
			sr.WellKnown = x
		case *valv1.StringRules_Ipv6WithPrefixlen:
			sr.WellKnown = x
		case *valv1.StringRules_IpPrefix:
			sr.WellKnown = x
		case *valv1.StringRules_Ipv4Prefix:
			sr.WellKnown = x
		case *valv1.StringRules_Ipv6Prefix:
			sr.WellKnown = x
		case *valv1.StringRules_HostAndPort:
			sr.WellKnown = x
		case *valv1.StringRules_Ulid:
			sr.WellKnown = x
		case *valv1.StringRules_ProtobufFqn:
			sr.WellKnown = x
		case *valv1.StringRules_ProtobufDotFqn:
			sr.WellKnown = x
		case *valv1.StringRules_WellKnownRegex:
			sr.WellKnown = x
		}
		_ = extractValString(sr)
	}
	for _, br := range []*valv1.BytesRules{
		{WellKnown: &valv1.BytesRules_Ip{Ip: true}},
		{WellKnown: &valv1.BytesRules_Ipv4{Ipv4: true}},
		{WellKnown: &valv1.BytesRules_Ipv6{Ipv6: true}},
	} {
		_ = extractValBytes(br)
	}
	_ = extractValFieldRules(&valv1.FieldRules{Ignore: valv1.Ignore_IGNORE_IF_ZERO_VALUE.Enum(), Type: &valv1.FieldRules_Any{Any: &valv1.AnyRules{In: []string{"a"}}}})
	_ = extractValFieldRules(&valv1.FieldRules{Ignore: valv1.Ignore_IGNORE_ALWAYS.Enum(), Type: &valv1.FieldRules_Map{Map: &valv1.MapRules{MinPairs: proto.Uint64(1), Keys: &valv1.FieldRules{}, Values: &valv1.FieldRules{}}}})
	_ = extractValDuration(&valv1.DurationRules{Const: dur1, LessThan: &valv1.DurationRules_Lt{Lt: dur10}, GreaterThan: &valv1.DurationRules_Gte{Gte: dur1}, In: []*durationpb.Duration{dur1}, NotIn: []*durationpb.Duration{dur10}})
	_ = extractValTimestamp(&valv1.TimestampRules{Const: now, LessThan: &valv1.TimestampRules_Lt{Lt: now}, GreaterThan: &valv1.TimestampRules_Gt{Gt: now}, Within: dur10})
	_ = extractValTimestamp(&valv1.TimestampRules{LessThan: &valv1.TimestampRules_Lte{Lte: now}, GreaterThan: &valv1.TimestampRules_Gte{Gte: now}})
	_ = extractValTimestamp(&valv1.TimestampRules{LessThan: &valv1.TimestampRules_LtNow{LtNow: true}, GreaterThan: &valv1.TimestampRules_GtNow{GtNow: true}})
	_ = extractValFloat(&valv1.FloatRules{LessThan: &valv1.FloatRules_Lt{Lt: 5}, GreaterThan: &valv1.FloatRules_Gt{Gt: 0}})
	_ = extractValDouble(&valv1.DoubleRules{LessThan: &valv1.DoubleRules_Lt{Lt: 5}, GreaterThan: &valv1.DoubleRules_Gt{Gt: 0}})
	_ = extractValDouble(&valv1.DoubleRules{LessThan: &valv1.DoubleRules_Lte{Lte: 5}, GreaterThan: &valv1.DoubleRules_Gte{Gte: 0}})
	_ = extractValInt32("int32", &valv1.Int32Rules{LessThan: &valv1.Int32Rules_Lte{Lte: 5}, GreaterThan: &valv1.Int32Rules_Gte{Gte: 0}})
	_ = extractValInt64("int64", &valv1.Int64Rules{LessThan: &valv1.Int64Rules_Lt{Lt: 5}, GreaterThan: &valv1.Int64Rules_Gt{Gt: 0}})
	_ = extractValInt64("int64", &valv1.Int64Rules{LessThan: &valv1.Int64Rules_Lte{Lte: 5}, GreaterThan: &valv1.Int64Rules_Gte{Gte: 0}})
	_ = extractValUInt32("uint32", &valv1.UInt32Rules{LessThan: &valv1.UInt32Rules_Lt{Lt: 5}, GreaterThan: &valv1.UInt32Rules_Gt{Gt: 0}})
	_ = extractValUInt64("uint64", &valv1.UInt64Rules{LessThan: &valv1.UInt64Rules_Lt{Lt: 5}, GreaterThan: &valv1.UInt64Rules_Gt{Gt: 0}})
	_ = extractValSInt32("sint32", &valv1.SInt32Rules{LessThan: &valv1.SInt32Rules_Lt{Lt: 5}, GreaterThan: &valv1.SInt32Rules_Gt{Gt: 0}})
	_ = extractValSInt32("sint32", &valv1.SInt32Rules{LessThan: &valv1.SInt32Rules_Lte{Lte: 5}, GreaterThan: &valv1.SInt32Rules_Gte{Gte: 0}})
	_ = extractValSInt64("sint64", &valv1.SInt64Rules{LessThan: &valv1.SInt64Rules_Lt{Lt: 5}, GreaterThan: &valv1.SInt64Rules_Gt{Gt: 0}})
	_ = extractValSInt64("sint64", &valv1.SInt64Rules{LessThan: &valv1.SInt64Rules_Lte{Lte: 5}, GreaterThan: &valv1.SInt64Rules_Gte{Gte: 0}})
	_ = extractValFixed32("fixed32", &valv1.Fixed32Rules{LessThan: &valv1.Fixed32Rules_Lt{Lt: 5}, GreaterThan: &valv1.Fixed32Rules_Gt{Gt: 0}})
	_ = extractValFixed32("fixed32", &valv1.Fixed32Rules{LessThan: &valv1.Fixed32Rules_Lte{Lte: 5}, GreaterThan: &valv1.Fixed32Rules_Gte{Gte: 0}})
	_ = extractValFixed64("fixed64", &valv1.Fixed64Rules{LessThan: &valv1.Fixed64Rules_Lt{Lt: 5}, GreaterThan: &valv1.Fixed64Rules_Gt{Gt: 0}})
	_ = extractValFixed64("fixed64", &valv1.Fixed64Rules{LessThan: &valv1.Fixed64Rules_Lte{Lte: 5}, GreaterThan: &valv1.Fixed64Rules_Gte{Gte: 0}})
	_ = extractValSFixed32("sfixed32", &valv1.SFixed32Rules{LessThan: &valv1.SFixed32Rules_Lte{Lte: 5}, GreaterThan: &valv1.SFixed32Rules_Gte{Gte: 0}})
	_ = extractValSFixed64("sfixed64", &valv1.SFixed64Rules{LessThan: &valv1.SFixed64Rules_Lt{Lt: 5}, GreaterThan: &valv1.SFixed64Rules_Gt{Gt: 0}})
	_ = (&FieldRules{Required: true}).HasAnyRule()
	_ = (&FieldRules{Float: &NumericRules[float32]{}}).HasAnyRule()
	_, _ = mergeFieldRules("f.proto", "M", "x", nil, &FieldRules{String: &StringRules{Email: true}}, &FieldRules{String: &StringRules{UUID: true}})
	_, _ = mergeFieldRules("f.proto", "M", "x", &FieldRules{Code: "C", Contexts: []string{"a"}, SkipContexts: []string{"b"}, Shadow: true, SkippedFields: []string{"s"}, RuleCodes: map[string]string{"r": "C2"}, RuleMessages: map[string]string{"r": "m"}}, nil, &FieldRules{PGVCompat: true, String: &StringRules{Email: true}})

	// Exercise Expr.Type() methods on every IR AST node.
	et := ExprType{Kind: ExprKindBool}
	for _, ex := range []Expr{
		&LiteralExpr{ValType: et},
		&IdentExpr{ValType: et},
		&SelectExpr{ValType: et},
		&IndexExpr{ValType: et},
		&UnaryExpr{ValType: et},
		&BinaryExpr{ValType: et},
		&TernaryExpr{ValType: et},
		&CallExpr{ValType: et},
		&ListExpr{ValType: et},
		&MapExpr{ValType: et},
		&ComprehensionExpr{ValType: et},
	} {
		if ex.Type().Kind != ExprKindBool {
			t.Fatal("Expr.Type mismatch")
		}
	}

	// Exercise Diff on oneofs, CEL, repeated, map, bytes, enum, float/double/int64/uint32/uint64.
	u1, u5 := uint64(1), uint64(5)
	f1, f5 := float32(1), float32(5)
	d1, d5 := float64(1), float64(5)
	i1, i5 := int64(1), int64(5)
	uu1, uu5 := uint32(1), uint32(5)
	prevF := &File{Path: "p.proto", Messages: []*Message{{
		Name: "M", FullName: "p.M",
		Oneofs: []*Oneof{{Name: "o", Required: false, Code: "OLD_OO"}},
		CEL:    []*CELRule{{ID: "c1", Expression: "true"}},
		Fields: []*Field{
			{Name: "f1", Number: 1, Rules: &FieldRules{Float: &NumericRules[float32]{RulePrefix: "float", Gte: &f1, Lte: &f5}}},
			{Name: "f2", Number: 2, Rules: &FieldRules{Double: &NumericRules[float64]{RulePrefix: "double", Gt: &d1, Lt: &d5}}},
			{Name: "f3", Number: 3, Rules: &FieldRules{Int64: &NumericRules[int64]{RulePrefix: "int64", Gte: &i1}}},
			{Name: "f4", Number: 4, Rules: &FieldRules{UInt32: &NumericRules[uint32]{RulePrefix: "uint32", Lte: &uu5}}},
			{Name: "f5", Number: 5, Rules: &FieldRules{UInt64: &NumericRules[uint64]{RulePrefix: "uint64", Gte: &u1}}},
			{Name: "f6", Number: 6, Rules: &FieldRules{Bytes: &BytesRules{MinLen: &u1, MaxLen: &u5}}},
			{Name: "f7", Number: 7, Rules: &FieldRules{Enum: &EnumRules{DefinedOnly: false}}},
			{Name: "f8", Number: 8, Rules: &FieldRules{Repeated: &RepeatedRules{MinItems: &u1, MaxItems: &u5, Unique: false, Items: &FieldRules{String: &StringRules{MinLen: &u1}}}}},
			{Name: "f9", Number: 9, Rules: &FieldRules{Map: &MapRules{MinPairs: &u1, MaxPairs: &u5, Keys: &FieldRules{String: &StringRules{MinLen: &u1}}, Values: &FieldRules{Int32: &NumericRules[int32]{RulePrefix: "int32"}}}}},
		},
	}}}
	currF := &File{Path: "p.proto", Messages: []*Message{{
		Name: "M", FullName: "p.M",
		Oneofs: []*Oneof{{Name: "o", Required: true, Code: "NEW_OO"}},
		CEL:    []*CELRule{{ID: "c1", Expression: "false"}, {ID: "c2", Expression: "true"}},
		Fields: []*Field{
			{Name: "f1", Number: 1, Rules: &FieldRules{Float: &NumericRules[float32]{RulePrefix: "float", Gte: &f5, Lte: &f1, Finite: proto.Bool(true)}}},
			{Name: "f2", Number: 2, Rules: &FieldRules{Double: &NumericRules[float64]{RulePrefix: "double", Gt: &d5, Lt: &d1}}},
			{Name: "f3", Number: 3, Rules: &FieldRules{Int64: &NumericRules[int64]{RulePrefix: "int64", Gte: &i5}}},
			{Name: "f4", Number: 4, Rules: &FieldRules{UInt32: &NumericRules[uint32]{RulePrefix: "uint32", Lte: &uu1}}},
			{Name: "f5", Number: 5, Rules: &FieldRules{UInt64: &NumericRules[uint64]{RulePrefix: "uint64", Gte: &u5}}},
			{Name: "f6", Number: 6, Rules: &FieldRules{Bytes: &BytesRules{MinLen: &u5, MaxLen: &u1}}},
			{Name: "f7", Number: 7, Rules: &FieldRules{Enum: &EnumRules{DefinedOnly: true}}},
			{Name: "f8", Number: 8, Rules: &FieldRules{Repeated: &RepeatedRules{MinItems: &u5, MaxItems: &u1, Unique: true, Items: &FieldRules{String: &StringRules{MinLen: &u5}}}}},
			{Name: "f9", Number: 9, Rules: &FieldRules{Map: &MapRules{MinPairs: &u5, MaxPairs: &u1, Keys: &FieldRules{String: &StringRules{MinLen: &u5}}, Values: &FieldRules{Int32: &NumericRules[int32]{RulePrefix: "int32", Gt: proto.Int32(1)}}}}},
		},
	}}}
	if findings := Diff(prevF, currF); len(findings) < 15 {
		t.Fatalf("expected >=15 breaking findings, got %d", len(findings))
	} else if findings[0].String() == "" {
		t.Fatal("empty BreakingFinding.String()")
	}
}

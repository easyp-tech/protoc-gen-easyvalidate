package valir

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate"
)

func applyBufMessageRules(msg *Message, bm *bufvalidate.MessageRules) {
	if bm == nil {
		return
	}
	for _, rule := range bm.GetCel() {
		if rule == nil {
			continue
		}
		msg.CEL = append(msg.CEL, &CELRule{
			ID:         rule.GetId(),
			Message:    rule.GetMessage(),
			Expression: rule.GetExpression(),
		})
	}
	for _, expr := range bm.GetCelExpression() {
		msg.CEL = append(msg.CEL, &CELRule{
			ID:         expr,
			Expression: expr,
		})
	}
	for _, mo := range bm.GetOneof() {
		if mo == nil {
			continue
		}
		msg.MessageOneofs = append(msg.MessageOneofs, &MessageOneofRule{
			Fields:   append([]string(nil), mo.GetFields()...),
			Required: mo.GetRequired(),
			Dialect:  DialectBufValidate,
		})
	}
}

type bufTypeTarget struct {
	rulesMsg   proto.Message
	fieldNum   int32
	parentName string
}

func extractBufFieldRules(br *bufvalidate.FieldRules, resolver *protoregistry.Types) *FieldRules {
	if br == nil {
		return nil
	}
	rules := &FieldRules{
		Dialect:  DialectBufValidate,
		Required: br.GetRequired(),
		Ignore:   mapBufIgnore(br.GetIgnore()),
	}
	appendBufFieldCEL(rules, br)
	target := applyBufFieldTypeRules(rules, br.GetType(), resolver)
	if target.rulesMsg != nil && resolver != nil {
		rules.Predefined = extractPredefinedExtensions(target.rulesMsg, target.fieldNum, target.parentName, resolver)
	}

	return rules
}

func appendBufFieldCEL(rules *FieldRules, br *bufvalidate.FieldRules) {
	for idx, cel := range br.GetCel() {
		if cel == nil {
			continue
		}
		rules.CEL = append(rules.CEL, &CELRule{
			ID:           cel.GetId(),
			Message:      cel.GetMessage(),
			Expression:   cel.GetExpression(),
			RulePathSpec: fmt.Sprintf("cel[%d]", idx),
		})
	}
	for idx, expr := range br.GetCelExpression() {
		rules.CEL = append(rules.CEL, &CELRule{
			ID:           expr,
			Expression:   expr,
			RulePathSpec: fmt.Sprintf("cel_expression[%d]", idx),
		})
	}
}

func applyBufFieldTypeRules(rules *FieldRules, ruleType any, resolver *protoregistry.Types) bufTypeTarget {
	if target, ok := applyBufNumericTypeRules(rules, ruleType); ok {
		return target
	}

	return applyBufOtherTypeRules(rules, ruleType, resolver)
}

func applyBufNumericTypeRules(rules *FieldRules, ruleType any) (bufTypeTarget, bool) {
	switch typed := ruleType.(type) {
	case *bufvalidate.FieldRules_Float:
		rules.Float = extractBufFloat(typed.Float)

		return bufTypeTarget{typed.Float, 1, rulePrefixFloat}, true
	case *bufvalidate.FieldRules_Double:
		rules.Double = extractBufDouble(typed.Double)

		return bufTypeTarget{typed.Double, 2, rulePrefixDouble}, true
	case *bufvalidate.FieldRules_Int32:
		rules.Int32 = extractBufInt32("int32", typed.Int32)

		return bufTypeTarget{typed.Int32, 3, "int32"}, true
	case *bufvalidate.FieldRules_Int64:
		rules.Int64 = extractBufInt64("int64", typed.Int64)

		return bufTypeTarget{typed.Int64, 4, "int64"}, true
	case *bufvalidate.FieldRules_Uint32:
		rules.UInt32 = extractBufUInt32("uint32", typed.Uint32)

		return bufTypeTarget{typed.Uint32, 5, "uint32"}, true
	case *bufvalidate.FieldRules_Uint64:
		rules.UInt64 = extractBufUInt64("uint64", typed.Uint64)

		return bufTypeTarget{typed.Uint64, 6, "uint64"}, true
	case *bufvalidate.FieldRules_Sint32:
		rules.Int32 = extractBufSInt32("sint32", typed.Sint32)

		return bufTypeTarget{typed.Sint32, 7, "sint32"}, true
	case *bufvalidate.FieldRules_Sint64:
		rules.Int64 = extractBufSInt64("sint64", typed.Sint64)

		return bufTypeTarget{typed.Sint64, 8, "sint64"}, true
	case *bufvalidate.FieldRules_Fixed32:
		rules.UInt32 = extractBufFixed32("fixed32", typed.Fixed32)

		return bufTypeTarget{typed.Fixed32, 9, "fixed32"}, true
	case *bufvalidate.FieldRules_Fixed64:
		rules.UInt64 = extractBufFixed64("fixed64", typed.Fixed64)

		return bufTypeTarget{typed.Fixed64, 10, "fixed64"}, true
	case *bufvalidate.FieldRules_Sfixed32:
		rules.Int32 = extractBufSFixed32("sfixed32", typed.Sfixed32)

		return bufTypeTarget{typed.Sfixed32, 11, "sfixed32"}, true
	case *bufvalidate.FieldRules_Sfixed64:
		rules.Int64 = extractBufSFixed64("sfixed64", typed.Sfixed64)

		return bufTypeTarget{typed.Sfixed64, 12, "sfixed64"}, true
	default:
		return bufTypeTarget{}, false
	}
}

func applyBufOtherTypeRules(rules *FieldRules, ruleType any, resolver *protoregistry.Types) bufTypeTarget {
	switch typed := ruleType.(type) {
	case *bufvalidate.FieldRules_Bool:
		if typed.Bool != nil {
			rules.Bool = &BoolRules{Const: typed.Bool.Const}
		}

		return bufTypeTarget{typed.Bool, 13, "bool"}
	case *bufvalidate.FieldRules_String_:
		rules.String = extractBufString(typed.String_)

		return bufTypeTarget{typed.String_, 14, "string"}
	case *bufvalidate.FieldRules_Bytes:
		rules.Bytes = extractBufBytes(typed.Bytes)

		return bufTypeTarget{typed.Bytes, 15, "bytes"}
	case *bufvalidate.FieldRules_Enum:
		if typed.Enum != nil {
			rules.Enum = &EnumRules{
				Const:       typed.Enum.Const,
				DefinedOnly: typed.Enum.GetDefinedOnly(),
				In:          append([]int32(nil), typed.Enum.GetIn()...),
				NotIn:       append([]int32(nil), typed.Enum.GetNotIn()...),
			}
		}

		return bufTypeTarget{typed.Enum, 16, "enum"}
	case *bufvalidate.FieldRules_Repeated:
		if typed.Repeated != nil {
			rules.Repeated = &RepeatedRules{
				MinItems: typed.Repeated.MinItems,
				MaxItems: typed.Repeated.MaxItems,
				Unique:   typed.Repeated.GetUnique(),
				Items:    extractBufFieldRules(typed.Repeated.GetItems(), resolver),
			}
		}

		return bufTypeTarget{typed.Repeated, 18, "repeated"}
	case *bufvalidate.FieldRules_Map:
		if typed.Map != nil {
			rules.Map = &MapRules{
				MinPairs: typed.Map.MinPairs,
				MaxPairs: typed.Map.MaxPairs,
				Keys:     extractBufFieldRules(typed.Map.GetKeys(), resolver),
				Values:   extractBufFieldRules(typed.Map.GetValues(), resolver),
			}
		}

		return bufTypeTarget{typed.Map, 19, "map"}
	case *bufvalidate.FieldRules_Any:
		if typed.Any != nil {
			rules.Any = &AnyRules{
				In:    append([]string(nil), typed.Any.GetIn()...),
				NotIn: append([]string(nil), typed.Any.GetNotIn()...),
			}
		}

		return bufTypeTarget{typed.Any, 20, "any"}
	case *bufvalidate.FieldRules_Duration:
		rules.Duration = extractBufDuration(typed.Duration)

		return bufTypeTarget{typed.Duration, 21, "duration"}
	case *bufvalidate.FieldRules_Timestamp:
		rules.Timestamp = extractBufTimestamp(typed.Timestamp)

		return bufTypeTarget{typed.Timestamp, 22, "timestamp"}
	case *bufvalidate.FieldRules_FieldMask:
		rules.FieldMask = extractBufFieldMask(typed.FieldMask)

		return bufTypeTarget{typed.FieldMask, 28, "field_mask"}
	default:
		return bufTypeTarget{}
	}
}

func extractBufFieldMask(raw *bufvalidate.FieldMaskRules) *FieldMaskRules {
	if raw == nil {
		return nil
	}
	fm := &FieldMaskRules{
		In:    append([]string(nil), raw.GetIn()...),
		NotIn: append([]string(nil), raw.GetNotIn()...),
	}
	if raw.GetConst() != nil {
		fm.HasConst = true
		fm.Const = append([]string(nil), raw.GetConst().GetPaths()...)
	}

	return fm
}

func extractPredefinedExtensions(
	rulesMsg proto.Message,
	parentNum int32,
	parentName string,
	resolver *protoregistry.Types,
) []*PredefinedRuleRef {
	if rulesMsg == nil || !rulesMsg.ProtoReflect().IsValid() {
		return nil
	}
	var refs []*PredefinedRuleRef
	rulesMsg.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, val protoreflect.Value) bool {
		if ref := buildPredefinedRuleRef(fd, val, parentNum, parentName, resolver); ref != nil {
			refs = append(refs, ref)
		}

		return true
	})

	return refs
}

func buildPredefinedRuleRef(
	fd protoreflect.FieldDescriptor,
	val protoreflect.Value,
	parentNum int32,
	parentName string,
	resolver *protoregistry.Types,
) *PredefinedRuleRef {
	if !fd.IsExtension() {
		return nil
	}
	fopts, err := decodeOptions(fd.Options(), &descriptorpb.FieldOptions{}, resolver)
	if err != nil || !proto.HasExtension(fopts, bufvalidate.E_Predefined) {
		return nil
	}
	pr, ok := proto.GetExtension(fopts, bufvalidate.E_Predefined).(*bufvalidate.PredefinedRules)
	if !ok || pr == nil || len(pr.GetCel()) == 0 {
		return nil
	}
	ref := &PredefinedRuleRef{
		Extension:   fd,
		Value:       val,
		ParentField: parentNum,
		ParentName:  parentName,
	}
	for _, cel := range pr.GetCel() {
		if cel == nil {
			continue
		}
		ref.Rules = append(ref.Rules, &CELRule{
			ID:                  cel.GetId(),
			Message:             cel.GetMessage(),
			Expression:          cel.GetExpression(),
			FromPredefined:      true,
			PredefinedRuleValue: val.Interface(),
			RulePathSpec:        fmt.Sprintf("%s.[%s]", parentName, fd.FullName()),
			RulePath: []RulePathStep{
				{FieldNumber: parentNum, FieldName: parentName},
				{FieldNumber: int32(fd.Number()), FieldName: string(fd.FullName()), FieldType: int32(fd.Kind())},
			},
		})
	}

	return ref
}

func mapBufIgnore(ig bufvalidate.Ignore) IgnoreMode {
	switch ig {
	case bufvalidate.Ignore_IGNORE_IF_ZERO_VALUE:
		return IgnoreIfZeroValue
	case bufvalidate.Ignore_IGNORE_ALWAYS:
		return IgnoreAlways
	default:
		return IgnoreUnspecified
	}
}

func extractBufFloat(raw *bufvalidate.FloatRules) *NumericRules[float32] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[float32]{
		RulePrefix: rulePrefixFloat,
		Const:      raw.Const,
		Finite:     raw.Finite,
		In:         append([]float32(nil), raw.GetIn()...),
		NotIn:      append([]float32(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.FloatRules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.FloatRules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.FloatRules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.FloatRules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufDouble(raw *bufvalidate.DoubleRules) *NumericRules[float64] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[float64]{
		RulePrefix: rulePrefixDouble,
		Const:      raw.Const,
		Finite:     raw.Finite,
		In:         append([]float64(nil), raw.GetIn()...),
		NotIn:      append([]float64(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.DoubleRules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.DoubleRules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.DoubleRules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.DoubleRules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufInt32(prefix string, raw *bufvalidate.Int32Rules) *NumericRules[int32] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[int32]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]int32(nil), raw.GetIn()...),
		NotIn:      append([]int32(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.Int32Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.Int32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.Int32Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.Int32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufInt64(prefix string, raw *bufvalidate.Int64Rules) *NumericRules[int64] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[int64]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]int64(nil), raw.GetIn()...),
		NotIn:      append([]int64(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.Int64Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.Int64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.Int64Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.Int64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufUInt32(prefix string, raw *bufvalidate.UInt32Rules) *NumericRules[uint32] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[uint32]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]uint32(nil), raw.GetIn()...),
		NotIn:      append([]uint32(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.UInt32Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.UInt32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.UInt32Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.UInt32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufUInt64(prefix string, raw *bufvalidate.UInt64Rules) *NumericRules[uint64] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[uint64]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]uint64(nil), raw.GetIn()...),
		NotIn:      append([]uint64(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.UInt64Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.UInt64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.UInt64Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.UInt64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufSInt32(prefix string, raw *bufvalidate.SInt32Rules) *NumericRules[int32] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[int32]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]int32(nil), raw.GetIn()...),
		NotIn:      append([]int32(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.SInt32Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.SInt32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.SInt32Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.SInt32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufSInt64(prefix string, raw *bufvalidate.SInt64Rules) *NumericRules[int64] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[int64]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]int64(nil), raw.GetIn()...),
		NotIn:      append([]int64(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.SInt64Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.SInt64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.SInt64Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.SInt64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufFixed32(prefix string, raw *bufvalidate.Fixed32Rules) *NumericRules[uint32] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[uint32]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]uint32(nil), raw.GetIn()...),
		NotIn:      append([]uint32(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.Fixed32Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.Fixed32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.Fixed32Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.Fixed32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufFixed64(prefix string, raw *bufvalidate.Fixed64Rules) *NumericRules[uint64] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[uint64]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]uint64(nil), raw.GetIn()...),
		NotIn:      append([]uint64(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.Fixed64Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.Fixed64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.Fixed64Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.Fixed64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufSFixed32(prefix string, raw *bufvalidate.SFixed32Rules) *NumericRules[int32] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[int32]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]int32(nil), raw.GetIn()...),
		NotIn:      append([]int32(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.SFixed32Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.SFixed32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.SFixed32Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.SFixed32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufSFixed64(prefix string, raw *bufvalidate.SFixed64Rules) *NumericRules[int64] {
	if raw == nil {
		return nil
	}
	num := &NumericRules[int64]{
		RulePrefix: prefix,
		Const:      raw.Const,
		In:         append([]int64(nil), raw.GetIn()...),
		NotIn:      append([]int64(nil), raw.GetNotIn()...),
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.SFixed64Rules_Lt:
		num.Lt = &bound.Lt
	case *bufvalidate.SFixed64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.SFixed64Rules_Gt:
		num.Gt = &bound.Gt
	case *bufvalidate.SFixed64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractBufString(raw *bufvalidate.StringRules) *StringRules {
	if raw == nil {
		return nil
	}
	str := &StringRules{
		Const:       raw.Const,
		Len:         raw.Len,
		MinLen:      raw.MinLen,
		MaxLen:      raw.MaxLen,
		LenBytes:    raw.LenBytes,
		MinBytes:    raw.MinBytes,
		MaxBytes:    raw.MaxBytes,
		Pattern:     raw.Pattern,
		Prefix:      raw.Prefix,
		Suffix:      raw.Suffix,
		Contains:    raw.Contains,
		NotContains: raw.NotContains,
		In:          append([]string(nil), raw.GetIn()...),
		NotIn:       append([]string(nil), raw.GetNotIn()...),
		Strict:      raw.Strict,
	}
	applyBufStringWellKnown(str, raw.GetWellKnown())

	return str
}

func applyBufStringWellKnown(str *StringRules, wellKnown any) {
	switch wk := wellKnown.(type) {
	case *bufvalidate.StringRules_Email:
		str.Email = wk.Email
	case *bufvalidate.StringRules_Hostname:
		str.Hostname = wk.Hostname
	case *bufvalidate.StringRules_Ip:
		str.IP = wk.Ip
	case *bufvalidate.StringRules_Ipv4:
		str.IPv4 = wk.Ipv4
	case *bufvalidate.StringRules_Ipv6:
		str.IPv6 = wk.Ipv6
	case *bufvalidate.StringRules_Uri:
		str.URI = wk.Uri
	case *bufvalidate.StringRules_UriRef:
		str.URIRef = wk.UriRef
	case *bufvalidate.StringRules_Address:
		str.Address = wk.Address
	case *bufvalidate.StringRules_Uuid:
		str.UUID = wk.Uuid
	case *bufvalidate.StringRules_Tuuid:
		str.TUUID = wk.Tuuid
	case *bufvalidate.StringRules_IpWithPrefixlen:
		str.IPWithPrefixLen = wk.IpWithPrefixlen
	case *bufvalidate.StringRules_Ipv4WithPrefixlen:
		str.IPv4WithPrefixLn = wk.Ipv4WithPrefixlen
	case *bufvalidate.StringRules_Ipv6WithPrefixlen:
		str.IPv6WithPrefixLn = wk.Ipv6WithPrefixlen
	case *bufvalidate.StringRules_IpPrefix:
		str.IPPrefix = wk.IpPrefix
	case *bufvalidate.StringRules_Ipv4Prefix:
		str.IPv4Prefix = wk.Ipv4Prefix
	case *bufvalidate.StringRules_Ipv6Prefix:
		str.IPv6Prefix = wk.Ipv6Prefix
	case *bufvalidate.StringRules_HostAndPort:
		str.HostAndPort = wk.HostAndPort
	case *bufvalidate.StringRules_Ulid:
		str.ULID = wk.Ulid
	case *bufvalidate.StringRules_ProtobufFqn:
		str.ProtobufFQN = wk.ProtobufFqn
	case *bufvalidate.StringRules_ProtobufDotFqn:
		str.ProtobufDotFQN = wk.ProtobufDotFqn
	case *bufvalidate.StringRules_WellKnownRegex:
		switch wk.WellKnownRegex {
		case bufvalidate.KnownRegex_KNOWN_REGEX_UNSPECIFIED:
		case bufvalidate.KnownRegex_KNOWN_REGEX_HTTP_HEADER_NAME:
			str.WellKnownRegex = KnownRegexHTTPHeaderName
		case bufvalidate.KnownRegex_KNOWN_REGEX_HTTP_HEADER_VALUE:
			str.WellKnownRegex = KnownRegexHTTPHeaderValue
		}
	}
}

func extractBufBytes(raw *bufvalidate.BytesRules) *BytesRules {
	if raw == nil {
		return nil
	}
	out := &BytesRules{
		Len:     raw.Len,
		MinLen:  raw.MinLen,
		MaxLen:  raw.MaxLen,
		Pattern: raw.Pattern,
		In:      cloneByteSlices(raw.GetIn()),
		NotIn:   cloneByteSlices(raw.GetNotIn()),
	}
	if raw.Const != nil {
		out.HasConst = true
		out.Const = append([]byte(nil), raw.GetConst()...)
	}
	if raw.Prefix != nil {
		out.HasPrefix = true
		out.Prefix = append([]byte(nil), raw.GetPrefix()...)
	}
	if raw.Suffix != nil {
		out.HasSuffix = true
		out.Suffix = append([]byte(nil), raw.GetSuffix()...)
	}
	if raw.Contains != nil {
		out.HasContains = true
		out.Contains = append([]byte(nil), raw.GetContains()...)
	}
	switch wk := raw.GetWellKnown().(type) {
	case *bufvalidate.BytesRules_Ip:
		out.IP = wk.Ip
	case *bufvalidate.BytesRules_Ipv4:
		out.IPv4 = wk.Ipv4
	case *bufvalidate.BytesRules_Ipv6:
		out.IPv6 = wk.Ipv6
	case *bufvalidate.BytesRules_Uuid:
		out.UUID = wk.Uuid
	}

	return out
}

func extractBufDuration(raw *bufvalidate.DurationRules) *DurationRules {
	if raw == nil {
		return nil
	}
	dur := &DurationRules{}
	if raw.GetConst() != nil {
		dur.Const = new(raw.GetConst().AsDuration())
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.DurationRules_Lt:
		dur.Lt = new(bound.Lt.AsDuration())
	case *bufvalidate.DurationRules_Lte:
		dur.Lte = new(bound.Lte.AsDuration())
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.DurationRules_Gt:
		dur.Gt = new(bound.Gt.AsDuration())
	case *bufvalidate.DurationRules_Gte:
		dur.Gte = new(bound.Gte.AsDuration())
	}
	for _, item := range raw.GetIn() {
		dur.In = append(dur.In, item.AsDuration())
	}
	for _, item := range raw.GetNotIn() {
		dur.NotIn = append(dur.NotIn, item.AsDuration())
	}

	return dur
}

func extractBufTimestamp(raw *bufvalidate.TimestampRules) *TimestampRules {
	if raw == nil {
		return nil
	}
	ts := &TimestampRules{}
	if raw.GetConst() != nil {
		ts.Const = new(raw.GetConst().AsTime())
	}
	switch bound := raw.GetLessThan().(type) {
	case *bufvalidate.TimestampRules_Lt:
		ts.Lt = new(bound.Lt.AsTime())
	case *bufvalidate.TimestampRules_Lte:
		ts.Lte = new(bound.Lte.AsTime())
	case *bufvalidate.TimestampRules_LtNow:
		ts.LtNow = bound.LtNow
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *bufvalidate.TimestampRules_Gt:
		ts.Gt = new(bound.Gt.AsTime())
	case *bufvalidate.TimestampRules_Gte:
		ts.Gte = new(bound.Gte.AsTime())
	case *bufvalidate.TimestampRules_GtNow:
		ts.GtNow = bound.GtNow
	}
	if raw.GetWithin() != nil {
		ts.Within = new(raw.GetWithin().AsDuration())
	}

	return ts
}

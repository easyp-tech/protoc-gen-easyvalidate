package valir

import (
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate"
)

func applyBufMessageRules(m *Message, bm *bufvalidate.MessageRules) {
	if bm == nil {
		return
	}
	for _, r := range bm.GetCel() {
		if r == nil {
			continue
		}
		m.CEL = append(m.CEL, &CELRule{
			ID:         r.GetId(),
			Message:    r.GetMessage(),
			Expression: r.GetExpression(),
		})
	}
	for _, expr := range bm.GetCelExpression() {
		m.CEL = append(m.CEL, &CELRule{
			ID:         expr,
			Expression: expr,
		})
	}
	for _, mo := range bm.GetOneof() {
		if mo == nil {
			continue
		}
		m.MessageOneofs = append(m.MessageOneofs, &MessageOneofRule{
			Fields:   append([]string(nil), mo.GetFields()...),
			Required: mo.GetRequired(),
			Dialect:  DialectBufValidate,
		})
	}
}

func extractBufFieldRules(br *bufvalidate.FieldRules, resolver *protoregistry.Types) *FieldRules {
	if br == nil {
		return nil
	}
	r := &FieldRules{
		Dialect:  DialectBufValidate,
		Required: br.GetRequired(),
		Ignore:   mapBufIgnore(br.GetIgnore()),
	}
	for idx, c := range br.GetCel() {
		if c == nil {
			continue
		}
		r.CEL = append(r.CEL, &CELRule{
			ID:           c.GetId(),
			Message:      c.GetMessage(),
			Expression:   c.GetExpression(),
			RulePathSpec: fmt.Sprintf("cel[%d]", idx),
		})
	}
	for idx, expr := range br.GetCelExpression() {
		r.CEL = append(r.CEL, &CELRule{
			ID:           expr,
			Expression:   expr,
			RulePathSpec: fmt.Sprintf("cel_expression[%d]", idx),
		})
	}

	var typeRulesMsg proto.Message
	var parentFieldNum int32
	var parentFieldName string

	switch t := br.GetType().(type) {
	case *bufvalidate.FieldRules_Float:
		r.Float = extractBufFloat(t.Float)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Float, 1, "float"
	case *bufvalidate.FieldRules_Double:
		r.Double = extractBufDouble(t.Double)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Double, 2, "double"
	case *bufvalidate.FieldRules_Int32:
		r.Int32 = extractBufInt32("int32", t.Int32)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Int32, 3, "int32"
	case *bufvalidate.FieldRules_Int64:
		r.Int64 = extractBufInt64("int64", t.Int64)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Int64, 4, "int64"
	case *bufvalidate.FieldRules_Uint32:
		r.UInt32 = extractBufUInt32("uint32", t.Uint32)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Uint32, 5, "uint32"
	case *bufvalidate.FieldRules_Uint64:
		r.UInt64 = extractBufUInt64("uint64", t.Uint64)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Uint64, 6, "uint64"
	case *bufvalidate.FieldRules_Sint32:
		r.Int32 = extractBufSInt32("sint32", t.Sint32)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Sint32, 7, "sint32"
	case *bufvalidate.FieldRules_Sint64:
		r.Int64 = extractBufSInt64("sint64", t.Sint64)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Sint64, 8, "sint64"
	case *bufvalidate.FieldRules_Fixed32:
		r.UInt32 = extractBufFixed32("fixed32", t.Fixed32)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Fixed32, 9, "fixed32"
	case *bufvalidate.FieldRules_Fixed64:
		r.UInt64 = extractBufFixed64("fixed64", t.Fixed64)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Fixed64, 10, "fixed64"
	case *bufvalidate.FieldRules_Sfixed32:
		r.Int32 = extractBufSFixed32("sfixed32", t.Sfixed32)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Sfixed32, 11, "sfixed32"
	case *bufvalidate.FieldRules_Sfixed64:
		r.Int64 = extractBufSFixed64("sfixed64", t.Sfixed64)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Sfixed64, 12, "sfixed64"
	case *bufvalidate.FieldRules_Bool:
		if t.Bool != nil {
			r.Bool = &BoolRules{Const: t.Bool.Const}
		}
		typeRulesMsg, parentFieldNum, parentFieldName = t.Bool, 13, "bool"
	case *bufvalidate.FieldRules_String_:
		r.String = extractBufString(t.String_)
		typeRulesMsg, parentFieldNum, parentFieldName = t.String_, 14, "string"
	case *bufvalidate.FieldRules_Bytes:
		r.Bytes = extractBufBytes(t.Bytes)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Bytes, 15, "bytes"
	case *bufvalidate.FieldRules_Enum:
		if t.Enum != nil {
			r.Enum = &EnumRules{
				Const:       t.Enum.Const,
				DefinedOnly: t.Enum.GetDefinedOnly(),
				In:          append([]int32(nil), t.Enum.GetIn()...),
				NotIn:       append([]int32(nil), t.Enum.GetNotIn()...),
			}
		}
		typeRulesMsg, parentFieldNum, parentFieldName = t.Enum, 16, "enum"
	case *bufvalidate.FieldRules_Repeated:
		if t.Repeated != nil {
			r.Repeated = &RepeatedRules{
				MinItems: t.Repeated.MinItems,
				MaxItems: t.Repeated.MaxItems,
				Unique:   t.Repeated.GetUnique(),
				Items:    extractBufFieldRules(t.Repeated.GetItems(), resolver),
			}
		}
		typeRulesMsg, parentFieldNum, parentFieldName = t.Repeated, 18, "repeated"
	case *bufvalidate.FieldRules_Map:
		if t.Map != nil {
			r.Map = &MapRules{
				MinPairs: t.Map.MinPairs,
				MaxPairs: t.Map.MaxPairs,
				Keys:     extractBufFieldRules(t.Map.GetKeys(), resolver),
				Values:   extractBufFieldRules(t.Map.GetValues(), resolver),
			}
		}
		typeRulesMsg, parentFieldNum, parentFieldName = t.Map, 19, "map"
	case *bufvalidate.FieldRules_Any:
		if t.Any != nil {
			r.Any = &AnyRules{
				In:    append([]string(nil), t.Any.GetIn()...),
				NotIn: append([]string(nil), t.Any.GetNotIn()...),
			}
		}
		typeRulesMsg, parentFieldNum, parentFieldName = t.Any, 20, "any"
	case *bufvalidate.FieldRules_Duration:
		r.Duration = extractBufDuration(t.Duration)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Duration, 21, "duration"
	case *bufvalidate.FieldRules_Timestamp:
		r.Timestamp = extractBufTimestamp(t.Timestamp)
		typeRulesMsg, parentFieldNum, parentFieldName = t.Timestamp, 22, "timestamp"
	case *bufvalidate.FieldRules_FieldMask:
		if t.FieldMask != nil {
			fm := &FieldMaskRules{
				In:    append([]string(nil), t.FieldMask.GetIn()...),
				NotIn: append([]string(nil), t.FieldMask.GetNotIn()...),
			}
			if t.FieldMask.GetConst() != nil {
				fm.HasConst = true
				fm.Const = append([]string(nil), t.FieldMask.GetConst().GetPaths()...)
			}
			r.FieldMask = fm
		}
		typeRulesMsg, parentFieldNum, parentFieldName = t.FieldMask, 28, "field_mask"
	}

	if typeRulesMsg != nil && resolver != nil {
		r.Predefined = extractPredefinedExtensions(typeRulesMsg, parentFieldNum, parentFieldName, resolver)
	}
	return r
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
	rulesMsg.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if !fd.IsExtension() {
			return true
		}
		fopts, err := decodeOptions(fd.Options(), &descriptorpb.FieldOptions{}, resolver)
		if err != nil || !proto.HasExtension(fopts, bufvalidate.E_Predefined) {
			return true
		}
		pr, ok := proto.GetExtension(fopts, bufvalidate.E_Predefined).(*bufvalidate.PredefinedRules)
		if !ok || pr == nil || len(pr.GetCel()) == 0 {
			return true
		}
		ref := &PredefinedRuleRef{
			Extension:   fd,
			Value:       v,
			ParentField: parentNum,
			ParentName:  parentName,
		}
		for _, c := range pr.GetCel() {
			if c == nil {
				continue
			}
			ref.Rules = append(ref.Rules, &CELRule{
				ID:                  c.GetId(),
				Message:             c.GetMessage(),
				Expression:          c.GetExpression(),
				FromPredefined:      true,
				PredefinedRuleValue: v.Interface(),
				RulePathSpec:        fmt.Sprintf("%s.[%s]", parentName, fd.FullName()),
				RulePath: []RulePathStep{
					{FieldNumber: parentNum, FieldName: parentName},
					{FieldNumber: int32(fd.Number()), FieldName: string(fd.FullName()), FieldType: int32(fd.Kind())},
				},
			})
		}
		refs = append(refs, ref)
		return true
	})
	return refs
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

func extractBufFloat(v *bufvalidate.FloatRules) *NumericRules[float32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[float32]{RulePrefix: "float", Const: v.Const, Finite: v.Finite, In: append([]float32(nil), v.GetIn()...), NotIn: append([]float32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.FloatRules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.FloatRules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.FloatRules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.FloatRules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufDouble(v *bufvalidate.DoubleRules) *NumericRules[float64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[float64]{RulePrefix: "double", Const: v.Const, Finite: v.Finite, In: append([]float64(nil), v.GetIn()...), NotIn: append([]float64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.DoubleRules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.DoubleRules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.DoubleRules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.DoubleRules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufInt32(prefix string, v *bufvalidate.Int32Rules) *NumericRules[int32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int32]{RulePrefix: prefix, Const: v.Const, In: append([]int32(nil), v.GetIn()...), NotIn: append([]int32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.Int32Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.Int32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.Int32Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.Int32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufInt64(prefix string, v *bufvalidate.Int64Rules) *NumericRules[int64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int64]{RulePrefix: prefix, Const: v.Const, In: append([]int64(nil), v.GetIn()...), NotIn: append([]int64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.Int64Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.Int64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.Int64Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.Int64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufUInt32(prefix string, v *bufvalidate.UInt32Rules) *NumericRules[uint32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint32]{RulePrefix: prefix, Const: v.Const, In: append([]uint32(nil), v.GetIn()...), NotIn: append([]uint32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.UInt32Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.UInt32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.UInt32Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.UInt32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufUInt64(prefix string, v *bufvalidate.UInt64Rules) *NumericRules[uint64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint64]{RulePrefix: prefix, Const: v.Const, In: append([]uint64(nil), v.GetIn()...), NotIn: append([]uint64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.UInt64Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.UInt64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.UInt64Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.UInt64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufSInt32(prefix string, v *bufvalidate.SInt32Rules) *NumericRules[int32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int32]{RulePrefix: prefix, Const: v.Const, In: append([]int32(nil), v.GetIn()...), NotIn: append([]int32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.SInt32Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.SInt32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.SInt32Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.SInt32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufSInt64(prefix string, v *bufvalidate.SInt64Rules) *NumericRules[int64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int64]{RulePrefix: prefix, Const: v.Const, In: append([]int64(nil), v.GetIn()...), NotIn: append([]int64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.SInt64Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.SInt64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.SInt64Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.SInt64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufFixed32(prefix string, v *bufvalidate.Fixed32Rules) *NumericRules[uint32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint32]{RulePrefix: prefix, Const: v.Const, In: append([]uint32(nil), v.GetIn()...), NotIn: append([]uint32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.Fixed32Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.Fixed32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.Fixed32Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.Fixed32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufFixed64(prefix string, v *bufvalidate.Fixed64Rules) *NumericRules[uint64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint64]{RulePrefix: prefix, Const: v.Const, In: append([]uint64(nil), v.GetIn()...), NotIn: append([]uint64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.Fixed64Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.Fixed64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.Fixed64Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.Fixed64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufSFixed32(prefix string, v *bufvalidate.SFixed32Rules) *NumericRules[int32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int32]{RulePrefix: prefix, Const: v.Const, In: append([]int32(nil), v.GetIn()...), NotIn: append([]int32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.SFixed32Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.SFixed32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.SFixed32Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.SFixed32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufSFixed64(prefix string, v *bufvalidate.SFixed64Rules) *NumericRules[int64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int64]{RulePrefix: prefix, Const: v.Const, In: append([]int64(nil), v.GetIn()...), NotIn: append([]int64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.SFixed64Rules_Lt:
		n.Lt = &x.Lt
	case *bufvalidate.SFixed64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.SFixed64Rules_Gt:
		n.Gt = &x.Gt
	case *bufvalidate.SFixed64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractBufString(v *bufvalidate.StringRules) *StringRules {
	if v == nil {
		return nil
	}
	s := &StringRules{
		Const:       v.Const,
		Len:         v.Len,
		MinLen:      v.MinLen,
		MaxLen:      v.MaxLen,
		LenBytes:    v.LenBytes,
		MinBytes:    v.MinBytes,
		MaxBytes:    v.MaxBytes,
		Pattern:     v.Pattern,
		Prefix:      v.Prefix,
		Suffix:      v.Suffix,
		Contains:    v.Contains,
		NotContains: v.NotContains,
		In:          append([]string(nil), v.GetIn()...),
		NotIn:       append([]string(nil), v.GetNotIn()...),
		Strict:      v.Strict,
	}
	switch wk := v.GetWellKnown().(type) {
	case *bufvalidate.StringRules_Email:
		s.Email = wk.Email
	case *bufvalidate.StringRules_Hostname:
		s.Hostname = wk.Hostname
	case *bufvalidate.StringRules_Ip:
		s.IP = wk.Ip
	case *bufvalidate.StringRules_Ipv4:
		s.IPv4 = wk.Ipv4
	case *bufvalidate.StringRules_Ipv6:
		s.IPv6 = wk.Ipv6
	case *bufvalidate.StringRules_Uri:
		s.URI = wk.Uri
	case *bufvalidate.StringRules_UriRef:
		s.URIRef = wk.UriRef
	case *bufvalidate.StringRules_Address:
		s.Address = wk.Address
	case *bufvalidate.StringRules_Uuid:
		s.UUID = wk.Uuid
	case *bufvalidate.StringRules_Tuuid:
		s.TUUID = wk.Tuuid
	case *bufvalidate.StringRules_IpWithPrefixlen:
		s.IPWithPrefixLen = wk.IpWithPrefixlen
	case *bufvalidate.StringRules_Ipv4WithPrefixlen:
		s.IPv4WithPrefixLn = wk.Ipv4WithPrefixlen
	case *bufvalidate.StringRules_Ipv6WithPrefixlen:
		s.IPv6WithPrefixLn = wk.Ipv6WithPrefixlen
	case *bufvalidate.StringRules_IpPrefix:
		s.IPPrefix = wk.IpPrefix
	case *bufvalidate.StringRules_Ipv4Prefix:
		s.IPv4Prefix = wk.Ipv4Prefix
	case *bufvalidate.StringRules_Ipv6Prefix:
		s.IPv6Prefix = wk.Ipv6Prefix
	case *bufvalidate.StringRules_HostAndPort:
		s.HostAndPort = wk.HostAndPort
	case *bufvalidate.StringRules_Ulid:
		s.ULID = wk.Ulid
	case *bufvalidate.StringRules_ProtobufFqn:
		s.ProtobufFQN = wk.ProtobufFqn
	case *bufvalidate.StringRules_ProtobufDotFqn:
		s.ProtobufDotFQN = wk.ProtobufDotFqn
	case *bufvalidate.StringRules_WellKnownRegex:
		switch wk.WellKnownRegex {
		case bufvalidate.KnownRegex_KNOWN_REGEX_HTTP_HEADER_NAME:
			s.WellKnownRegex = KnownRegexHTTPHeaderName
		case bufvalidate.KnownRegex_KNOWN_REGEX_HTTP_HEADER_VALUE:
			s.WellKnownRegex = KnownRegexHTTPHeaderValue
		}
	}
	return s
}

func extractBufBytes(v *bufvalidate.BytesRules) *BytesRules {
	if v == nil {
		return nil
	}
	b := &BytesRules{
		Len:     v.Len,
		MinLen:  v.MinLen,
		MaxLen:  v.MaxLen,
		Pattern: v.Pattern,
		In:      cloneByteSlices(v.GetIn()),
		NotIn:   cloneByteSlices(v.GetNotIn()),
	}
	if v.Const != nil {
		b.HasConst = true
		b.Const = append([]byte(nil), v.Const...)
	}
	if v.Prefix != nil {
		b.HasPrefix = true
		b.Prefix = append([]byte(nil), v.Prefix...)
	}
	if v.Suffix != nil {
		b.HasSuffix = true
		b.Suffix = append([]byte(nil), v.Suffix...)
	}
	if v.Contains != nil {
		b.HasContains = true
		b.Contains = append([]byte(nil), v.Contains...)
	}
	switch wk := v.GetWellKnown().(type) {
	case *bufvalidate.BytesRules_Ip:
		b.IP = wk.Ip
	case *bufvalidate.BytesRules_Ipv4:
		b.IPv4 = wk.Ipv4
	case *bufvalidate.BytesRules_Ipv6:
		b.IPv6 = wk.Ipv6
	case *bufvalidate.BytesRules_Uuid:
		b.UUID = wk.Uuid
	}
	return b
}

func extractBufDuration(v *bufvalidate.DurationRules) *DurationRules {
	if v == nil {
		return nil
	}
	d := &DurationRules{}
	if v.GetConst() != nil {
		d.Const = ptrDuration(v.GetConst().AsDuration())
	}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.DurationRules_Lt:
		d.Lt = ptrDuration(x.Lt.AsDuration())
	case *bufvalidate.DurationRules_Lte:
		d.Lte = ptrDuration(x.Lte.AsDuration())
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.DurationRules_Gt:
		d.Gt = ptrDuration(x.Gt.AsDuration())
	case *bufvalidate.DurationRules_Gte:
		d.Gte = ptrDuration(x.Gte.AsDuration())
	}
	for _, item := range v.GetIn() {
		d.In = append(d.In, item.AsDuration())
	}
	for _, item := range v.GetNotIn() {
		d.NotIn = append(d.NotIn, item.AsDuration())
	}
	return d
}

func extractBufTimestamp(v *bufvalidate.TimestampRules) *TimestampRules {
	if v == nil {
		return nil
	}
	ts := &TimestampRules{}
	if v.GetConst() != nil {
		ts.Const = ptrTime(v.GetConst().AsTime())
	}
	switch x := v.GetLessThan().(type) {
	case *bufvalidate.TimestampRules_Lt:
		ts.Lt = ptrTime(x.Lt.AsTime())
	case *bufvalidate.TimestampRules_Lte:
		ts.Lte = ptrTime(x.Lte.AsTime())
	case *bufvalidate.TimestampRules_LtNow:
		ts.LtNow = x.LtNow
	}
	switch x := v.GetGreaterThan().(type) {
	case *bufvalidate.TimestampRules_Gt:
		ts.Gt = ptrTime(x.Gt.AsTime())
	case *bufvalidate.TimestampRules_Gte:
		ts.Gte = ptrTime(x.Gte.AsTime())
	case *bufvalidate.TimestampRules_GtNow:
		ts.GtNow = x.GtNow
	}
	if v.GetWithin() != nil {
		ts.Within = ptrDuration(v.GetWithin().AsDuration())
	}
	return ts
}

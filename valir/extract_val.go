package valir

import (
	"fmt"
	"maps"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/valv1"
)

func applyValMessageRules(msg *Message, vm *valv1.MessageRules) {
	if vm == nil {
		return
	}
	if vm.FieldMaskField != nil && vm.GetFieldMaskField() != "" {
		msg.FieldMaskField = vm.GetFieldMaskField()
	}
	if len(vm.GetDefaultContexts()) > 0 {
		msg.DefaultContexts = append([]string(nil), vm.GetDefaultContexts()...)
	}
	appendValMessageCEL(msg, vm)
	appendValMessageOneofs(msg, vm.GetOneof())
	appendValNestedRules(msg, vm.GetNested())
}

func appendValMessageCEL(msg *Message, vm *valv1.MessageRules) {
	for _, rule := range vm.GetCel() {
		if rule == nil {
			continue
		}
		celRule := &CELRule{
			ID:           rule.GetId(),
			Message:      rule.GetMessage(),
			Expression:   rule.GetExpression(),
			Contexts:     append([]string(nil), rule.GetContexts()...),
			SkipContexts: append([]string(nil), rule.GetSkipContexts()...),
			Shadow:       rule.GetShadow(),
		}
		if rule.Code != nil && rule.GetCode() != "" {
			celRule.Code = rule.GetCode()
			celRule.CustomCode = true
		}
		msg.CEL = append(msg.CEL, celRule)
	}
	for _, expr := range vm.GetCelExpression() {
		msg.CEL = append(msg.CEL, &CELRule{
			ID:         expr,
			Expression: expr,
		})
	}
}

func appendValMessageOneofs(msg *Message, oneofs []*valv1.MessageOneofRule) {
	for _, mo := range oneofs {
		if mo == nil {
			continue
		}
		msg.MessageOneofs = append(msg.MessageOneofs, &MessageOneofRule{
			Fields:       append([]string(nil), mo.GetFields()...),
			Required:     mo.GetRequired(),
			Code:         mo.GetCode(),
			ErrorMessage: mo.GetErrorMessage(),
			Dialect:      DialectValV1,
		})
	}
}

func appendValNestedRules(msg *Message, nested []*valv1.NestedFieldRule) {
	for _, nr := range nested {
		if nr == nil || nr.GetPath() == "" || nr.GetRules() == nil {
			continue
		}
		msg.NestedRules = append(msg.NestedRules, &NestedFieldRule{
			Path:  nr.GetPath(),
			Rules: extractValFieldRules(nr.GetRules()),
		})
	}
}

func extractValFieldRules(vr *valv1.FieldRules) *FieldRules {
	if vr == nil {
		return nil
	}
	rules := &FieldRules{
		Dialect:       DialectValV1,
		Required:      vr.GetRequired(),
		Ignore:        mapValIgnore(vr.GetIgnore()),
		Code:          vr.GetCode(),
		ErrorMessage:  vr.GetErrorMessage(),
		SkippedFields: append([]string(nil), vr.GetSkippedFields()...),
		Contexts:      append([]string(nil), vr.GetContexts()...),
		SkipContexts:  append([]string(nil), vr.GetSkipContexts()...),
		Shadow:        vr.GetShadow(),
	}
	if len(vr.GetRuleCodes()) > 0 {
		rules.RuleCodes = make(map[string]string, len(vr.GetRuleCodes()))
		maps.Copy(rules.RuleCodes, vr.GetRuleCodes())
	}
	if len(vr.GetRuleMessages()) > 0 {
		rules.RuleMessages = make(map[string]string, len(vr.GetRuleMessages()))
		maps.Copy(rules.RuleMessages, vr.GetRuleMessages())
	}
	appendValFieldCEL(rules, vr)
	applyValFieldTypeRules(rules, vr.GetType())

	return rules
}

func appendValFieldCEL(rules *FieldRules, vr *valv1.FieldRules) {
	for idx, cel := range vr.GetCel() {
		if cel == nil {
			continue
		}
		celRule := &CELRule{
			ID:           cel.GetId(),
			Message:      cel.GetMessage(),
			Expression:   cel.GetExpression(),
			Contexts:     append([]string(nil), cel.GetContexts()...),
			SkipContexts: append([]string(nil), cel.GetSkipContexts()...),
			Shadow:       cel.GetShadow(),
			RulePathSpec: fmt.Sprintf("cel[%d]", idx),
		}
		if cel.Code != nil && cel.GetCode() != "" {
			celRule.Code = cel.GetCode()
			celRule.CustomCode = true
		}
		rules.CEL = append(rules.CEL, celRule)
	}
	for idx, expr := range vr.GetCelExpression() {
		rules.CEL = append(rules.CEL, &CELRule{
			ID:           expr,
			Expression:   expr,
			RulePathSpec: fmt.Sprintf("cel_expression[%d]", idx),
		})
	}
}

func applyValFieldTypeRules(rules *FieldRules, ruleType any) {
	if applyValNumericTypeRules(rules, ruleType) {
		return
	}
	applyValOtherTypeRules(rules, ruleType)
}

func applyValNumericTypeRules(rules *FieldRules, ruleType any) bool {
	switch typed := ruleType.(type) {
	case *valv1.FieldRules_Float:
		rules.Float = extractValFloat(typed.Float)
	case *valv1.FieldRules_Double:
		rules.Double = extractValDouble(typed.Double)
	case *valv1.FieldRules_Int32:
		rules.Int32 = extractValInt32("int32", typed.Int32)
	case *valv1.FieldRules_Int64:
		rules.Int64 = extractValInt64("int64", typed.Int64)
	case *valv1.FieldRules_Uint32:
		rules.UInt32 = extractValUInt32("uint32", typed.Uint32)
	case *valv1.FieldRules_Uint64:
		rules.UInt64 = extractValUInt64("uint64", typed.Uint64)
	case *valv1.FieldRules_Sint32:
		rules.Int32 = extractValSInt32("sint32", typed.Sint32)
	case *valv1.FieldRules_Sint64:
		rules.Int64 = extractValSInt64("sint64", typed.Sint64)
	case *valv1.FieldRules_Fixed32:
		rules.UInt32 = extractValFixed32("fixed32", typed.Fixed32)
	case *valv1.FieldRules_Fixed64:
		rules.UInt64 = extractValFixed64("fixed64", typed.Fixed64)
	case *valv1.FieldRules_Sfixed32:
		rules.Int32 = extractValSFixed32("sfixed32", typed.Sfixed32)
	case *valv1.FieldRules_Sfixed64:
		rules.Int64 = extractValSFixed64("sfixed64", typed.Sfixed64)
	default:
		return false
	}

	return true
}

func applyValOtherTypeRules(rules *FieldRules, ruleType any) {
	switch typed := ruleType.(type) {
	case *valv1.FieldRules_Bool:
		if typed.Bool != nil {
			rules.Bool = &BoolRules{Const: typed.Bool.Const}
		}
	case *valv1.FieldRules_String_:
		rules.String = extractValString(typed.String_)
	case *valv1.FieldRules_Bytes:
		rules.Bytes = extractValBytes(typed.Bytes)
	case *valv1.FieldRules_Enum:
		if typed.Enum != nil {
			rules.Enum = &EnumRules{
				Const:       typed.Enum.Const,
				DefinedOnly: typed.Enum.GetDefinedOnly(),
				In:          append([]int32(nil), typed.Enum.GetIn()...),
				NotIn:       append([]int32(nil), typed.Enum.GetNotIn()...),
			}
		}
	case *valv1.FieldRules_Repeated:
		if typed.Repeated != nil {
			rules.Repeated = &RepeatedRules{
				MinItems: typed.Repeated.MinItems,
				MaxItems: typed.Repeated.MaxItems,
				Unique:   typed.Repeated.GetUnique(),
				Items:    extractValFieldRules(typed.Repeated.GetItems()),
			}
		}
	case *valv1.FieldRules_Map:
		if typed.Map != nil {
			rules.Map = &MapRules{
				MinPairs: typed.Map.MinPairs,
				MaxPairs: typed.Map.MaxPairs,
				Keys:     extractValFieldRules(typed.Map.GetKeys()),
				Values:   extractValFieldRules(typed.Map.GetValues()),
			}
		}
	case *valv1.FieldRules_Any:
		if typed.Any != nil {
			rules.Any = &AnyRules{
				In:    append([]string(nil), typed.Any.GetIn()...),
				NotIn: append([]string(nil), typed.Any.GetNotIn()...),
			}
		}
	case *valv1.FieldRules_Duration:
		rules.Duration = extractValDuration(typed.Duration)
	case *valv1.FieldRules_Timestamp:
		rules.Timestamp = extractValTimestamp(typed.Timestamp)
	case *valv1.FieldRules_FieldMask:
		rules.FieldMask = extractValFieldMask(typed.FieldMask)
	}
}

func extractValFieldMask(raw *valv1.FieldMaskRules) *FieldMaskRules {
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

func mapValIgnore(ig valv1.Ignore) IgnoreMode {
	switch ig {
	case valv1.Ignore_IGNORE_IF_ZERO_VALUE:
		return IgnoreIfZeroValue
	case valv1.Ignore_IGNORE_ALWAYS:
		return IgnoreAlways
	default:
		return IgnoreUnspecified
	}
}

func extractValFloat(raw *valv1.FloatRules) *NumericRules[float32] {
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
	case *valv1.FloatRules_Lt:
		num.Lt = &bound.Lt
	case *valv1.FloatRules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.FloatRules_Gt:
		num.Gt = &bound.Gt
	case *valv1.FloatRules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValDouble(raw *valv1.DoubleRules) *NumericRules[float64] {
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
	case *valv1.DoubleRules_Lt:
		num.Lt = &bound.Lt
	case *valv1.DoubleRules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.DoubleRules_Gt:
		num.Gt = &bound.Gt
	case *valv1.DoubleRules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValInt32(prefix string, raw *valv1.Int32Rules) *NumericRules[int32] {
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
	case *valv1.Int32Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.Int32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.Int32Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.Int32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValInt64(prefix string, raw *valv1.Int64Rules) *NumericRules[int64] {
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
	case *valv1.Int64Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.Int64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.Int64Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.Int64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValUInt32(prefix string, raw *valv1.UInt32Rules) *NumericRules[uint32] {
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
	case *valv1.UInt32Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.UInt32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.UInt32Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.UInt32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValUInt64(prefix string, raw *valv1.UInt64Rules) *NumericRules[uint64] {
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
	case *valv1.UInt64Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.UInt64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.UInt64Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.UInt64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValSInt32(prefix string, raw *valv1.SInt32Rules) *NumericRules[int32] {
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
	case *valv1.SInt32Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.SInt32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.SInt32Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.SInt32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValSInt64(prefix string, raw *valv1.SInt64Rules) *NumericRules[int64] {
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
	case *valv1.SInt64Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.SInt64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.SInt64Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.SInt64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValFixed32(prefix string, raw *valv1.Fixed32Rules) *NumericRules[uint32] {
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
	case *valv1.Fixed32Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.Fixed32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.Fixed32Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.Fixed32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValFixed64(prefix string, raw *valv1.Fixed64Rules) *NumericRules[uint64] {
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
	case *valv1.Fixed64Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.Fixed64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.Fixed64Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.Fixed64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValSFixed32(prefix string, raw *valv1.SFixed32Rules) *NumericRules[int32] {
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
	case *valv1.SFixed32Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.SFixed32Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.SFixed32Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.SFixed32Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValSFixed64(prefix string, raw *valv1.SFixed64Rules) *NumericRules[int64] {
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
	case *valv1.SFixed64Rules_Lt:
		num.Lt = &bound.Lt
	case *valv1.SFixed64Rules_Lte:
		num.Lte = &bound.Lte
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.SFixed64Rules_Gt:
		num.Gt = &bound.Gt
	case *valv1.SFixed64Rules_Gte:
		num.Gte = &bound.Gte
	}

	return num
}

func extractValString(raw *valv1.StringRules) *StringRules {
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
	applyValStringWellKnown(str, raw.GetWellKnown())

	return str
}

func applyValStringWellKnown(str *StringRules, wellKnown any) {
	switch wk := wellKnown.(type) {
	case *valv1.StringRules_Email:
		str.Email = wk.Email
	case *valv1.StringRules_Hostname:
		str.Hostname = wk.Hostname
	case *valv1.StringRules_Ip:
		str.IP = wk.Ip
	case *valv1.StringRules_Ipv4:
		str.IPv4 = wk.Ipv4
	case *valv1.StringRules_Ipv6:
		str.IPv6 = wk.Ipv6
	case *valv1.StringRules_Uri:
		str.URI = wk.Uri
	case *valv1.StringRules_UriRef:
		str.URIRef = wk.UriRef
	case *valv1.StringRules_Address:
		str.Address = wk.Address
	case *valv1.StringRules_Uuid:
		str.UUID = wk.Uuid
	case *valv1.StringRules_Tuuid:
		str.TUUID = wk.Tuuid
	case *valv1.StringRules_IpWithPrefixlen:
		str.IPWithPrefixLen = wk.IpWithPrefixlen
	case *valv1.StringRules_Ipv4WithPrefixlen:
		str.IPv4WithPrefixLn = wk.Ipv4WithPrefixlen
	case *valv1.StringRules_Ipv6WithPrefixlen:
		str.IPv6WithPrefixLn = wk.Ipv6WithPrefixlen
	case *valv1.StringRules_IpPrefix:
		str.IPPrefix = wk.IpPrefix
	case *valv1.StringRules_Ipv4Prefix:
		str.IPv4Prefix = wk.Ipv4Prefix
	case *valv1.StringRules_Ipv6Prefix:
		str.IPv6Prefix = wk.Ipv6Prefix
	case *valv1.StringRules_HostAndPort:
		str.HostAndPort = wk.HostAndPort
	case *valv1.StringRules_Ulid:
		str.ULID = wk.Ulid
	case *valv1.StringRules_ProtobufFqn:
		str.ProtobufFQN = wk.ProtobufFqn
	case *valv1.StringRules_ProtobufDotFqn:
		str.ProtobufDotFQN = wk.ProtobufDotFqn
	case *valv1.StringRules_WellKnownRegex:
		switch wk.WellKnownRegex {
		case valv1.KnownRegex_KNOWN_REGEX_UNSPECIFIED:
		case valv1.KnownRegex_KNOWN_REGEX_HTTP_HEADER_NAME:
			str.WellKnownRegex = KnownRegexHTTPHeaderName
		case valv1.KnownRegex_KNOWN_REGEX_HTTP_HEADER_VALUE:
			str.WellKnownRegex = KnownRegexHTTPHeaderValue
		}
	}
}

func extractValBytes(raw *valv1.BytesRules) *BytesRules {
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
	case *valv1.BytesRules_Ip:
		out.IP = wk.Ip
	case *valv1.BytesRules_Ipv4:
		out.IPv4 = wk.Ipv4
	case *valv1.BytesRules_Ipv6:
		out.IPv6 = wk.Ipv6
	case *valv1.BytesRules_Uuid:
		out.UUID = wk.Uuid
	}

	return out
}

func extractValDuration(raw *valv1.DurationRules) *DurationRules {
	if raw == nil {
		return nil
	}
	dur := &DurationRules{}
	if raw.GetConst() != nil {
		dur.Const = new(raw.GetConst().AsDuration())
	}
	switch bound := raw.GetLessThan().(type) {
	case *valv1.DurationRules_Lt:
		dur.Lt = new(bound.Lt.AsDuration())
	case *valv1.DurationRules_Lte:
		dur.Lte = new(bound.Lte.AsDuration())
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.DurationRules_Gt:
		dur.Gt = new(bound.Gt.AsDuration())
	case *valv1.DurationRules_Gte:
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

func extractValTimestamp(raw *valv1.TimestampRules) *TimestampRules {
	if raw == nil {
		return nil
	}
	ts := &TimestampRules{}
	if raw.GetConst() != nil {
		ts.Const = new(raw.GetConst().AsTime())
	}
	switch bound := raw.GetLessThan().(type) {
	case *valv1.TimestampRules_Lt:
		ts.Lt = new(bound.Lt.AsTime())
	case *valv1.TimestampRules_Lte:
		ts.Lte = new(bound.Lte.AsTime())
	case *valv1.TimestampRules_LtNow:
		ts.LtNow = bound.LtNow
	}
	switch bound := raw.GetGreaterThan().(type) {
	case *valv1.TimestampRules_Gt:
		ts.Gt = new(bound.Gt.AsTime())
	case *valv1.TimestampRules_Gte:
		ts.Gte = new(bound.Gte.AsTime())
	case *valv1.TimestampRules_GtNow:
		ts.GtNow = bound.GtNow
	}
	if raw.GetWithin() != nil {
		ts.Within = new(raw.GetWithin().AsDuration())
	}

	return ts
}

func cloneByteSlices(input [][]byte) [][]byte {
	if len(input) == 0 {
		return nil
	}
	out := make([][]byte, len(input))
	for idx, item := range input {
		out[idx] = append([]byte(nil), item...)
	}

	return out
}

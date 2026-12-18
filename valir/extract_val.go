package valir

import (
	"fmt"
	"maps"
	"time"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir/valv1"
)

func applyValMessageRules(m *Message, vm *valv1.MessageRules) {
	if vm == nil {
		return
	}
	if vm.FieldMaskField != nil && *vm.FieldMaskField != "" {
		m.FieldMaskField = *vm.FieldMaskField
	}
	if len(vm.GetDefaultContexts()) > 0 {
		m.DefaultContexts = append([]string(nil), vm.GetDefaultContexts()...)
	}
	for _, r := range vm.GetCel() {
		if r == nil {
			continue
		}
		cr := &CELRule{
			ID:           r.GetId(),
			Message:      r.GetMessage(),
			Expression:   r.GetExpression(),
			Contexts:     append([]string(nil), r.GetContexts()...),
			SkipContexts: append([]string(nil), r.GetSkipContexts()...),
			Shadow:       r.GetShadow(),
		}
		if r.Code != nil && *r.Code != "" {
			cr.Code = *r.Code
			cr.CustomCode = true
		}
		m.CEL = append(m.CEL, cr)
	}
	for _, expr := range vm.GetCelExpression() {
		m.CEL = append(m.CEL, &CELRule{
			ID:         expr,
			Expression: expr,
		})
	}
	for _, mo := range vm.GetOneof() {
		if mo == nil {
			continue
		}
		m.MessageOneofs = append(m.MessageOneofs, &MessageOneofRule{
			Fields:       append([]string(nil), mo.GetFields()...),
			Required:     mo.GetRequired(),
			Code:         mo.GetCode(),
			ErrorMessage: mo.GetErrorMessage(),
			Dialect:      DialectValV1,
		})
	}
	for _, nr := range vm.GetNested() {
		if nr == nil || nr.GetPath() == "" || nr.GetRules() == nil {
			continue
		}
		m.NestedRules = append(m.NestedRules, &NestedFieldRule{
			Path:  nr.GetPath(),
			Rules: extractValFieldRules(nr.GetRules()),
		})
	}
}

func extractValFieldRules(vr *valv1.FieldRules) *FieldRules {
	if vr == nil {
		return nil
	}
	r := &FieldRules{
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
		r.RuleCodes = make(map[string]string, len(vr.GetRuleCodes()))
		maps.Copy(r.RuleCodes, vr.GetRuleCodes())
	}
	if len(vr.GetRuleMessages()) > 0 {
		r.RuleMessages = make(map[string]string, len(vr.GetRuleMessages()))
		maps.Copy(r.RuleMessages, vr.GetRuleMessages())
	}
	for idx, c := range vr.GetCel() {
		if c == nil {
			continue
		}
		cr := &CELRule{
			ID:           c.GetId(),
			Message:      c.GetMessage(),
			Expression:   c.GetExpression(),
			Contexts:     append([]string(nil), c.GetContexts()...),
			SkipContexts: append([]string(nil), c.GetSkipContexts()...),
			Shadow:       c.GetShadow(),
			RulePathSpec: fmt.Sprintf("cel[%d]", idx),
		}
		if c.Code != nil && *c.Code != "" {
			cr.Code = *c.Code
			cr.CustomCode = true
		}
		r.CEL = append(r.CEL, cr)
	}
	for idx, expr := range vr.GetCelExpression() {
		r.CEL = append(r.CEL, &CELRule{
			ID:           expr,
			Expression:   expr,
			RulePathSpec: fmt.Sprintf("cel_expression[%d]", idx),
		})
	}

	switch t := vr.GetType().(type) {
	case *valv1.FieldRules_Float:
		r.Float = extractValFloat(t.Float)
	case *valv1.FieldRules_Double:
		r.Double = extractValDouble(t.Double)
	case *valv1.FieldRules_Int32:
		r.Int32 = extractValInt32("int32", t.Int32)
	case *valv1.FieldRules_Int64:
		r.Int64 = extractValInt64("int64", t.Int64)
	case *valv1.FieldRules_Uint32:
		r.UInt32 = extractValUInt32("uint32", t.Uint32)
	case *valv1.FieldRules_Uint64:
		r.UInt64 = extractValUInt64("uint64", t.Uint64)
	case *valv1.FieldRules_Sint32:
		r.Int32 = extractValSInt32("sint32", t.Sint32)
	case *valv1.FieldRules_Sint64:
		r.Int64 = extractValSInt64("sint64", t.Sint64)
	case *valv1.FieldRules_Fixed32:
		r.UInt32 = extractValFixed32("fixed32", t.Fixed32)
	case *valv1.FieldRules_Fixed64:
		r.UInt64 = extractValFixed64("fixed64", t.Fixed64)
	case *valv1.FieldRules_Sfixed32:
		r.Int32 = extractValSFixed32("sfixed32", t.Sfixed32)
	case *valv1.FieldRules_Sfixed64:
		r.Int64 = extractValSFixed64("sfixed64", t.Sfixed64)
	case *valv1.FieldRules_Bool:
		if t.Bool != nil {
			r.Bool = &BoolRules{Const: t.Bool.Const}
		}
	case *valv1.FieldRules_String_:
		r.String = extractValString(t.String_)
	case *valv1.FieldRules_Bytes:
		r.Bytes = extractValBytes(t.Bytes)
	case *valv1.FieldRules_Enum:
		if t.Enum != nil {
			r.Enum = &EnumRules{
				Const:       t.Enum.Const,
				DefinedOnly: t.Enum.GetDefinedOnly(),
				In:          append([]int32(nil), t.Enum.GetIn()...),
				NotIn:       append([]int32(nil), t.Enum.GetNotIn()...),
			}
		}
	case *valv1.FieldRules_Repeated:
		if t.Repeated != nil {
			r.Repeated = &RepeatedRules{
				MinItems: t.Repeated.MinItems,
				MaxItems: t.Repeated.MaxItems,
				Unique:   t.Repeated.GetUnique(),
				Items:    extractValFieldRules(t.Repeated.GetItems()),
			}
		}
	case *valv1.FieldRules_Map:
		if t.Map != nil {
			r.Map = &MapRules{
				MinPairs: t.Map.MinPairs,
				MaxPairs: t.Map.MaxPairs,
				Keys:     extractValFieldRules(t.Map.GetKeys()),
				Values:   extractValFieldRules(t.Map.GetValues()),
			}
		}
	case *valv1.FieldRules_Any:
		if t.Any != nil {
			r.Any = &AnyRules{
				In:    append([]string(nil), t.Any.GetIn()...),
				NotIn: append([]string(nil), t.Any.GetNotIn()...),
			}
		}
	case *valv1.FieldRules_Duration:
		r.Duration = extractValDuration(t.Duration)
	case *valv1.FieldRules_Timestamp:
		r.Timestamp = extractValTimestamp(t.Timestamp)
	case *valv1.FieldRules_FieldMask:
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
	}
	return r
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

func extractValFloat(v *valv1.FloatRules) *NumericRules[float32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[float32]{
		RulePrefix: "float",
		Const:      v.Const,
		Finite:     v.Finite,
		In:         append([]float32(nil), v.GetIn()...),
		NotIn:      append([]float32(nil), v.GetNotIn()...),
	}
	switch x := v.GetLessThan().(type) {
	case *valv1.FloatRules_Lt:
		n.Lt = &x.Lt
	case *valv1.FloatRules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.FloatRules_Gt:
		n.Gt = &x.Gt
	case *valv1.FloatRules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValDouble(v *valv1.DoubleRules) *NumericRules[float64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[float64]{
		RulePrefix: "double",
		Const:      v.Const,
		Finite:     v.Finite,
		In:         append([]float64(nil), v.GetIn()...),
		NotIn:      append([]float64(nil), v.GetNotIn()...),
	}
	switch x := v.GetLessThan().(type) {
	case *valv1.DoubleRules_Lt:
		n.Lt = &x.Lt
	case *valv1.DoubleRules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.DoubleRules_Gt:
		n.Gt = &x.Gt
	case *valv1.DoubleRules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValInt32(prefix string, v *valv1.Int32Rules) *NumericRules[int32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int32]{RulePrefix: prefix, Const: v.Const, In: append([]int32(nil), v.GetIn()...), NotIn: append([]int32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.Int32Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.Int32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.Int32Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.Int32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValInt64(prefix string, v *valv1.Int64Rules) *NumericRules[int64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int64]{RulePrefix: prefix, Const: v.Const, In: append([]int64(nil), v.GetIn()...), NotIn: append([]int64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.Int64Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.Int64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.Int64Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.Int64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValUInt32(prefix string, v *valv1.UInt32Rules) *NumericRules[uint32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint32]{RulePrefix: prefix, Const: v.Const, In: append([]uint32(nil), v.GetIn()...), NotIn: append([]uint32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.UInt32Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.UInt32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.UInt32Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.UInt32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValUInt64(prefix string, v *valv1.UInt64Rules) *NumericRules[uint64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint64]{RulePrefix: prefix, Const: v.Const, In: append([]uint64(nil), v.GetIn()...), NotIn: append([]uint64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.UInt64Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.UInt64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.UInt64Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.UInt64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValSInt32(prefix string, v *valv1.SInt32Rules) *NumericRules[int32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int32]{RulePrefix: prefix, Const: v.Const, In: append([]int32(nil), v.GetIn()...), NotIn: append([]int32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.SInt32Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.SInt32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.SInt32Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.SInt32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValSInt64(prefix string, v *valv1.SInt64Rules) *NumericRules[int64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int64]{RulePrefix: prefix, Const: v.Const, In: append([]int64(nil), v.GetIn()...), NotIn: append([]int64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.SInt64Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.SInt64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.SInt64Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.SInt64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValFixed32(prefix string, v *valv1.Fixed32Rules) *NumericRules[uint32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint32]{RulePrefix: prefix, Const: v.Const, In: append([]uint32(nil), v.GetIn()...), NotIn: append([]uint32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.Fixed32Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.Fixed32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.Fixed32Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.Fixed32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValFixed64(prefix string, v *valv1.Fixed64Rules) *NumericRules[uint64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[uint64]{RulePrefix: prefix, Const: v.Const, In: append([]uint64(nil), v.GetIn()...), NotIn: append([]uint64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.Fixed64Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.Fixed64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.Fixed64Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.Fixed64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValSFixed32(prefix string, v *valv1.SFixed32Rules) *NumericRules[int32] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int32]{RulePrefix: prefix, Const: v.Const, In: append([]int32(nil), v.GetIn()...), NotIn: append([]int32(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.SFixed32Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.SFixed32Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.SFixed32Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.SFixed32Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValSFixed64(prefix string, v *valv1.SFixed64Rules) *NumericRules[int64] {
	if v == nil {
		return nil
	}
	n := &NumericRules[int64]{RulePrefix: prefix, Const: v.Const, In: append([]int64(nil), v.GetIn()...), NotIn: append([]int64(nil), v.GetNotIn()...)}
	switch x := v.GetLessThan().(type) {
	case *valv1.SFixed64Rules_Lt:
		n.Lt = &x.Lt
	case *valv1.SFixed64Rules_Lte:
		n.Lte = &x.Lte
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.SFixed64Rules_Gt:
		n.Gt = &x.Gt
	case *valv1.SFixed64Rules_Gte:
		n.Gte = &x.Gte
	}
	return n
}

func extractValString(v *valv1.StringRules) *StringRules {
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
	case *valv1.StringRules_Email:
		s.Email = wk.Email
	case *valv1.StringRules_Hostname:
		s.Hostname = wk.Hostname
	case *valv1.StringRules_Ip:
		s.IP = wk.Ip
	case *valv1.StringRules_Ipv4:
		s.IPv4 = wk.Ipv4
	case *valv1.StringRules_Ipv6:
		s.IPv6 = wk.Ipv6
	case *valv1.StringRules_Uri:
		s.URI = wk.Uri
	case *valv1.StringRules_UriRef:
		s.URIRef = wk.UriRef
	case *valv1.StringRules_Address:
		s.Address = wk.Address
	case *valv1.StringRules_Uuid:
		s.UUID = wk.Uuid
	case *valv1.StringRules_Tuuid:
		s.TUUID = wk.Tuuid
	case *valv1.StringRules_IpWithPrefixlen:
		s.IPWithPrefixLen = wk.IpWithPrefixlen
	case *valv1.StringRules_Ipv4WithPrefixlen:
		s.IPv4WithPrefixLn = wk.Ipv4WithPrefixlen
	case *valv1.StringRules_Ipv6WithPrefixlen:
		s.IPv6WithPrefixLn = wk.Ipv6WithPrefixlen
	case *valv1.StringRules_IpPrefix:
		s.IPPrefix = wk.IpPrefix
	case *valv1.StringRules_Ipv4Prefix:
		s.IPv4Prefix = wk.Ipv4Prefix
	case *valv1.StringRules_Ipv6Prefix:
		s.IPv6Prefix = wk.Ipv6Prefix
	case *valv1.StringRules_HostAndPort:
		s.HostAndPort = wk.HostAndPort
	case *valv1.StringRules_Ulid:
		s.ULID = wk.Ulid
	case *valv1.StringRules_ProtobufFqn:
		s.ProtobufFQN = wk.ProtobufFqn
	case *valv1.StringRules_ProtobufDotFqn:
		s.ProtobufDotFQN = wk.ProtobufDotFqn
	case *valv1.StringRules_WellKnownRegex:
		switch wk.WellKnownRegex {
		case valv1.KnownRegex_KNOWN_REGEX_HTTP_HEADER_NAME:
			s.WellKnownRegex = KnownRegexHTTPHeaderName
		case valv1.KnownRegex_KNOWN_REGEX_HTTP_HEADER_VALUE:
			s.WellKnownRegex = KnownRegexHTTPHeaderValue
		}
	}
	return s
}

func extractValBytes(v *valv1.BytesRules) *BytesRules {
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
	case *valv1.BytesRules_Ip:
		b.IP = wk.Ip
	case *valv1.BytesRules_Ipv4:
		b.IPv4 = wk.Ipv4
	case *valv1.BytesRules_Ipv6:
		b.IPv6 = wk.Ipv6
	case *valv1.BytesRules_Uuid:
		b.UUID = wk.Uuid
	}
	return b
}

func extractValDuration(v *valv1.DurationRules) *DurationRules {
	if v == nil {
		return nil
	}
	d := &DurationRules{}
	if v.GetConst() != nil {
		val := v.GetConst().AsDuration()
		d.Const = &val
	}
	switch x := v.GetLessThan().(type) {
	case *valv1.DurationRules_Lt:
		val := x.Lt.AsDuration()
		d.Lt = &val
	case *valv1.DurationRules_Lte:
		val := x.Lte.AsDuration()
		d.Lte = &val
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.DurationRules_Gt:
		val := x.Gt.AsDuration()
		d.Gt = &val
	case *valv1.DurationRules_Gte:
		val := x.Gte.AsDuration()
		d.Gte = &val
	}
	for _, item := range v.GetIn() {
		d.In = append(d.In, item.AsDuration())
	}
	for _, item := range v.GetNotIn() {
		d.NotIn = append(d.NotIn, item.AsDuration())
	}
	return d
}

func extractValTimestamp(v *valv1.TimestampRules) *TimestampRules {
	if v == nil {
		return nil
	}
	ts := &TimestampRules{}
	if v.GetConst() != nil {
		val := v.GetConst().AsTime()
		ts.Const = &val
	}
	switch x := v.GetLessThan().(type) {
	case *valv1.TimestampRules_Lt:
		val := x.Lt.AsTime()
		ts.Lt = &val
	case *valv1.TimestampRules_Lte:
		val := x.Lte.AsTime()
		ts.Lte = &val
	case *valv1.TimestampRules_LtNow:
		ts.LtNow = x.LtNow
	}
	switch x := v.GetGreaterThan().(type) {
	case *valv1.TimestampRules_Gt:
		val := x.Gt.AsTime()
		ts.Gt = &val
	case *valv1.TimestampRules_Gte:
		val := x.Gte.AsTime()
		ts.Gte = &val
	case *valv1.TimestampRules_GtNow:
		ts.GtNow = x.GtNow
	}
	if v.GetWithin() != nil {
		val := v.GetWithin().AsDuration()
		ts.Within = &val
	}
	return ts
}

func cloneByteSlices(in [][]byte) [][]byte {
	if len(in) == 0 {
		return nil
	}
	out := make([][]byte, len(in))
	for i, b := range in {
		out[i] = append([]byte(nil), b...)
	}
	return out
}

func ptrDuration(d time.Duration) *time.Duration { return &d }
func ptrTime(t time.Time) *time.Time             { return &t }

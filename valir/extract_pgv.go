package valir

import "github.com/easyp-tech/protoc-gen-easyvalidate/valir/pgv"

func extractPGVFieldRules(pr *pgv.FieldRules) *FieldRules {
	if pr == nil {
		return nil
	}
	rules := &FieldRules{
		Dialect:   DialectPGV,
		PGVCompat: true,
	}
	if pm := pr.GetMessage(); pm != nil {
		if pm.GetSkip() {
			rules.PGVMessageSkip = true
			rules.Ignore = IgnoreAlways
		}
		if pm.GetRequired() {
			rules.PGVMessageReq = true
			rules.Required = true
		}
	}
	applyPGVTypeRules(rules, pr.GetType())

	return rules
}

func applyPGVTypeRules(rules *FieldRules, ruleType any) {
	if applyPGVNumericTypeRules(rules, ruleType) {
		return
	}
	applyPGVOtherTypeRules(rules, ruleType)
}

func applyPGVNumericTypeRules(rules *FieldRules, ruleType any) bool {
	switch typed := ruleType.(type) {
	case *pgv.FieldRules_Float:
		rules.Float = extractPGVNumeric(rules, rulePrefixFloat, typed.Float)
	case *pgv.FieldRules_Double:
		rules.Double = extractPGVNumeric(rules, rulePrefixDouble, typed.Double)
	case *pgv.FieldRules_Int32:
		rules.Int32 = extractPGVNumeric(rules, "int32", typed.Int32)
	case *pgv.FieldRules_Int64:
		rules.Int64 = extractPGVNumeric(rules, "int64", typed.Int64)
	case *pgv.FieldRules_Uint32:
		rules.UInt32 = extractPGVNumeric(rules, "uint32", typed.Uint32)
	case *pgv.FieldRules_Uint64:
		rules.UInt64 = extractPGVNumeric(rules, "uint64", typed.Uint64)
	case *pgv.FieldRules_Sint32:
		rules.Int32 = extractPGVNumeric(rules, "sint32", typed.Sint32)
	case *pgv.FieldRules_Sint64:
		rules.Int64 = extractPGVNumeric(rules, "sint64", typed.Sint64)
	case *pgv.FieldRules_Fixed32:
		rules.UInt32 = extractPGVNumeric(rules, "fixed32", typed.Fixed32)
	case *pgv.FieldRules_Fixed64:
		rules.UInt64 = extractPGVNumeric(rules, "fixed64", typed.Fixed64)
	case *pgv.FieldRules_Sfixed32:
		rules.Int32 = extractPGVNumeric(rules, "sfixed32", typed.Sfixed32)
	case *pgv.FieldRules_Sfixed64:
		rules.Int64 = extractPGVNumeric(rules, "sfixed64", typed.Sfixed64)
	default:
		return false
	}

	return true
}

func applyPGVOtherTypeRules(rules *FieldRules, ruleType any) {
	switch typed := ruleType.(type) {
	case *pgv.FieldRules_Bool:
		if typed.Bool != nil {
			rules.Bool = &BoolRules{Const: typed.Bool.Const}
		}
	case *pgv.FieldRules_String_:
		rules.String = extractPGVString(rules, typed.String_)
	case *pgv.FieldRules_Bytes:
		rules.Bytes = extractPGVBytes(rules, typed.Bytes)
	case *pgv.FieldRules_Enum:
		if typed.Enum != nil {
			rules.Enum = &EnumRules{
				Const:       typed.Enum.Const,
				DefinedOnly: typed.Enum.GetDefinedOnly(),
				In:          append([]int32(nil), typed.Enum.GetIn()...),
				NotIn:       append([]int32(nil), typed.Enum.GetNotIn()...),
			}
		}
	case *pgv.FieldRules_Repeated:
		rules.Repeated = extractPGVRepeated(rules, typed.Repeated)
	case *pgv.FieldRules_Map:
		rules.Map = extractPGVMap(rules, typed.Map)
	case *pgv.FieldRules_Any:
		rules.Any = extractPGVAny(rules, typed.Any)
	case *pgv.FieldRules_Duration:
		rules.Duration = extractPGVDuration(rules, typed.Duration)
	case *pgv.FieldRules_Timestamp:
		rules.Timestamp = extractPGVTimestamp(rules, typed.Timestamp)
	}
}

type pgvNumericConstraint[T NumericType] interface {
	*pgv.FloatRules | *pgv.DoubleRules |
		*pgv.Int32Rules | *pgv.Int64Rules |
		*pgv.UInt32Rules | *pgv.UInt64Rules |
		*pgv.SInt32Rules | *pgv.SInt64Rules |
		*pgv.Fixed32Rules | *pgv.Fixed64Rules |
		*pgv.SFixed32Rules | *pgv.SFixed64Rules
	GetIgnoreEmpty() bool
	GetIn() []T
	GetNotIn() []T
}

func extractPGVNumeric[T NumericType, P pgvNumericConstraint[T]](rules *FieldRules, prefix string, raw P) *NumericRules[T] {
	if raw == nil {
		return nil
	}
	if raw.GetIgnoreEmpty() {
		rules.Ignore = IgnoreIfZeroValue
	}
	num := &NumericRules[T]{
		RulePrefix: prefix,
		In:         append([]T(nil), raw.GetIn()...),
		NotIn:      append([]T(nil), raw.GetNotIn()...),
	}
	setPGVNumericBounds(num, raw)

	return num
}

func setPGVNumericBounds[T NumericType](dst *NumericRules[T], raw any) {
	switch src := raw.(type) {
	case *pgv.FloatRules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.DoubleRules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.Int32Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.Int64Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.UInt32Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.UInt64Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.SInt32Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.SInt64Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.Fixed32Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.Fixed64Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.SFixed32Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	case *pgv.SFixed64Rules:
		copyNumericBounds(dst, src.Const, src.Lt, src.Lte, src.Gt, src.Gte)
	}
}

func copyNumericBounds[T NumericType, S NumericType](dst *NumericRules[T], eq, lt, lte, gt, gte *S) {
	dst.Const = castNumericPtr[T](eq)
	dst.Lt = castNumericPtr[T](lt)
	dst.Lte = castNumericPtr[T](lte)
	dst.Gt = castNumericPtr[T](gt)
	dst.Gte = castNumericPtr[T](gte)
}

func castNumericPtr[T NumericType, S NumericType](src *S) *T {
	if src == nil {
		return nil
	}

	return new(T(*src))
}

func extractPGVString(rules *FieldRules, raw *pgv.StringRules) *StringRules {
	if raw == nil {
		return nil
	}
	if raw.GetIgnoreEmpty() {
		rules.Ignore = IgnoreIfZeroValue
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
	applyPGVStringWellKnown(str, raw.GetWellKnown())

	return str
}

func applyPGVStringWellKnown(str *StringRules, wellKnown any) {
	switch wk := wellKnown.(type) {
	case *pgv.StringRules_Email:
		str.Email = wk.Email
	case *pgv.StringRules_Hostname:
		str.Hostname = wk.Hostname
	case *pgv.StringRules_Ip:
		str.IP = wk.Ip
	case *pgv.StringRules_Ipv4:
		str.IPv4 = wk.Ipv4
	case *pgv.StringRules_Ipv6:
		str.IPv6 = wk.Ipv6
	case *pgv.StringRules_Uri:
		str.URI = wk.Uri
	case *pgv.StringRules_UriRef:
		str.URIRef = wk.UriRef
	case *pgv.StringRules_Address:
		str.Address = wk.Address
	case *pgv.StringRules_Uuid:
		str.UUID = wk.Uuid
	case *pgv.StringRules_WellKnownRegex:
		switch wk.WellKnownRegex {
		case pgv.KnownRegex_UNKNOWN:
		case pgv.KnownRegex_HTTP_HEADER_NAME:
			str.WellKnownRegex = KnownRegexHTTPHeaderName
		case pgv.KnownRegex_HTTP_HEADER_VALUE:
			str.WellKnownRegex = KnownRegexHTTPHeaderValue
		}
	}
}

func extractPGVBytes(rules *FieldRules, raw *pgv.BytesRules) *BytesRules {
	if raw == nil {
		return nil
	}
	if raw.GetIgnoreEmpty() {
		rules.Ignore = IgnoreIfZeroValue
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
	case *pgv.BytesRules_Ip:
		out.IP = wk.Ip
	case *pgv.BytesRules_Ipv4:
		out.IPv4 = wk.Ipv4
	case *pgv.BytesRules_Ipv6:
		out.IPv6 = wk.Ipv6
	}

	return out
}

func extractPGVRepeated(rules *FieldRules, raw *pgv.RepeatedRules) *RepeatedRules {
	if raw == nil {
		return nil
	}
	if raw.GetIgnoreEmpty() {
		rules.Ignore = IgnoreIfZeroValue
	}

	return &RepeatedRules{
		MinItems: raw.MinItems,
		MaxItems: raw.MaxItems,
		Unique:   raw.GetUnique(),
		Items:    extractPGVFieldRules(raw.GetItems()),
	}
}

func extractPGVMap(rules *FieldRules, raw *pgv.MapRules) *MapRules {
	if raw == nil {
		return nil
	}
	if raw.GetIgnoreEmpty() {
		rules.Ignore = IgnoreIfZeroValue
	}

	return &MapRules{
		MinPairs: raw.MinPairs,
		MaxPairs: raw.MaxPairs,
		NoSparse: raw.GetNoSparse(),
		Keys:     extractPGVFieldRules(raw.GetKeys()),
		Values:   extractPGVFieldRules(raw.GetValues()),
	}
}

func extractPGVAny(rules *FieldRules, raw *pgv.AnyRules) *AnyRules {
	if raw == nil {
		return nil
	}
	if raw.GetRequired() {
		rules.Required = true
	}

	return &AnyRules{
		In:    append([]string(nil), raw.GetIn()...),
		NotIn: append([]string(nil), raw.GetNotIn()...),
	}
}

func extractPGVDuration(rules *FieldRules, raw *pgv.DurationRules) *DurationRules {
	if raw == nil {
		return nil
	}
	if raw.GetRequired() {
		rules.Required = true
	}
	dur := &DurationRules{}
	if raw.GetConst() != nil {
		dur.Const = new(raw.GetConst().AsDuration())
	}
	if raw.GetLt() != nil {
		dur.Lt = new(raw.GetLt().AsDuration())
	}
	if raw.GetLte() != nil {
		dur.Lte = new(raw.GetLte().AsDuration())
	}
	if raw.GetGt() != nil {
		dur.Gt = new(raw.GetGt().AsDuration())
	}
	if raw.GetGte() != nil {
		dur.Gte = new(raw.GetGte().AsDuration())
	}
	for _, item := range raw.GetIn() {
		dur.In = append(dur.In, item.AsDuration())
	}
	for _, item := range raw.GetNotIn() {
		dur.NotIn = append(dur.NotIn, item.AsDuration())
	}

	return dur
}

func extractPGVTimestamp(rules *FieldRules, raw *pgv.TimestampRules) *TimestampRules {
	if raw == nil {
		return nil
	}
	if raw.GetRequired() {
		rules.Required = true
	}
	ts := &TimestampRules{
		LtNow: raw.GetLtNow(),
		GtNow: raw.GetGtNow(),
	}
	if raw.GetConst() != nil {
		ts.Const = new(raw.GetConst().AsTime())
	}
	if raw.GetLt() != nil {
		ts.Lt = new(raw.GetLt().AsTime())
	}
	if raw.GetLte() != nil {
		ts.Lte = new(raw.GetLte().AsTime())
	}
	if raw.GetGt() != nil {
		ts.Gt = new(raw.GetGt().AsTime())
	}
	if raw.GetGte() != nil {
		ts.Gte = new(raw.GetGte().AsTime())
	}
	if raw.GetWithin() != nil {
		ts.Within = new(raw.GetWithin().AsDuration())
	}

	return ts
}

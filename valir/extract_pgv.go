package valir

import "github.com/easyp-tech/protoc-gen-easyvalidate/valir/pgv"

func extractPGVFieldRules(pr *pgv.FieldRules) *FieldRules {
	if pr == nil {
		return nil
	}
	r := &FieldRules{
		Dialect:   DialectPGV,
		PGVCompat: true,
	}
	if pm := pr.GetMessage(); pm != nil {
		if pm.GetSkip() {
			r.PGVMessageSkip = true
			r.Ignore = IgnoreAlways
		}
		if pm.GetRequired() {
			r.PGVMessageReq = true
			r.Required = true
		}
	}

	switch t := pr.GetType().(type) {
	case *pgv.FieldRules_Float:
		if t.Float != nil {
			if t.Float.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Float = &NumericRules[float32]{
				RulePrefix: "float",
				Const:      t.Float.Const,
				Lt:         t.Float.Lt,
				Lte:        t.Float.Lte,
				Gt:         t.Float.Gt,
				Gte:        t.Float.Gte,
				In:         append([]float32(nil), t.Float.GetIn()...),
				NotIn:      append([]float32(nil), t.Float.GetNotIn()...),
			}
		}
	case *pgv.FieldRules_Double:
		if t.Double != nil {
			if t.Double.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Double = &NumericRules[float64]{
				RulePrefix: "double",
				Const:      t.Double.Const,
				Lt:         t.Double.Lt,
				Lte:        t.Double.Lte,
				Gt:         t.Double.Gt,
				Gte:        t.Double.Gte,
				In:         append([]float64(nil), t.Double.GetIn()...),
				NotIn:      append([]float64(nil), t.Double.GetNotIn()...),
			}
		}
	case *pgv.FieldRules_Int32:
		if t.Int32 != nil {
			if t.Int32.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Int32 = &NumericRules[int32]{RulePrefix: "int32", Const: t.Int32.Const, Lt: t.Int32.Lt, Lte: t.Int32.Lte, Gt: t.Int32.Gt, Gte: t.Int32.Gte, In: append([]int32(nil), t.Int32.GetIn()...), NotIn: append([]int32(nil), t.Int32.GetNotIn()...)}
		}
	case *pgv.FieldRules_Int64:
		if t.Int64 != nil {
			if t.Int64.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Int64 = &NumericRules[int64]{RulePrefix: "int64", Const: t.Int64.Const, Lt: t.Int64.Lt, Lte: t.Int64.Lte, Gt: t.Int64.Gt, Gte: t.Int64.Gte, In: append([]int64(nil), t.Int64.GetIn()...), NotIn: append([]int64(nil), t.Int64.GetNotIn()...)}
		}
	case *pgv.FieldRules_Uint32:
		if t.Uint32 != nil {
			if t.Uint32.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.UInt32 = &NumericRules[uint32]{RulePrefix: "uint32", Const: t.Uint32.Const, Lt: t.Uint32.Lt, Lte: t.Uint32.Lte, Gt: t.Uint32.Gt, Gte: t.Uint32.Gte, In: append([]uint32(nil), t.Uint32.GetIn()...), NotIn: append([]uint32(nil), t.Uint32.GetNotIn()...)}
		}
	case *pgv.FieldRules_Uint64:
		if t.Uint64 != nil {
			if t.Uint64.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.UInt64 = &NumericRules[uint64]{RulePrefix: "uint64", Const: t.Uint64.Const, Lt: t.Uint64.Lt, Lte: t.Uint64.Lte, Gt: t.Uint64.Gt, Gte: t.Uint64.Gte, In: append([]uint64(nil), t.Uint64.GetIn()...), NotIn: append([]uint64(nil), t.Uint64.GetNotIn()...)}
		}
	case *pgv.FieldRules_Sint32:
		if t.Sint32 != nil {
			if t.Sint32.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Int32 = &NumericRules[int32]{RulePrefix: "sint32", Const: t.Sint32.Const, Lt: t.Sint32.Lt, Lte: t.Sint32.Lte, Gt: t.Sint32.Gt, Gte: t.Sint32.Gte, In: append([]int32(nil), t.Sint32.GetIn()...), NotIn: append([]int32(nil), t.Sint32.GetNotIn()...)}
		}
	case *pgv.FieldRules_Sint64:
		if t.Sint64 != nil {
			if t.Sint64.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Int64 = &NumericRules[int64]{RulePrefix: "sint64", Const: t.Sint64.Const, Lt: t.Sint64.Lt, Lte: t.Sint64.Lte, Gt: t.Sint64.Gt, Gte: t.Sint64.Gte, In: append([]int64(nil), t.Sint64.GetIn()...), NotIn: append([]int64(nil), t.Sint64.GetNotIn()...)}
		}
	case *pgv.FieldRules_Fixed32:
		if t.Fixed32 != nil {
			if t.Fixed32.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.UInt32 = &NumericRules[uint32]{RulePrefix: "fixed32", Const: t.Fixed32.Const, Lt: t.Fixed32.Lt, Lte: t.Fixed32.Lte, Gt: t.Fixed32.Gt, Gte: t.Fixed32.Gte, In: append([]uint32(nil), t.Fixed32.GetIn()...), NotIn: append([]uint32(nil), t.Fixed32.GetNotIn()...)}
		}
	case *pgv.FieldRules_Fixed64:
		if t.Fixed64 != nil {
			if t.Fixed64.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.UInt64 = &NumericRules[uint64]{RulePrefix: "fixed64", Const: t.Fixed64.Const, Lt: t.Fixed64.Lt, Lte: t.Fixed64.Lte, Gt: t.Fixed64.Gt, Gte: t.Fixed64.Gte, In: append([]uint64(nil), t.Fixed64.GetIn()...), NotIn: append([]uint64(nil), t.Fixed64.GetNotIn()...)}
		}
	case *pgv.FieldRules_Sfixed32:
		if t.Sfixed32 != nil {
			if t.Sfixed32.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Int32 = &NumericRules[int32]{RulePrefix: "sfixed32", Const: t.Sfixed32.Const, Lt: t.Sfixed32.Lt, Lte: t.Sfixed32.Lte, Gt: t.Sfixed32.Gt, Gte: t.Sfixed32.Gte, In: append([]int32(nil), t.Sfixed32.GetIn()...), NotIn: append([]int32(nil), t.Sfixed32.GetNotIn()...)}
		}
	case *pgv.FieldRules_Sfixed64:
		if t.Sfixed64 != nil {
			if t.Sfixed64.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Int64 = &NumericRules[int64]{RulePrefix: "sfixed64", Const: t.Sfixed64.Const, Lt: t.Sfixed64.Lt, Lte: t.Sfixed64.Lte, Gt: t.Sfixed64.Gt, Gte: t.Sfixed64.Gte, In: append([]int64(nil), t.Sfixed64.GetIn()...), NotIn: append([]int64(nil), t.Sfixed64.GetNotIn()...)}
		}
	case *pgv.FieldRules_Bool:
		if t.Bool != nil {
			r.Bool = &BoolRules{Const: t.Bool.Const}
		}
	case *pgv.FieldRules_String_:
		if v := t.String_; v != nil {
			if v.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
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
			case *pgv.StringRules_Email:
				s.Email = wk.Email
			case *pgv.StringRules_Hostname:
				s.Hostname = wk.Hostname
			case *pgv.StringRules_Ip:
				s.IP = wk.Ip
			case *pgv.StringRules_Ipv4:
				s.IPv4 = wk.Ipv4
			case *pgv.StringRules_Ipv6:
				s.IPv6 = wk.Ipv6
			case *pgv.StringRules_Uri:
				s.URI = wk.Uri
			case *pgv.StringRules_UriRef:
				s.URIRef = wk.UriRef
			case *pgv.StringRules_Address:
				s.Address = wk.Address
			case *pgv.StringRules_Uuid:
				s.UUID = wk.Uuid
			case *pgv.StringRules_WellKnownRegex:
				switch wk.WellKnownRegex {
				case pgv.KnownRegex_HTTP_HEADER_NAME:
					s.WellKnownRegex = KnownRegexHTTPHeaderName
				case pgv.KnownRegex_HTTP_HEADER_VALUE:
					s.WellKnownRegex = KnownRegexHTTPHeaderValue
				}
			}
			r.String = s
		}
	case *pgv.FieldRules_Bytes:
		if v := t.Bytes; v != nil {
			if v.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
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
			case *pgv.BytesRules_Ip:
				b.IP = wk.Ip
			case *pgv.BytesRules_Ipv4:
				b.IPv4 = wk.Ipv4
			case *pgv.BytesRules_Ipv6:
				b.IPv6 = wk.Ipv6
			}
			r.Bytes = b
		}
	case *pgv.FieldRules_Enum:
		if v := t.Enum; v != nil {
			r.Enum = &EnumRules{
				Const:       v.Const,
				DefinedOnly: v.GetDefinedOnly(),
				In:          append([]int32(nil), v.GetIn()...),
				NotIn:       append([]int32(nil), v.GetNotIn()...),
			}
		}
	case *pgv.FieldRules_Repeated:
		if v := t.Repeated; v != nil {
			if v.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Repeated = &RepeatedRules{
				MinItems: v.MinItems,
				MaxItems: v.MaxItems,
				Unique:   v.GetUnique(),
				Items:    extractPGVFieldRules(v.GetItems()),
			}
		}
	case *pgv.FieldRules_Map:
		if v := t.Map; v != nil {
			if v.GetIgnoreEmpty() {
				r.Ignore = IgnoreIfZeroValue
			}
			r.Map = &MapRules{
				MinPairs: v.MinPairs,
				MaxPairs: v.MaxPairs,
				NoSparse: v.GetNoSparse(),
				Keys:     extractPGVFieldRules(v.GetKeys()),
				Values:   extractPGVFieldRules(v.GetValues()),
			}
		}
	case *pgv.FieldRules_Any:
		if v := t.Any; v != nil {
			if v.GetRequired() {
				r.Required = true
			}
			r.Any = &AnyRules{
				In:    append([]string(nil), v.GetIn()...),
				NotIn: append([]string(nil), v.GetNotIn()...),
			}
		}
	case *pgv.FieldRules_Duration:
		if v := t.Duration; v != nil {
			if v.GetRequired() {
				r.Required = true
			}
			d := &DurationRules{}
			if v.GetConst() != nil {
				d.Const = ptrDuration(v.GetConst().AsDuration())
			}
			if v.GetLt() != nil {
				d.Lt = ptrDuration(v.GetLt().AsDuration())
			}
			if v.GetLte() != nil {
				d.Lte = ptrDuration(v.GetLte().AsDuration())
			}
			if v.GetGt() != nil {
				d.Gt = ptrDuration(v.GetGt().AsDuration())
			}
			if v.GetGte() != nil {
				d.Gte = ptrDuration(v.GetGte().AsDuration())
			}
			for _, item := range v.GetIn() {
				d.In = append(d.In, item.AsDuration())
			}
			for _, item := range v.GetNotIn() {
				d.NotIn = append(d.NotIn, item.AsDuration())
			}
			r.Duration = d
		}
	case *pgv.FieldRules_Timestamp:
		if v := t.Timestamp; v != nil {
			if v.GetRequired() {
				r.Required = true
			}
			ts := &TimestampRules{
				LtNow: v.GetLtNow(),
				GtNow: v.GetGtNow(),
			}
			if v.GetConst() != nil {
				ts.Const = ptrTime(v.GetConst().AsTime())
			}
			if v.GetLt() != nil {
				ts.Lt = ptrTime(v.GetLt().AsTime())
			}
			if v.GetLte() != nil {
				ts.Lte = ptrTime(v.GetLte().AsTime())
			}
			if v.GetGt() != nil {
				ts.Gt = ptrTime(v.GetGt().AsTime())
			}
			if v.GetGte() != nil {
				ts.Gte = ptrTime(v.GetGte().AsTime())
			}
			if v.GetWithin() != nil {
				ts.Within = ptrDuration(v.GetWithin().AsDuration())
			}
			r.Timestamp = ts
		}
	}

	return r
}

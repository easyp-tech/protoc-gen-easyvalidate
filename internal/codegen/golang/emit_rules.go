package golang

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func (e *fileEmitter) emitField(m *valir.Message, fld *valir.Field, pfld *protogen.Field, ctxIndex map[string]uint) {
	_ = m
	e.emitFieldOnRecv("m", fld, pfld, ctxIndex, false)
}

func (e *fileEmitter) emitFieldWithImplicitIgnore(m *valir.Message, fld *valir.Field, pfld *protogen.Field, ctxIndex map[string]uint, inMessageOneof bool) {
	_ = m
	e.emitFieldOnRecv("m", fld, pfld, ctxIndex, inMessageOneof)
}

func (e *fileEmitter) emitFieldOnRecv(recv string, fld *valir.Field, pfld *protogen.Field, ctxIndex map[string]uint, inMessageOneof bool) {
	r := fld.Rules
	hasNestedMsg := !fld.IsMap && fld.Cardinality != protoreflect.Repeated &&
		isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)
	hasRepeatedMsg := !fld.IsMap && fld.Cardinality == protoreflect.Repeated &&
		isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)
	hasMapValMsg := fld.IsMap && fld.MessageName != "" && !isWKTLeaf(fld.MessageName)

	if r == nil && !hasNestedMsg && !hasRepeatedMsg && !hasMapValMsg {
		return
	}
	if r != nil && (r.Ignore == valir.IgnoreAlways || r.PGVMessageSkip) {
		return
	}

	g := e.g
	var reqCtxs, skipCtxs []string
	var shadow bool
	if r != nil {
		reqCtxs, skipCtxs, shadow = r.Contexts, r.SkipContexts, r.Shadow
	}

	e.emitContextWrapper(ctxIndex, reqCtxs, skipCtxs, shadow, func() {
		g.P("\tif !st.ShouldSkipField(", strconv.Quote(fld.Name), ") {")

		// Push field path onto inline stack (0 allocs).
		elemInit := fieldPathElemLiteral(g, fld)
		g.P("\t\tst.PushField(", elemInit, ")")

		// Apply static skipped_fields when descending into a nested message (0 allocs).
		hasSkips := r != nil && len(r.SkippedFields) > 0
		if hasSkips {
			skipVar := e.skipVarByKey[skipKey(r.SkippedFields)]
			g.P("\t\tst.PushSkips(", skipVar, ")")
		}

		e.emitFieldBody(recv, fld, pfld, r, hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof)

		if hasSkips {
			g.P("\t\tst.PopSkips()")
		}
		g.P("\t\tst.PopField()")
		g.P("\t\tif st.Stop() { return }")
		g.P("\t}")
	})
}

func (e *fileEmitter) emitFieldBody(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	r *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof bool,
) {
	g := e.g

	// For real oneof members: presence is whether this oneof arm is populated.
	// Note that required=true on a oneof member MUST fail if this arm is not selected,
	// whereas when this arm IS selected (even with zero value), presence is satisfied.
	inOneof := fld.OneofName != ""

	// Required check.
	if r != nil && r.Required {
		code, _ := valir.ResolveCode(e.irFile.CodePrefix, r.Code, r.RuleCodes, "required")
		msg := resolveMessage(r, "required", "value is required")
		var presentExpr string
		switch {
		case inOneof:
			presentExpr = e.acc.HasOneofMember(g, recv, pfld)
		case fld.HasPresence || fld.IsMap || fld.Cardinality == protoreflect.Repeated:
			presentExpr = e.acc.HasField(g, recv, pfld)
		default:
			presentExpr = nonZeroExpr(e.acc.ReadField(recv, pfld), fld.Kind)
		}
		g.P("\t\tif !(", presentExpr, ") {")
		g.P("\t\t\tst.AddViolation(\"required\", ", strconv.Quote(e.rulePathPrefix+"required"), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", false, ", r.Shadow, ")")
		g.P("\t\t} else {")
		e.emitPresentFieldValidation(recv, fld, pfld, r, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
		g.P("\t\t}")
		return
	}

	// Non-required field: determine when to skip evaluating rules.
	// Per buf.validate v1.3.0 semantics:
	// - Explicit-presence fields (oneof, proto2 optional/required, proto3 optional, Editions explicit)
	//   skip ONLY when unset (HasField == false), even if IGNORE_IF_ZERO_VALUE is set;
	//   if explicitly populated to 0/""/false, rules still run.
	// - Implicit-presence fields (proto3 scalars, repeated, maps) skip zero/empty values when
	//   IGNORE_IF_ZERO_VALUE is set or when participating in message.oneof.
	skipCheck := ""
	ignoreZero := (r != nil && r.Ignore == valir.IgnoreIfZeroValue) ||
		(inMessageOneof && (r == nil || r.Ignore == valir.IgnoreUnspecified))
	switch {
	case inOneof:
		skipCheck = e.acc.HasOneofMember(g, recv, pfld)
		if ignoreZero && r != nil && r.PGVCompat && !isMsgOrGroup(fld.Kind) {
			skipCheck += " && " + nonZeroExpr(e.acc.ReadField(recv, pfld), fld.Kind)
		}
	case fld.HasPresence:
		skipCheck = e.acc.HasField(g, recv, pfld)
		if ignoreZero && r != nil && r.PGVCompat && !isMsgOrGroup(fld.Kind) {
			skipCheck += " && " + nonZeroExpr(e.acc.ReadField(recv, pfld), fld.Kind)
		}
	case ignoreZero:
		if fld.IsMap || fld.Cardinality == protoreflect.Repeated {
			skipCheck = "len(" + e.acc.ReadField(recv, pfld) + ") > 0"
		} else if !isMsgOrGroup(fld.Kind) {
			skipCheck = nonZeroExpr(e.acc.ReadField(recv, pfld), fld.Kind)
		}
	}

	if skipCheck != "" {
		g.P("\t\tif ", skipCheck, " {")
		e.emitPresentFieldValidation(recv, fld, pfld, r, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
		g.P("\t\t}")
	} else {
		e.emitPresentFieldValidation(recv, fld, pfld, r, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
	}
}

func (e *fileEmitter) emitPresentFieldValidation(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	r *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	g := e.g

	// Singular wrapper types (StringValue, Int32Value, etc.): unwrap .GetValue() when non-nil.
	if fld.IsWrapper && !fld.IsMap && fld.Cardinality != protoreflect.Repeated {
		if r == nil || (!hasExecutableValueRules(r) && !hasCompiledCEL(r)) {
			return
		}
		valVar := e.nextVar("_v")
		g.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
		g.P("\t\tif ", valVar, " != nil {")
		unwrapped := e.nextVar("_w")
		g.P("\t\t\t", unwrapped, " := ", valVar, ".GetValue()")
		if r.Ignore == valir.IgnoreIfZeroValue {
			g.P("\t\t\tif ", nonZeroExpr(unwrapped, fld.WrapperKind), " {")
			e.emitValueRules(unwrapped, fld.WrapperKind, "", pfld, r, false)
			e.emitFieldCELRules(unwrapped, fld.Descriptor, r, false)
			g.P("\t\t\t}")
		} else {
			e.emitValueRules(unwrapped, fld.WrapperKind, "", pfld, r, false)
			e.emitFieldCELRules(unwrapped, fld.Descriptor, r, false)
		}
		g.P("\t\t}")
		return
	}

	// Map field.
	if fld.IsMap {
		skipMapVal := r != nil && r.Map != nil && r.Map.Values != nil &&
			(r.Map.Values.Ignore == valir.IgnoreAlways || r.Map.Values.PGVMessageSkip)
		effMapValMsg := hasMapValMsg && !skipMapVal
		valIsMsg := isMsgOrGroup(fld.Descriptor.MapValue().Kind())
		if !effMapValMsg && (r == nil || (!hasExecutableMapRules(r, valIsMsg) && !hasCompiledCEL(r))) {
			return
		}
		valVar := e.nextVar("_v")
		g.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
		e.emitMapValidation(valVar, fld, pfld, r, effMapValMsg)
		if r != nil {
			e.emitFieldCELRules(valVar, fld.Descriptor, r, false)
		}
		return
	}

	// Repeated field.
	if fld.Cardinality == protoreflect.Repeated {
		skipRepItems := r != nil && r.Repeated != nil && r.Repeated.Items != nil &&
			(r.Repeated.Items.Ignore == valir.IgnoreAlways || r.Repeated.Items.PGVMessageSkip)
		effRepMsg := hasRepeatedMsg && !skipRepItems
		itemIsMsg := isMsgOrGroup(fld.Kind)
		if !effRepMsg && (r == nil || (!hasExecutableRepeatedRules(r, itemIsMsg) && !hasCompiledCEL(r))) {
			return
		}
		valVar := e.nextVar("_v")
		g.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
		e.emitRepeatedValidation(valVar, fld, pfld, r, effRepMsg)
		if r != nil {
			e.emitFieldCELRules(valVar, fld.Descriptor, r, false)
		}
		return
	}

	// Singular value rules + nested message delegation.
	hasVal := r != nil && hasExecutableValueRules(r)
	hasCEL := r != nil && hasCompiledCEL(r)
	if !hasVal && !hasCEL && !hasNestedMsg {
		return
	}
	valVar := e.nextVar("_v")
	g.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
	if hasVal {
		e.emitValueRules(valVar, fld.Kind, fld.MessageName, pfld, r, false)
	}
	if hasCEL {
		e.emitFieldCELRules(valVar, fld.Descriptor, r, false)
	}

	// Delegate to nested message validator.
	if hasNestedMsg {
		e.emitSubMessageCall(valVar, pfld.Message)
	}
}

func (e *fileEmitter) emitSubMessageCall(valVar string, subPM *protogen.Message) {
	g := e.g
	g.P("\t\tif ", valVar, " != nil && !st.Stop() {")
	if subPM != nil && subPM.GoIdent.GoImportPath == e.pf.GoImportPath {
		// Same package: direct zero-overhead static call.
		g.P("\t\t\t", valVar, ".ValidateWithState(st)")
	} else {
		// Cross-package: interface check avoids hard coupling if imported proto wasn't generated with easyvalidate.
		g.P("\t\t\tif _sv, ok := any(", valVar, ").(interface{ ValidateWithState(*", rtIdent(g, "State"), ") }); ok {")
		g.P("\t\t\t\t_sv.ValidateWithState(st)")
		g.P("\t\t\t}")
	}
	g.P("\t\t}")
}

func (e *fileEmitter) emitFieldCELRules(valVar string, fd protoreflect.FieldDescriptor, r *valir.FieldRules, forKey bool) {
	for _, cr := range r.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitCELCheck(valVar, nil, fd, cr, forKey)
	}
	for _, pr := range r.Predefined {
		for _, cr := range pr.Rules {
			if cr.Compiled == nil {
				continue
			}
			e.emitCELCheck(valVar, nil, fd, cr, forKey)
		}
	}
}

func (e *fileEmitter) emitValueRules(
	valVar string,
	kind protoreflect.Kind,
	msgName string,
	pfld *protogen.Field,
	r *valir.FieldRules,
	forKey bool,
) {
	if r == nil {
		return
	}
	switch {
	case r.Float != nil:
		emitNumericRules(e, valVar, r.Float, r, forKey, true)
	case r.Double != nil:
		emitNumericRules(e, valVar, r.Double, r, forKey, true)
	case r.Int32 != nil:
		emitNumericRules(e, valVar, r.Int32, r, forKey, false)
	case r.Int64 != nil:
		emitNumericRules(e, valVar, r.Int64, r, forKey, false)
	case r.UInt32 != nil:
		emitNumericRules(e, valVar, r.UInt32, r, forKey, false)
	case r.UInt64 != nil:
		emitNumericRules(e, valVar, r.UInt64, r, forKey, false)
	case r.Bool != nil:
		if r.Bool.Const != nil {
			e.emitViolationIf(fmt.Sprintf("%s != %t", valVar, *r.Bool.Const), "bool.const", fmt.Sprintf("value must equal %t", *r.Bool.Const), r, forKey)
		}
	case r.String != nil:
		e.emitStringRules(valVar, r.String, r, forKey)
	case r.Bytes != nil:
		e.emitBytesRules(valVar, r.Bytes, r, forKey)
	case r.Enum != nil:
		e.emitEnumRules(valVar, pfld, r.Enum, r, forKey)
	case r.Any != nil:
		e.emitAnyRules(valVar, r.Any, r, forKey)
	case r.Duration != nil:
		e.emitDurationRules(valVar, r.Duration, r, forKey)
	case r.Timestamp != nil:
		e.emitTimestampRules(valVar, r.Timestamp, r, forKey)
	case r.FieldMask != nil:
		e.emitFieldMaskRules(valVar, r.FieldMask, r, forKey)
	}
	_ = kind
	_ = msgName
}

func emitNumericRules[T valir.NumericType](
	e *fileEmitter,
	valVar string,
	n *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	isFloat bool,
) {
	g := e.g
	p := n.RulePrefix

	if isFloat && n.Finite != nil && *n.Finite {
		fn := "IsFinite64"
		if p == "float" {
			fn = "IsFinite32"
		}
		e.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(g, fn), valVar), p+".finite", "value must be finite", parent, forKey)
	}
	if n.Const != nil {
		lit := formatNumericLit(*n.Const)
		e.emitViolationIf(fmt.Sprintf("%s != %s", valVar, lit), p+".const", fmt.Sprintf("value must equal %v", *n.Const), parent, forKey)
	}

	// Range bounds (supports both normal inside-range and protovalidate exclusive outside-range when gt/gte > lt/lte).
	hasLow := n.Gt != nil || n.Gte != nil
	hasHigh := n.Lt != nil || n.Lte != nil
	if hasLow && hasHigh {
		lowVal, lowInc := boundVal(n.Gt, n.Gte)
		highVal, highInc := boundVal(n.Lt, n.Lte)
		lowLit, highLit := formatNumericLit(lowVal), formatNumericLit(highVal)
		lowOp := "<="
		if lowInc {
			lowOp = "<"
		}
		highOp := ">="
		if highInc {
			highOp = ">"
		}
		ruleSuffix := rangeRuleSuffix(lowInc, highInc)
		rulePathLeaf := p + ".gt"
		if lowInc {
			rulePathLeaf = p + ".gte"
		}
		if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
			cond := fmt.Sprintf("!(%s %s %s && %s %s %s)", valVar, invertOp(lowOp), lowLit, valVar, invertOp(highOp), highLit)
			e.emitRuleViolationIf(cond, p+"."+ruleSuffix, rulePathLeaf, fmt.Sprintf("value must be within range (%v, %v)", lowVal, highVal), parent, forKey)
		} else {
			// Exclusive range: valid if v > low || v < high (or >= / <=).
			cond := fmt.Sprintf("!(%s %s %s || %s %s %s)", valVar, invertOp(lowOp), lowLit, valVar, invertOp(highOp), highLit)
			e.emitRuleViolationIf(cond, p+"."+ruleSuffix+"_exclusive", rulePathLeaf, fmt.Sprintf("value must be outside range (%v, %v)", highVal, lowVal), parent, forKey)
		}
	} else {
		if n.Lt != nil {
			lit := formatNumericLit(*n.Lt)
			e.emitViolationIf(fmt.Sprintf("!(%s < %s)", valVar, lit), p+".lt", fmt.Sprintf("value must be less than %v", *n.Lt), parent, forKey)
		}
		if n.Lte != nil {
			lit := formatNumericLit(*n.Lte)
			e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", valVar, lit), p+".lte", fmt.Sprintf("value must be less than or equal to %v", *n.Lte), parent, forKey)
		}
		if n.Gt != nil {
			lit := formatNumericLit(*n.Gt)
			e.emitViolationIf(fmt.Sprintf("!(%s > %s)", valVar, lit), p+".gt", fmt.Sprintf("value must be greater than %v", *n.Gt), parent, forKey)
		}
		if n.Gte != nil {
			lit := formatNumericLit(*n.Gte)
			e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", valVar, lit), p+".gte", fmt.Sprintf("value must be greater than or equal to %v", *n.Gte), parent, forKey)
		}
	}

	if len(n.In) > 0 {
		e.emitNumericSetCheck(valVar, n.In, false, p+".in", "value must be in list", parent, forKey)
	}
	if len(n.NotIn) > 0 {
		e.emitNumericSetCheck(valVar, n.NotIn, true, p+".not_in", "value must not be in list", parent, forKey)
	}
}

func (e *fileEmitter) emitNumericSetCheck(valVar string, vals any, negate bool, ruleID, defMsg string, parent *valir.FieldRules, forKey bool) {
	var lits []string
	switch s := vals.(type) {
	case []float32:
		for _, v := range s {
			lits = append(lits, formatNumericLit(v))
		}
	case []float64:
		for _, v := range s {
			lits = append(lits, formatNumericLit(v))
		}
	case []int32:
		for _, v := range s {
			lits = append(lits, formatNumericLit(v))
		}
	case []int64:
		for _, v := range s {
			lits = append(lits, formatNumericLit(v))
		}
	case []uint32:
		for _, v := range s {
			lits = append(lits, formatNumericLit(v))
		}
	case []uint64:
		for _, v := range s {
			lits = append(lits, formatNumericLit(v))
		}
	}
	g := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, ruleID)
	msg := resolveMessage(parent, ruleID, defMsg)
	rp := e.rulePathPrefix + ruleID
	g.P("\tswitch ", valVar, " {")
	g.P("\tcase ", joinComma(lits), ":")
	if negate {
		g.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
	}
	if !negate {
		g.P("\tdefault:")
		g.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
	}
	g.P("\t}")
}

func (e *fileEmitter) emitStringRules(valVar string, s *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	g := e.g
	if s.Const != nil {
		e.emitViolationIf(fmt.Sprintf("%s != %s", valVar, strconv.Quote(*s.Const)), "string.const", fmt.Sprintf("value must equal %q", *s.Const), parent, forKey)
	}
	if s.Len != nil || s.MinLen != nil || s.MaxLen != nil {
		lenVar := e.nextVar("_rlen")
		g.P("\t", lenVar, " := ", rtIdent(g, "UTF8Len"), "(", valVar, ")")
		if s.Len != nil {
			e.emitViolationIf(fmt.Sprintf("%s != %d", lenVar, *s.Len), "string.len", fmt.Sprintf("value length must be %d characters", *s.Len), parent, forKey)
		}
		if s.MinLen != nil {
			e.emitViolationIf(fmt.Sprintf("%s < %d", lenVar, *s.MinLen), "string.min_len", fmt.Sprintf("value length must be at least %d characters", *s.MinLen), parent, forKey)
		}
		if s.MaxLen != nil {
			e.emitViolationIf(fmt.Sprintf("%s > %d", lenVar, *s.MaxLen), "string.max_len", fmt.Sprintf("value length must be at most %d characters", *s.MaxLen), parent, forKey)
		}
	}
	if s.LenBytes != nil {
		e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) != %d", valVar, *s.LenBytes), "string.len_bytes", fmt.Sprintf("value length must be %d bytes", *s.LenBytes), parent, forKey)
	}
	if s.MinBytes != nil {
		e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) < %d", valVar, *s.MinBytes), "string.min_bytes", fmt.Sprintf("value length must be at least %d bytes", *s.MinBytes), parent, forKey)
	}
	if s.MaxBytes != nil {
		e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) > %d", valVar, *s.MaxBytes), "string.max_bytes", fmt.Sprintf("value length must be at most %d bytes", *s.MaxBytes), parent, forKey)
	}
	if s.PatternAssetID != "" {
		e.emitViolationIf(fmt.Sprintf("!%s.MatchString(%s)", e.reVar(s.PatternAssetID), valVar), "string.pattern", "value does not match regex pattern", parent, forKey)
	}
	if s.Prefix != nil {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, %s)", stdIdent(g, stringsPkgPath, "HasPrefix"), valVar, strconv.Quote(*s.Prefix)), "string.prefix", fmt.Sprintf("value does not have prefix %q", *s.Prefix), parent, forKey)
	}
	if s.Suffix != nil {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, %s)", stdIdent(g, stringsPkgPath, "HasSuffix"), valVar, strconv.Quote(*s.Suffix)), "string.suffix", fmt.Sprintf("value does not have suffix %q", *s.Suffix), parent, forKey)
	}
	if s.Contains != nil {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, %s)", stdIdent(g, stringsPkgPath, "Contains"), valVar, strconv.Quote(*s.Contains)), "string.contains", fmt.Sprintf("value does not contain substring %q", *s.Contains), parent, forKey)
	}
	if s.NotContains != nil {
		e.emitViolationIf(fmt.Sprintf("%s(%s, %s)", stdIdent(g, stringsPkgPath, "Contains"), valVar, strconv.Quote(*s.NotContains)), "string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *s.NotContains), parent, forKey)
	}
	if len(s.In) > 0 {
		e.emitStringSetCheck(valVar, s.In, false, "string.in", "value must be in list", parent, forKey)
	}
	if len(s.NotIn) > 0 {
		e.emitStringSetCheck(valVar, s.NotIn, true, "string.not_in", "value must not be in list", parent, forKey)
	}

	// Well-known formats (0 allocs; distinguishes *_empty RuleID per protovalidate).
	if s.Email {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsEmail"), valVar), "string.email", "string.email", "value must be a valid email address", parent, forKey)
	}
	if s.Hostname {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsHostname"), valVar), "string.hostname", "string.hostname", "value must be a valid hostname", parent, forKey)
	}
	if s.IP {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIP"), valVar), "string.ip", "string.ip", "value must be a valid IP address", parent, forKey)
	}
	if s.IPv4 {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPv4"), valVar), "string.ipv4", "string.ipv4", "value must be a valid IPv4 address", parent, forKey)
	}
	if s.IPv6 {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPv6"), valVar), "string.ipv6", "string.ipv6", "value must be a valid IPv6 address", parent, forKey)
	}
	if s.URI {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsURI"), valVar), "string.uri", "string.uri", "value must be a valid URI", parent, forKey)
	}
	if s.URIRef {
		e.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(g, "IsURIRef"), valVar), "string.uri_ref", "value must be a valid URI reference", parent, forKey)
	}
	if s.Address {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsAddress"), valVar), "string.address", "string.address", "value must be a valid hostname or IP address", parent, forKey)
	}
	if s.UUID {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsUUID"), valVar), "string.uuid", "string.uuid", "value must be a valid UUID", parent, forKey)
	}
	if s.TUUID {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsTUUID"), valVar), "string.tuuid", "string.tuuid", "value must be a valid trimmed UUID", parent, forKey)
	}
	if s.IPWithPrefixLen {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPWithPrefixLen"), valVar), "string.ip_with_prefixlen", "string.ip_with_prefixlen", "value must be a valid IP with prefix length", parent, forKey)
	}
	if s.IPv4WithPrefixLn {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPv4WithPrefixLen"), valVar), "string.ipv4_with_prefixlen", "string.ipv4_with_prefixlen", "value must be a valid IPv4 with prefix length", parent, forKey)
	}
	if s.IPv6WithPrefixLn {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPv6WithPrefixLen"), valVar), "string.ipv6_with_prefixlen", "string.ipv6_with_prefixlen", "value must be a valid IPv6 with prefix length", parent, forKey)
	}
	if s.IPPrefix {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPPrefix"), valVar), "string.ip_prefix", "string.ip_prefix", "value must be a valid IP network prefix", parent, forKey)
	}
	if s.IPv4Prefix {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPv4Prefix"), valVar), "string.ipv4_prefix", "string.ipv4_prefix", "value must be a valid IPv4 network prefix", parent, forKey)
	}
	if s.IPv6Prefix {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsIPv6Prefix"), valVar), "string.ipv6_prefix", "string.ipv6_prefix", "value must be a valid IPv6 network prefix", parent, forKey)
	}
	if s.HostAndPort {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s, true)", rtIdent(g, "IsHostAndPort"), valVar), "string.host_and_port", "string.host_and_port", "value must be a valid host:port", parent, forKey)
	}
	if s.ULID {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsULID"), valVar), "string.ulid", "string.ulid", "value must be a valid ULID", parent, forKey)
	}
	if s.ProtobufFQN {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsProtobufFQN"), valVar), "string.protobuf_fqn", "string.protobuf_fqn", "value must be a valid protobuf FQN", parent, forKey)
	}
	if s.ProtobufDotFQN {
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s)", rtIdent(g, "IsProtobufDotFQN"), valVar), "string.protobuf_dot_fqn", "string.protobuf_dot_fqn", "value must be a valid dot-prefixed protobuf FQN", parent, forKey)
	}
	strict := true
	if s.Strict != nil {
		strict = *s.Strict
	}
	switch s.WellKnownRegex {
	case valir.KnownRegexHTTPHeaderName:
		e.emitStringFormatCheck(valVar, fmt.Sprintf("%s(%s, %t)", rtIdent(g, "IsHTTPHeaderName"), valVar, strict), "string.well_known_regex.header_name", "string.well_known_regex", "value must be a valid HTTP header name", parent, forKey)
	case valir.KnownRegexHTTPHeaderValue:
		e.emitRuleViolationIf(fmt.Sprintf("!%s(%s, %t)", rtIdent(g, "IsHTTPHeaderValue"), valVar, strict), "string.well_known_regex.header_value", "string.well_known_regex", "value must be a valid HTTP header value", parent, forKey)
	}
}

func (e *fileEmitter) emitStringSetCheck(valVar string, vals []string, negate bool, ruleID, defMsg string, parent *valir.FieldRules, forKey bool) {
	g := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, ruleID)
	msg := resolveMessage(parent, ruleID, defMsg)
	rp := e.rulePathPrefix + ruleID
	g.P("\tswitch ", valVar, " {")
	g.P("\tcase ", quotedCSV(vals), ":")
	if negate {
		g.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
	}
	if !negate {
		g.P("\tdefault:")
		g.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
	}
	g.P("\t}")
}

func (e *fileEmitter) emitBytesRules(valVar string, b *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	g := e.g
	if b.HasConst {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, %s)", stdIdent(g, bytesPkgPath, "Equal"), valVar, bytesLit(b.Const)), "bytes.const", "value does not equal required bytes", parent, forKey)
	}
	if b.Len != nil {
		e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) != %d", valVar, *b.Len), "bytes.len", fmt.Sprintf("value length must be %d bytes", *b.Len), parent, forKey)
	}
	if b.MinLen != nil {
		e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) < %d", valVar, *b.MinLen), "bytes.min_len", fmt.Sprintf("value length must be at least %d bytes", *b.MinLen), parent, forKey)
	}
	if b.MaxLen != nil {
		e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) > %d", valVar, *b.MaxLen), "bytes.max_len", fmt.Sprintf("value length must be at most %d bytes", *b.MaxLen), parent, forKey)
	}
	if b.PatternAssetID != "" {
		g.P("\tif !", rtIdent(g, "IsValidUTF8"), "(", valVar, ") {")
		g.P("\t\tst.SetRuntimeError(\"value must be valid UTF-8 to apply regexp\")")
		g.P("\t\treturn")
		g.P("\t}")
		e.emitViolationIf(fmt.Sprintf("!%s.Match(%s)", e.reVar(b.PatternAssetID), valVar), "bytes.pattern", "value does not match regex pattern", parent, forKey)
	}
	if b.HasPrefix {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, %s)", stdIdent(g, bytesPkgPath, "HasPrefix"), valVar, bytesLit(b.Prefix)), "bytes.prefix", "value does not have required prefix", parent, forKey)
	}
	if b.HasSuffix {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, %s)", stdIdent(g, bytesPkgPath, "HasSuffix"), valVar, bytesLit(b.Suffix)), "bytes.suffix", "value does not have required suffix", parent, forKey)
	}
	if b.HasContains {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, %s)", stdIdent(g, bytesPkgPath, "Contains"), valVar, bytesLit(b.Contains)), "bytes.contains", "value does not contain required bytes", parent, forKey)
	}
	if len(b.In) > 0 {
		matchVar := e.nextVar("_bin")
		g.P("\t", matchVar, " := false")
		for _, item := range b.In {
			g.P("\tif ", stdIdent(g, bytesPkgPath, "Equal"), "(", valVar, ", ", bytesLit(item), ") { ", matchVar, " = true }")
		}
		e.emitViolationIf("!"+matchVar, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	if len(b.NotIn) > 0 {
		for _, item := range b.NotIn {
			e.emitViolationIf(fmt.Sprintf("%s(%s, %s)", stdIdent(g, bytesPkgPath, "Equal"), valVar, bytesLit(item)), "bytes.not_in", "value must not be in forbidden list", parent, forKey)
		}
	}
	if b.IP {
		e.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(g, "IsIPBytes"), valVar), "bytes.ip", "value must be a valid IP address", parent, forKey)
	}
	if b.IPv4 {
		e.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(g, "IsIPv4Bytes"), valVar), "bytes.ipv4", "value must be a valid IPv4 address", parent, forKey)
	}
	if b.IPv6 {
		e.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(g, "IsIPv6Bytes"), valVar), "bytes.ipv6", "value must be a valid IPv6 address", parent, forKey)
	}
	if b.UUID {
		code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
		msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
		rp := e.rulePathPrefix + "bytes.uuid"
		g.P("\tif len(", valVar, ") == 0 {")
		g.P("\t\tif st.AddViolation(\"bytes.uuid_empty\", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
		g.P("\t} else if !", rtIdent(g, "IsUUIDBytes"), "(", valVar, ") {")
		g.P("\t\tif st.AddViolation(\"bytes.uuid\", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
		g.P("\t}")
	}
}

func (e *fileEmitter) emitEnumRules(valVar string, pfld *protogen.Field, er *valir.EnumRules, parent *valir.FieldRules, forKey bool) {
	g := e.g
	numVar := fmt.Sprintf("int32(%s)", valVar)
	if er.Const != nil {
		e.emitViolationIf(fmt.Sprintf("%s != %d", numVar, *er.Const), "enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey)
	}
	if er.DefinedOnly && pfld != nil && pfld.Enum != nil {
		mapIdent := g.QualifiedGoIdent(protogen.GoIdent{
			GoName:       pfld.Enum.GoIdent.GoName + "_name",
			GoImportPath: pfld.Enum.GoIdent.GoImportPath,
		})
		e.emitViolationIf(fmt.Sprintf("func() bool { _, ok := %s[%s]; return !ok }()", mapIdent, numVar), "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		e.emitNumericSetCheck(numVar, er.In, false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		e.emitNumericSetCheck(numVar, er.NotIn, true, "enum.not_in", "value must not be in list", parent, forKey)
	}
}

func (e *fileEmitter) emitAnyRules(valVar string, ar *valir.AnyRules, parent *valir.FieldRules, forKey bool) {
	g := e.g
	g.P("\tif ", valVar, " != nil {")
	tuVar := e.nextVar("_tu")
	g.P("\t\t", tuVar, " := ", valVar, ".GetTypeUrl()")
	if len(ar.In) > 0 {
		e.emitStringSetCheck(tuVar, ar.In, false, "any.in", "type URL must be in allowed list", parent, forKey)
	}
	if len(ar.NotIn) > 0 {
		e.emitStringSetCheck(tuVar, ar.NotIn, true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
	}
	g.P("\t}")
}

func (e *fileEmitter) emitDurationRules(valVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	g := e.g
	g.P("\tif ", valVar, " != nil {")
	dVar := e.nextVar("_dur")
	g.P("\t\t", dVar, " := ", valVar, ".AsDuration()")
	if dr.Const != nil {
		e.emitViolationIf(fmt.Sprintf("%s != %s(%d)", dVar, stdIdent(g, timePkgPath, "Duration"), int64(*dr.Const)), "duration.const", "duration must equal required value", parent, forKey)
	}
	hasLow := dr.Gt != nil || dr.Gte != nil
	hasHigh := dr.Lt != nil || dr.Lte != nil
	if hasLow && hasHigh {
		lowVal, lowInc := durBound(dr.Gt, dr.Gte)
		highVal, highInc := durBound(dr.Lt, dr.Lte)
		lowOp := ">"
		if lowInc {
			lowOp = ">="
		}
		highOp := "<"
		if highInc {
			highOp = "<="
		}
		suf := rangeRuleSuffix(lowInc, highInc)
		rpLeaf := "duration.gt"
		if lowInc {
			rpLeaf = "duration.gte"
		}
		if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
			e.emitRuleViolationIf(fmt.Sprintf("!(%s %s %s(%d) && %s %s %s(%d))", dVar, lowOp, stdIdent(g, timePkgPath, "Duration"), int64(lowVal), dVar, highOp, stdIdent(g, timePkgPath, "Duration"), int64(highVal)), "duration."+suf, rpLeaf, "duration out of range", parent, forKey)
		} else {
			e.emitRuleViolationIf(fmt.Sprintf("!(%s %s %s(%d) || %s %s %s(%d))", dVar, lowOp, stdIdent(g, timePkgPath, "Duration"), int64(lowVal), dVar, highOp, stdIdent(g, timePkgPath, "Duration"), int64(highVal)), "duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey)
		}
	} else {
		if dr.Lt != nil {
			e.emitViolationIf(fmt.Sprintf("!(%s < %s(%d))", dVar, stdIdent(g, timePkgPath, "Duration"), int64(*dr.Lt)), "duration.lt", "duration must be less than bound", parent, forKey)
		}
		if dr.Lte != nil {
			e.emitViolationIf(fmt.Sprintf("!(%s <= %s(%d))", dVar, stdIdent(g, timePkgPath, "Duration"), int64(*dr.Lte)), "duration.lte", "duration must be less than or equal to bound", parent, forKey)
		}
		if dr.Gt != nil {
			e.emitViolationIf(fmt.Sprintf("!(%s > %s(%d))", dVar, stdIdent(g, timePkgPath, "Duration"), int64(*dr.Gt)), "duration.gt", "duration must be greater than bound", parent, forKey)
		}
		if dr.Gte != nil {
			e.emitViolationIf(fmt.Sprintf("!(%s >= %s(%d))", dVar, stdIdent(g, timePkgPath, "Duration"), int64(*dr.Gte)), "duration.gte", "duration must be greater than or equal to bound", parent, forKey)
		}
	}
	if len(dr.In) > 0 {
		ns := make([]int64, len(dr.In))
		for i, d := range dr.In {
			ns[i] = int64(d)
		}
		e.emitNumericSetCheck(fmt.Sprintf("int64(%s)", dVar), ns, false, "duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		ns := make([]int64, len(dr.NotIn))
		for i, d := range dr.NotIn {
			ns[i] = int64(d)
		}
		e.emitNumericSetCheck(fmt.Sprintf("int64(%s)", dVar), ns, true, "duration.not_in", "duration must not be in list", parent, forKey)
	}
	g.P("\t}")
}

func (e *fileEmitter) emitTimestampRules(valVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	g := e.g
	g.P("\tif ", valVar, " != nil {")
	tVar := e.nextVar("_ts")
	g.P("\t\t", tVar, " := ", valVar, ".AsTime()")
	if tr.Const != nil {
		e.emitViolationIf(fmt.Sprintf("!%s.Equal(%s)", tVar, timeLit(g, *tr.Const)), "timestamp.const", "timestamp must equal required value", parent, forKey)
	}
	if tr.LtNow {
		e.emitViolationIf(fmt.Sprintf("!%s.Before(st.Now())", tVar), "timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		e.emitViolationIf(fmt.Sprintf("!%s.After(st.Now())", tVar), "timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		wExpr := fmt.Sprintf("%s(%d)", stdIdent(g, timePkgPath, "Duration"), int64(*tr.Within))
		e.emitViolationIf(fmt.Sprintf("(%s.Sub(st.Now()) > %s || st.Now().Sub(%s) > %s)", tVar, wExpr, tVar, wExpr), "timestamp.within", "timestamp must be within duration of now", parent, forKey)
	}
	hasLow := tr.Gt != nil || tr.Gte != nil
	hasHigh := tr.Lt != nil || tr.Lte != nil
	if hasLow && hasHigh {
		lowVal, lowInc := timeBound(tr.Gt, tr.Gte)
		highVal, highInc := timeBound(tr.Lt, tr.Lte)
		lowCheck := fmt.Sprintf("%s.After(%s)", tVar, timeLit(g, lowVal))
		if lowInc {
			lowCheck = fmt.Sprintf("!%s.Before(%s)", tVar, timeLit(g, lowVal))
		}
		highCheck := fmt.Sprintf("%s.Before(%s)", tVar, timeLit(g, highVal))
		if highInc {
			highCheck = fmt.Sprintf("!%s.After(%s)", tVar, timeLit(g, highVal))
		}
		suf := rangeRuleSuffix(lowInc, highInc)
		rpLeaf := "timestamp.gt"
		if lowInc {
			rpLeaf = "timestamp.gte"
		}
		if lowVal.Before(highVal) || (lowVal.Equal(highVal) && lowInc && highInc) {
			e.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowCheck, highCheck), "timestamp."+suf, rpLeaf, "timestamp out of range", parent, forKey)
		} else {
			e.emitRuleViolationIf(fmt.Sprintf("!(%s || %s)", lowCheck, highCheck), "timestamp."+suf+"_exclusive", rpLeaf, "timestamp must be outside range", parent, forKey)
		}
	} else {
		if tr.Lt != nil {
			e.emitViolationIf(fmt.Sprintf("!%s.Before(%s)", tVar, timeLit(g, *tr.Lt)), "timestamp.lt", "timestamp must be before bound", parent, forKey)
		}
		if tr.Lte != nil {
			e.emitViolationIf(fmt.Sprintf("%s.After(%s)", tVar, timeLit(g, *tr.Lte)), "timestamp.lte", "timestamp must be at or before bound", parent, forKey)
		}
		if tr.Gt != nil {
			e.emitViolationIf(fmt.Sprintf("!%s.After(%s)", tVar, timeLit(g, *tr.Gt)), "timestamp.gt", "timestamp must be after bound", parent, forKey)
		}
		if tr.Gte != nil {
			e.emitViolationIf(fmt.Sprintf("%s.Before(%s)", tVar, timeLit(g, *tr.Gte)), "timestamp.gte", "timestamp must be at or after bound", parent, forKey)
		}
	}
	g.P("\t}")
}

func (e *fileEmitter) emitFieldMaskRules(valVar string, fmr *valir.FieldMaskRules, parent *valir.FieldRules, forKey bool) {
	g := e.g
	g.P("\tif ", valVar, " != nil {")
	pVar := e.nextVar("_fmp")
	g.P("\t\t", pVar, " := ", valVar, ".GetPaths()")
	if fmr.HasConst {
		e.emitViolationIf(fmt.Sprintf("!%s(%s, []string{%s})", rtIdent(g, "FieldMaskEqual"), pVar, quotedCSV(fmr.Const)), "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		g.P("\t\tfor _, _p := range ", pVar, " {")
		e.emitViolationIf(fmt.Sprintf("!%s(_p, []string{%s})", rtIdent(g, "FieldMaskMatchesAny"), quotedCSV(fmr.In)), "field_mask.in", "field mask contains disallowed path", parent, forKey)
		g.P("\t\t}")
	}
	if len(fmr.NotIn) > 0 {
		g.P("\t\tfor _, _p := range ", pVar, " {")
		e.emitViolationIf(fmt.Sprintf("%s(_p, []string{%s})", rtIdent(g, "FieldMaskMatchesAny"), quotedCSV(fmr.NotIn)), "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
		g.P("\t\t}")
	}
	g.P("\t}")
}

func (e *fileEmitter) emitRepeatedValidation(valVar string, fld *valir.Field, pfld *protogen.Field, r *valir.FieldRules, hasRepeatedMsg bool) {
	g := e.g
	var rr *valir.RepeatedRules
	if r != nil {
		rr = r.Repeated
	}
	if rr != nil {
		if rr.MinItems != nil {
			e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) < %d", valVar, *rr.MinItems), "repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), r, false)
		}
		if rr.MaxItems != nil {
			e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) > %d", valVar, *rr.MaxItems), "repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), r, false)
		}
		if rr.Unique {
			if fld.Kind == protoreflect.BytesKind {
				e.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(g, "UniqueBytes"), valVar), "repeated.unique", "repeated value must contain unique items", r, false)
			} else if !isMsgOrGroup(fld.Kind) {
				e.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(g, "UniqueComparable"), valVar), "repeated.unique", "repeated value must contain unique items", r, false)
			}
		}
	}

	itemsRules := (*valir.FieldRules)(nil)
	if rr != nil {
		itemsRules = rr.Items
	}
	skipItems := itemsRules != nil && (itemsRules.Ignore == valir.IgnoreAlways || itemsRules.PGVMessageSkip)
	if skipItems {
		return
	}
	if !hasExecutableElemRule(itemsRules, isMsgOrGroup(fld.Kind)) && !hasRepeatedMsg {
		return
	}

	idxVar := e.nextVar("_i")
	itemVar := e.nextVar("_item")
	g.P("\t\tfor ", idxVar, ", ", itemVar, " := range ", valVar, " {")
	g.P("\t\t\tst.SetTopIndex(uint64(", idxVar, "))")
	if itemsRules != nil {
		e.withRulePrefix("repeated.items.", func() {
			if itemsRules.Required && isMsgOrGroup(fld.Kind) {
				code, _ := valir.ResolveCode(e.irFile.CodePrefix, itemsRules.Code, itemsRules.RuleCodes, "required")
				msg := resolveMessage(itemsRules, "required", "value is required")
				g.P("\t\t\tif ", itemVar, " == nil {")
				g.P("\t\t\t\tst.AddViolation(\"required\", ", strconv.Quote(e.rulePathPrefix+"required"), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", false, ", itemsRules.Shadow, ")")
				g.P("\t\t\t\tif st.Stop() { break }")
				g.P("\t\t\t\tcontinue")
				g.P("\t\t\t}")
			}
			if fld.IsWrapper {
				g.P("\t\t\tif ", itemVar, " != nil {")
				wVar := e.nextVar("_iw")
				g.P("\t\t\t\t", wVar, " := ", itemVar, ".GetValue()")
				e.emitValueRules(wVar, fld.WrapperKind, "", pfld, itemsRules, false)
				e.emitFieldCELRules(wVar, fld.Descriptor, itemsRules, false)
				g.P("\t\t\t}")
			} else {
				if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(fld.Kind) {
					g.P("\t\t\tif ", nonZeroExpr(itemVar, fld.Kind), " {")
					e.emitValueRules(itemVar, fld.Kind, fld.MessageName, pfld, itemsRules, false)
					e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
					g.P("\t\t\t}")
				} else {
					e.emitValueRules(itemVar, fld.Kind, fld.MessageName, pfld, itemsRules, false)
					e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
				}
			}
		})
	}
	if hasRepeatedMsg {
		e.emitSubMessageCall(itemVar, pfld.Message)
	}
	g.P("\t\t\tif st.Stop() { break }")
	g.P("\t\t}")
	g.P("\t\tst.ClearTopSubscript()")
}

func (e *fileEmitter) emitMapValidation(valVar string, fld *valir.Field, pfld *protogen.Field, r *valir.FieldRules, hasMapValMsg bool) {
	g := e.g
	var mr *valir.MapRules
	if r != nil {
		mr = r.Map
	}
	if mr != nil {
		if mr.MinPairs != nil {
			e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) < %d", valVar, *mr.MinPairs), "map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), r, false)
		}
		if mr.MaxPairs != nil {
			e.emitViolationIf(fmt.Sprintf("uint64(len(%s)) > %d", valVar, *mr.MaxPairs), "map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), r, false)
		}
	}

	var keyRules, valRules *valir.FieldRules
	var noSparse bool
	if mr != nil {
		keyRules, valRules, noSparse = mr.Keys, mr.Values, mr.NoSparse
	}
	hasKeyChecks := keyRules != nil && hasExecutableElemRule(keyRules, false) && keyRules.Ignore != valir.IgnoreAlways
	skipVal := valRules != nil && (valRules.Ignore == valir.IgnoreAlways || valRules.PGVMessageSkip)
	hasValChecks := !skipVal && (hasExecutableElemRule(valRules, isMsgOrGroup(fld.Descriptor.MapValue().Kind())) || hasMapValMsg || noSparse)
	if !hasKeyChecks && !hasValChecks {
		return
	}

	kVar := e.nextVar("_mk")
	vVar := ""
	keyFD := fld.Descriptor.MapKey()
	valFD := fld.Descriptor.MapValue()

	var mapValPF *protogen.Field
	if pfld != nil && pfld.Message != nil && len(pfld.Message.Fields) >= 2 {
		mapValPF = pfld.Message.Fields[1]
	}

	if hasValChecks {
		vVar = e.nextVar("_mv")
		g.P("\t\tfor ", kVar, ", ", vVar, " := range ", valVar, " {")
	} else {
		g.P("\t\tfor ", kVar, " := range ", valVar, " {")
	}
	switch keyFD.Kind() {
	case protoreflect.StringKind:
		g.P("\t\t\tst.SetTopStringKey(", kVar, ")")
	case protoreflect.BoolKind:
		g.P("\t\t\tst.SetTopBoolKey(", kVar, ")")
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind, protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		g.P("\t\t\tst.SetTopUintKey(uint64(", kVar, "))")
	default:
		g.P("\t\t\tst.SetTopIntKey(int64(", kVar, "))")
	}

	if hasKeyChecks {
		e.withRulePrefix("map.keys.", func() {
			if keyRules.Ignore == valir.IgnoreIfZeroValue {
				g.P("\t\t\tif ", nonZeroExpr(kVar, keyFD.Kind()), " {")
				e.emitValueRules(kVar, keyFD.Kind(), "", nil, keyRules, true)
				e.emitFieldCELRules(kVar, keyFD, keyRules, true)
				g.P("\t\t\t}")
			} else {
				e.emitValueRules(kVar, keyFD.Kind(), "", nil, keyRules, true)
				e.emitFieldCELRules(kVar, keyFD, keyRules, true)
			}
		})
	}
	if hasValChecks {
		if noSparse && valFD.Kind() == protoreflect.MessageKind {
			e.emitViolationIf(fmt.Sprintf("%s == nil", vVar), "map.no_sparse", "map value must not be nil", r, false)
		}
		if valRules != nil {
			e.withRulePrefix("map.values.", func() {
				if valRules.Required && isMsgOrGroup(valFD.Kind()) {
					code, _ := valir.ResolveCode(e.irFile.CodePrefix, valRules.Code, valRules.RuleCodes, "required")
					msg := resolveMessage(valRules, "required", "value is required")
					g.P("\t\t\tif ", vVar, " == nil {")
					g.P("\t\t\t\tst.AddViolation(\"required\", ", strconv.Quote(e.rulePathPrefix+"required"), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", false, ", valRules.Shadow, ")")
					g.P("\t\t\t\tif st.Stop() { break }")
					g.P("\t\t\t\tcontinue")
					g.P("\t\t\t}")
				}
				if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(valFD.Kind()) {
					g.P("\t\t\tif ", nonZeroExpr(vVar, valFD.Kind()), " {")
					e.emitValueRules(vVar, valFD.Kind(), fld.MessageName, mapValPF, valRules, false)
					e.emitFieldCELRules(vVar, valFD, valRules, false)
					g.P("\t\t\t}")
				} else {
					e.emitValueRules(vVar, valFD.Kind(), fld.MessageName, mapValPF, valRules, false)
					e.emitFieldCELRules(vVar, valFD, valRules, false)
				}
			})
		}
		if hasMapValMsg && mapValPF != nil {
			e.emitSubMessageCall(vVar, mapValPF.Message)
		}
	}
	g.P("\t\t\tif st.Stop() { break }")
	g.P("\t\t}")
	g.P("\t\tst.ClearTopSubscript()")
}

func (e *fileEmitter) emitStringFormatCheck(valVar, validExpr, ruleID, rulePathLeaf, defMsg string, r *valir.FieldRules, forKey bool) {
	g := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, r.Code, r.RuleCodes, ruleID)
	msg := resolveMessage(r, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	g.P("\tif ", valVar, " == \"\" {")
	g.P("\t\tif st.AddViolation(", strconv.Quote(ruleID+"_empty"), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", r.Shadow, ") { return }")
	g.P("\t} else if !", validExpr, " {")
	g.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", r.Shadow, ") { return }")
	g.P("\t}")
}

func (e *fileEmitter) emitViolationIf(cond, ruleID, defMsg string, r *valir.FieldRules, forKey bool) {
	e.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, r, forKey)
}

func (e *fileEmitter) emitRuleViolationIf(cond, ruleID, rulePathLeaf, defMsg string, r *valir.FieldRules, forKey bool) {
	g := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, r.Code, r.RuleCodes, ruleID)
	msg := resolveMessage(r, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	g.P("\tif ", cond, " {")
	g.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", r.Shadow, ") { return }")
	g.P("\t}")
}

func resolveMessage(r *valir.FieldRules, ruleID, defMsg string) string {
	if r != nil {
		if m, ok := r.RuleMessages[ruleID]; ok && m != "" {
			return m
		}
		if r.ErrorMessage != "" {
			return r.ErrorMessage
		}
	}
	return defMsg
}

func fieldPathElemLiteral(g *protogen.GeneratedFile, fld *valir.Field) string {
	if fld.IsMap {
		return fmt.Sprintf("%s{FieldNumber: %d, FieldName: %s, FieldType: %d, KeyType: %d, ValueType: %d}",
			rtIdent(g, "FieldPathElement"),
			fld.Number, strconv.Quote(fld.Name), int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()), int32(fld.Descriptor.MapValue().Kind()),
		)
	}
	return fmt.Sprintf("%s{FieldNumber: %d, FieldName: %s, FieldType: %d}",
		rtIdent(g, "FieldPathElement"),
		fld.Number, strconv.Quote(fld.Name), int32(fld.Kind),
	)
}

func formatNumericLit[T valir.NumericType](v T) string {
	switch x := any(v).(type) {
	case float32:
		if math.IsNaN(float64(x)) {
			return "float32(0)"
		}
		return strconv.FormatFloat(float64(x), 'g', -1, 32)
	case float64:
		if math.IsNaN(x) {
			return "float64(0)"
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	default:
		return fmt.Sprint(v)
	}
}

func boundVal[T valir.NumericType](excl, incl *T) (T, bool) {
	if incl != nil {
		return *incl, true
	}
	return *excl, false
}

func durBound(excl, incl *time.Duration) (time.Duration, bool) {
	if incl != nil {
		return *incl, true
	}
	return *excl, false
}

func timeBound(excl, incl *time.Time) (time.Time, bool) {
	if incl != nil {
		return *incl, true
	}
	return *excl, false
}

func timeLit(g *protogen.GeneratedFile, t time.Time) string {
	return fmt.Sprintf("%s(%d, %d)", stdIdent(g, timePkgPath, "Unix"), t.Unix(), t.Nanosecond())
}

func invertOp(op string) string {
	switch op {
	case "<":
		return ">="
	case "<=":
		return ">"
	case ">":
		return "<="
	case ">=":
		return "<"
	default:
		return op
	}
}

func rangeRuleSuffix(lowInc, highInc bool) string {
	switch {
	case lowInc && highInc:
		return "gte_lte"
	case lowInc && !highInc:
		return "gte_lt"
	case !lowInc && highInc:
		return "gt_lte"
	default:
		return "gt_lt"
	}
}

func bytesLit(b []byte) string {
	if len(b) == 0 {
		return "[]byte(nil)"
	}
	return "[]byte(" + strconv.Quote(string(b)) + ")"
}

func quotedCSV(ss []string) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strconv.Quote(s)
	}
	return joinComma(out)
}

func joinComma(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	res := parts[0]
	for i := 1; i < len(parts); i++ {
		res += ", " + parts[i]
	}
	return res
}

func skipKey(fields []string) string {
	return quotedCSV(fields)
}

func collectSkipAssets(f *valir.File, fileHash string) ([]skipAsset, map[string]string) {
	var assets []skipAsset
	byKey := make(map[string]string)
	add := func(fields []string) {
		if len(fields) == 0 {
			return
		}
		k := skipKey(fields)
		if _, exists := byKey[k]; exists {
			return
		}
		id := fmt.Sprintf("_evSkip_%s_%d", fileHash, len(assets)+1)
		byKey[k] = id
		assets = append(assets, skipAsset{ID: id, Fields: fields})
	}
	var walk func(m *valir.Message)
	walk = func(m *valir.Message) {
		for _, fld := range m.Fields {
			if fld.Rules != nil {
				add(fld.Rules.SkippedFields)
			}
		}
		for _, nr := range m.NestedRules {
			if nr.Rules != nil {
				add(nr.Rules.SkippedFields)
			}
		}
		for _, nm := range m.Nested {
			walk(nm)
		}
	}
	for _, m := range f.Messages {
		walk(m)
	}
	return assets, byKey
}

func hasCompiledCEL(r *valir.FieldRules) bool {
	if r == nil {
		return false
	}
	for _, c := range r.CEL {
		if c.Compiled != nil {
			return true
		}
	}
	for _, pr := range r.Predefined {
		for _, c := range pr.Rules {
			if c.Compiled != nil {
				return true
			}
		}
	}
	return false
}

func hasNumericExec[T valir.NumericType](n *valir.NumericRules[T]) bool {
	return n != nil && (n.Const != nil || n.Lt != nil || n.Lte != nil || n.Gt != nil || n.Gte != nil ||
		len(n.In) > 0 || len(n.NotIn) > 0 || (n.Finite != nil && *n.Finite))
}

func hasExecutableValueRules(r *valir.FieldRules) bool {
	if r == nil {
		return false
	}
	switch {
	case hasNumericExec(r.Float), hasNumericExec(r.Double), hasNumericExec(r.Int32),
		hasNumericExec(r.Int64), hasNumericExec(r.UInt32), hasNumericExec(r.UInt64):
		return true
	case r.Bool != nil && r.Bool.Const != nil:
		return true
	case r.String != nil:
		s := r.String
		return s.Const != nil || s.Len != nil || s.MinLen != nil || s.MaxLen != nil ||
			s.LenBytes != nil || s.MinBytes != nil || s.MaxBytes != nil ||
			s.PatternAssetID != "" || s.Prefix != nil || s.Suffix != nil ||
			s.Contains != nil || s.NotContains != nil || len(s.In) > 0 || len(s.NotIn) > 0 ||
			s.Email || s.Hostname || s.IP || s.IPv4 || s.IPv6 || s.URI || s.URIRef ||
			s.Address || s.UUID || s.TUUID || s.IPWithPrefixLen || s.IPv4WithPrefixLn ||
			s.IPv6WithPrefixLn || s.IPPrefix || s.IPv4Prefix || s.IPv6Prefix ||
			s.HostAndPort || s.ULID || s.ProtobufFQN || s.ProtobufDotFQN ||
			s.WellKnownRegex != valir.KnownRegexUnspecified
	case r.Bytes != nil:
		b := r.Bytes
		return b.HasConst || b.Len != nil || b.MinLen != nil || b.MaxLen != nil ||
			b.PatternAssetID != "" || b.HasPrefix || b.HasSuffix || b.HasContains ||
			len(b.In) > 0 || len(b.NotIn) > 0 || b.IP || b.IPv4 || b.IPv6 || b.UUID
	case r.Enum != nil:
		return r.Enum.Const != nil || r.Enum.DefinedOnly || len(r.Enum.In) > 0 || len(r.Enum.NotIn) > 0
	case r.Any != nil:
		return len(r.Any.In) > 0 || len(r.Any.NotIn) > 0
	case r.Duration != nil:
		d := r.Duration
		return d.Const != nil || d.Lt != nil || d.Lte != nil || d.Gt != nil || d.Gte != nil || len(d.In) > 0 || len(d.NotIn) > 0
	case r.Timestamp != nil:
		t := r.Timestamp
		return t.Const != nil || t.Lt != nil || t.Lte != nil || t.LtNow || t.Gt != nil || t.Gte != nil || t.GtNow || t.Within != nil
	case r.FieldMask != nil:
		fm := r.FieldMask
		return fm.HasConst || len(fm.In) > 0 || len(fm.NotIn) > 0
	}
	return false
}

func hasExecutableRepeatedRules(r *valir.FieldRules, itemIsMsg bool) bool {
	if r == nil || r.Repeated == nil {
		return false
	}
	rr := r.Repeated
	return rr.MinItems != nil || rr.MaxItems != nil || rr.Unique || hasExecutableElemRule(rr.Items, itemIsMsg)
}

func hasExecutableMapRules(r *valir.FieldRules, valIsMsg bool) bool {
	if r == nil || r.Map == nil {
		return false
	}
	mr := r.Map
	return mr.MinPairs != nil || mr.MaxPairs != nil || mr.NoSparse ||
		hasExecutableElemRule(mr.Keys, false) || hasExecutableElemRule(mr.Values, valIsMsg)
}

func hasExecutableElemRule(r *valir.FieldRules, isMsg bool) bool {
	if r == nil || r.Ignore == valir.IgnoreAlways || r.PGVMessageSkip {
		return false
	}
	return (isMsg && r.Required) || hasExecutableValueRules(r) || hasCompiledCEL(r)
}

func isMsgOrGroup(k protoreflect.Kind) bool {
	return k == protoreflect.MessageKind || k == protoreflect.GroupKind
}

func isWKTLeaf(fullName string) bool {
	switch fullName {
	case "google.protobuf.Timestamp",
		"google.protobuf.Duration",
		"google.protobuf.Any",
		"google.protobuf.FieldMask",
		"google.protobuf.Empty",
		"google.protobuf.Struct",
		"google.protobuf.Value",
		"google.protobuf.ListValue":
		return true
	default:
		return false
	}
}

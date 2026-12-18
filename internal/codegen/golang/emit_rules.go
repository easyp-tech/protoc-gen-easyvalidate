package golang

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func (e *fileEmitter) emitFieldWithImplicitIgnore(
	_ *valir.Message,
	fld *valir.Field,
	pfld *protogen.Field,
	ctxIndex map[string]uint,
	inMessageOneof bool,
) {
	e.emitFieldOnRecv("m", fld, pfld, ctxIndex, inMessageOneof)
}

func (e *fileEmitter) emitFieldOnRecv(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	ctxIndex map[string]uint,
	inMessageOneof bool,
) {
	rules := fld.Rules
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg := fieldMessageFlags(fld)

	if rules == nil && !hasNestedMsg && !hasRepeatedMsg && !hasMapValMsg {
		return
	}
	if rules != nil && (rules.Ignore == valir.IgnoreAlways || rules.PGVMessageSkip) {
		return
	}

	gen := e.g
	var reqCtxs, skipCtxs []string
	var shadow bool
	if rules != nil {
		reqCtxs, skipCtxs, shadow = rules.Contexts, rules.SkipContexts, rules.Shadow
	}

	e.emitContextWrapper(ctxIndex, reqCtxs, skipCtxs, shadow, func() {
		gen.P("\tif !st.ShouldSkipField(", strconv.Quote(fld.Name), ") {")
		gen.P("\t\tst.PushField(", fieldPathElemLiteral(gen, fld), ")")

		hasSkips := rules != nil && len(rules.SkippedFields) > 0
		if hasSkips {
			gen.P("\t\tst.PushSkips(", e.skipVarByKey[skipKey(rules.SkippedFields)], ")")
		}

		e.emitFieldBody(recv, fld, pfld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof)

		if hasSkips {
			gen.P("\t\tst.PopSkips()")
		}
		gen.P("\t\tst.PopField()")
		gen.P("\t\tif st.Stop() { return }")
		gen.P("\t}")
	})
}

func fieldMessageFlags(fld *valir.Field) (bool, bool, bool) {
	isValidatedMsg := isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)
	hasNestedMsg := !fld.IsMap && fld.Cardinality != protoreflect.Repeated && isValidatedMsg
	hasRepeatedMsg := !fld.IsMap && fld.Cardinality == protoreflect.Repeated && isValidatedMsg
	hasMapValMsg := fld.IsMap && fld.MessageName != "" && !isWKTLeaf(fld.MessageName)

	return hasNestedMsg, hasRepeatedMsg, hasMapValMsg
}

func (e *fileEmitter) emitFieldBody(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof bool,
) {
	if rules != nil && rules.Required {
		e.emitRequiredFieldBody(recv, fld, pfld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)

		return
	}

	skipCheck := e.buildFieldSkipCheck(recv, fld, pfld, rules, inMessageOneof)
	if skipCheck != "" {
		e.g.P("\t\tif ", skipCheck, " {")
		e.emitPresentFieldValidation(recv, fld, pfld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
		e.g.P("\t\t}")

		return
	}
	e.emitPresentFieldValidation(recv, fld, pfld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
}

func (e *fileEmitter) emitRequiredFieldBody(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	gen := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, "required")
	msg := resolveMessage(rules, "required", "value is required")

	var presentExpr string
	switch {
	case fld.OneofName != "":
		presentExpr = e.acc.HasOneofMember(gen, recv, pfld)
	case fld.HasPresence || fld.IsMap || fld.Cardinality == protoreflect.Repeated:
		presentExpr = e.acc.HasField(gen, recv, pfld)
	default:
		presentExpr = nonZeroExpr(e.acc.ReadField(recv, pfld), fld.Kind)
	}
	gen.P("\t\tif !(", presentExpr, ") {")
	gen.P("\t\t\tst.AddViolation(\"required\", ", strconv.Quote(e.rulePathPrefix+"required"), ", ",
		strconv.Quote(code), ", ", strconv.Quote(msg), ", false, ", rules.Shadow, ")")
	gen.P("\t\t} else {")
	e.emitPresentFieldValidation(recv, fld, pfld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
	gen.P("\t\t}")
}

func (e *fileEmitter) buildFieldSkipCheck(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	inMessageOneof bool,
) string {
	gen := e.g
	ignoreZero := (rules != nil && rules.Ignore == valir.IgnoreIfZeroValue) ||
		(inMessageOneof && (rules == nil || rules.Ignore == valir.IgnoreUnspecified))
	pgvZeroSuffix := ""
	if ignoreZero && rules != nil && rules.PGVCompat && !isMsgOrGroup(fld.Kind) {
		pgvZeroSuffix = " && " + nonZeroExpr(e.acc.ReadField(recv, pfld), fld.Kind)
	}

	switch {
	case fld.OneofName != "":
		return e.acc.HasOneofMember(gen, recv, pfld) + pgvZeroSuffix
	case fld.HasPresence:
		return e.acc.HasField(gen, recv, pfld) + pgvZeroSuffix
	case ignoreZero:
		if fld.IsMap || fld.Cardinality == protoreflect.Repeated {
			return "len(" + e.acc.ReadField(recv, pfld) + ") > 0"
		}
		if !isMsgOrGroup(fld.Kind) {
			return nonZeroExpr(e.acc.ReadField(recv, pfld), fld.Kind)
		}
	}

	return ""
}

func (e *fileEmitter) emitPresentFieldValidation(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	if fld.IsWrapper && !fld.IsMap && fld.Cardinality != protoreflect.Repeated {
		e.emitWrapperFieldValidation(recv, fld, pfld, rules)

		return
	}
	if fld.IsMap {
		e.emitMapFieldValidation(recv, fld, pfld, rules, hasMapValMsg)

		return
	}
	if fld.Cardinality == protoreflect.Repeated {
		e.emitRepeatedFieldValidation(recv, fld, pfld, rules, hasRepeatedMsg)

		return
	}

	hasVal := rules != nil && hasExecutableValueRules(rules)
	hasCEL := rules != nil && hasCompiledCEL(rules)
	if !hasVal && !hasCEL && !hasNestedMsg {
		return
	}
	valVar := e.nextVar("_v")
	e.g.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
	if hasVal {
		e.emitValueRules(valVar, fld.Kind, fld.MessageName, pfld, rules, false)
	}
	if hasCEL {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
	if hasNestedMsg {
		e.emitSubMessageCall(valVar, pfld.Message)
	}
}

func (e *fileEmitter) emitWrapperFieldValidation(recv string, fld *valir.Field, pfld *protogen.Field, rules *valir.FieldRules) {
	if rules == nil || (!hasExecutableValueRules(rules) && !hasCompiledCEL(rules)) {
		return
	}
	gen := e.g
	valVar := e.nextVar("_v")
	gen.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
	gen.P("\t\tif ", valVar, " != nil {")
	unwrapped := e.nextVar("_w")
	gen.P("\t\t\t", unwrapped, " := ", valVar, ".GetValue()")
	if rules.Ignore == valir.IgnoreIfZeroValue {
		gen.P("\t\t\tif ", nonZeroExpr(unwrapped, fld.WrapperKind), " {")
		e.emitValueRules(unwrapped, fld.WrapperKind, "", pfld, rules, false)
		e.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
		gen.P("\t\t\t}")
	} else {
		e.emitValueRules(unwrapped, fld.WrapperKind, "", pfld, rules, false)
		e.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
	}
	gen.P("\t\t}")
}

func (e *fileEmitter) emitMapFieldValidation(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	skipMapVal := rules != nil && rules.Map != nil && rules.Map.Values != nil &&
		(rules.Map.Values.Ignore == valir.IgnoreAlways || rules.Map.Values.PGVMessageSkip)
	effMapValMsg := hasMapValMsg && !skipMapVal
	valIsMsg := isMsgOrGroup(fld.Descriptor.MapValue().Kind())
	if !effMapValMsg && (rules == nil || (!hasExecutableMapRules(rules, valIsMsg) && !hasCompiledCEL(rules))) {
		return
	}
	valVar := e.nextVar("_v")
	e.g.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
	e.emitMapValidation(valVar, fld, pfld, rules, effMapValMsg)
	if rules != nil {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
}

func (e *fileEmitter) emitRepeatedFieldValidation(
	recv string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	hasRepeatedMsg bool,
) {
	skipRepItems := rules != nil && rules.Repeated != nil && rules.Repeated.Items != nil &&
		(rules.Repeated.Items.Ignore == valir.IgnoreAlways || rules.Repeated.Items.PGVMessageSkip)
	effRepMsg := hasRepeatedMsg && !skipRepItems
	itemIsMsg := isMsgOrGroup(fld.Kind)
	if !effRepMsg && (rules == nil || (!hasExecutableRepeatedRules(rules, itemIsMsg) && !hasCompiledCEL(rules))) {
		return
	}
	valVar := e.nextVar("_v")
	e.g.P("\t\t", valVar, " := ", e.acc.ReadField(recv, pfld))
	e.emitRepeatedValidation(valVar, fld, pfld, rules, effRepMsg)
	if rules != nil {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
}

func (e *fileEmitter) emitSubMessageCall(valVar string, subPM *protogen.Message) {
	gen := e.g
	gen.P("\t\tif ", valVar, " != nil && !st.Stop() {")
	if subPM != nil && subPM.GoIdent.GoImportPath == e.pf.GoImportPath {
		// Same package: direct zero-overhead static call.
		gen.P("\t\t\t", valVar, ".ValidateWithState(st)")
	} else {
		// Cross-package: interface check avoids hard coupling if imported proto wasn't generated with easyvalidate.
		gen.P("\t\t\tif _sv, ok := any(", valVar, ").(interface{ ValidateWithState(*", rtIdent(gen, "State"), ") }); ok {")
		gen.P("\t\t\t\t_sv.ValidateWithState(st)")
		gen.P("\t\t\t}")
	}
	gen.P("\t\t}")
}

func (e *fileEmitter) emitFieldCELRules(valVar string, fd protoreflect.FieldDescriptor, rules *valir.FieldRules, forKey bool) {
	for _, cr := range rules.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitCELCheck(valVar, nil, fd, cr, forKey)
	}
	for _, pr := range rules.Predefined {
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
	_ protoreflect.Kind,
	_ string,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	forKey bool,
) {
	if rules == nil {
		return
	}
	if e.emitNumericValueRules(valVar, rules, forKey) {
		return
	}
	e.emitNonNumericValueRules(valVar, pfld, rules, forKey)
}

func (e *fileEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
	switch {
	case rules.Float != nil:
		emitNumericRules(e, valVar, rules.Float, rules, forKey, true)
	case rules.Double != nil:
		emitNumericRules(e, valVar, rules.Double, rules, forKey, true)
	case rules.Int32 != nil:
		emitNumericRules(e, valVar, rules.Int32, rules, forKey, false)
	case rules.Int64 != nil:
		emitNumericRules(e, valVar, rules.Int64, rules, forKey, false)
	case rules.UInt32 != nil:
		emitNumericRules(e, valVar, rules.UInt32, rules, forKey, false)
	case rules.UInt64 != nil:
		emitNumericRules(e, valVar, rules.UInt64, rules, forKey, false)
	default:
		return false
	}

	return true
}

func (e *fileEmitter) emitNonNumericValueRules(valVar string, pfld *protogen.Field, rules *valir.FieldRules, forKey bool) {
	switch {
	case rules.Bool != nil:
		if rules.Bool.Const != nil {
			e.emitViolationIf(
				fmt.Sprintf("%s != %t", valVar, *rules.Bool.Const),
				"bool.const",
				fmt.Sprintf("value must equal %t", *rules.Bool.Const),
				rules, forKey,
			)
		}
	case rules.String != nil:
		e.emitStringRules(valVar, rules.String, rules, forKey)
	case rules.Bytes != nil:
		e.emitBytesRules(valVar, rules.Bytes, rules, forKey)
	case rules.Enum != nil:
		e.emitEnumRules(valVar, pfld, rules.Enum, rules, forKey)
	case rules.Any != nil:
		e.emitAnyRules(valVar, rules.Any, rules, forKey)
	case rules.Duration != nil:
		e.emitDurationRules(valVar, rules.Duration, rules, forKey)
	case rules.Timestamp != nil:
		e.emitTimestampRules(valVar, rules.Timestamp, rules, forKey)
	case rules.FieldMask != nil:
		e.emitFieldMaskRules(valVar, rules.FieldMask, rules, forKey)
	}
}

func emitNumericRules[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	isFloat bool,
) {
	prefix := num.RulePrefix
	if isFloat && num.Finite != nil && *num.Finite {
		fn := "IsFinite64"
		if prefix == "float" {
			fn = "IsFinite32"
		}
		emitter.emitViolationIf(fmt.Sprintf("!%s(%s)", rtIdent(emitter.g, fn), valVar), prefix+".finite", "value must be finite", parent, forKey)
	}
	if num.Const != nil {
		lit := formatNumericLit(*num.Const)
		emitter.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			prefix+".const",
			fmt.Sprintf("value must equal %v", *num.Const),
			parent, forKey,
		)
	}

	hasLow := num.Gt != nil || num.Gte != nil
	hasHigh := num.Lt != nil || num.Lte != nil
	if hasLow && hasHigh {
		emitNumericRange(emitter, valVar, num, parent, forKey)
	} else {
		emitNumericSingleBounds(emitter, valVar, num, parent, forKey)
	}

	if len(num.In) > 0 {
		emitter.emitNumericSetCheck(valVar, formatNumericLits(num.In), false, prefix+".in", "value must be in list", parent, forKey)
	}
	if len(num.NotIn) > 0 {
		emitter.emitNumericSetCheck(valVar, formatNumericLits(num.NotIn), true, prefix+".not_in", "value must not be in list", parent, forKey)
	}
}

func emitNumericRange[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit, highLit := formatNumericLit(lowVal), formatNumericLit(highVal)
	lowOp, highOp := "<=", ">="
	if lowInc {
		lowOp = "<"
	}
	if highInc {
		highOp = ">"
	}
	ruleSuffix := rangeRuleSuffix(lowInc, highInc)
	rulePathLeaf := prefix + ".gt"
	if lowInc {
		rulePathLeaf = prefix + ".gte"
	}
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		cond := fmt.Sprintf("!(%s %s %s && %s %s %s)", valVar, invertOp(lowOp), lowLit, valVar, invertOp(highOp), highLit)
		msg := fmt.Sprintf("value must be within range (%v, %v)", lowVal, highVal)
		emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix, rulePathLeaf, msg, parent, forKey)

		return
	}
	cond := fmt.Sprintf("!(%s %s %s || %s %s %s)", valVar, invertOp(lowOp), lowLit, valVar, invertOp(highOp), highLit)
	msg := fmt.Sprintf("value must be outside range (%v, %v)", highVal, lowVal)
	emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix+"_exclusive", rulePathLeaf, msg, parent, forKey)
}

func emitNumericSingleBounds[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		lit := formatNumericLit(*num.Lt)
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s < %s)", valVar, lit), prefix+".lt",
			fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey,
		)
	}
	if num.Lte != nil {
		lit := formatNumericLit(*num.Lte)
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s <= %s)", valVar, lit), prefix+".lte",
			fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey,
		)
	}
	if num.Gt != nil {
		lit := formatNumericLit(*num.Gt)
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s > %s)", valVar, lit), prefix+".gt",
			fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey,
		)
	}
	if num.Gte != nil {
		lit := formatNumericLit(*num.Gte)
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s >= %s)", valVar, lit), prefix+".gte",
			fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey,
		)
	}
}

func formatNumericLits[T valir.NumericType](vals []T) []string {
	lits := make([]string, len(vals))
	for idx, val := range vals {
		lits[idx] = formatNumericLit(val)
	}

	return lits
}

func (e *fileEmitter) emitNumericSetCheck(
	valVar string,
	lits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	e.emitSwitchSetCheck(valVar, joinComma(lits), negate, ruleID, defMsg, parent, forKey)
}

func (e *fileEmitter) emitSwitchSetCheck(
	valVar, caseCSV string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	gen := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, ruleID)
	msg := resolveMessage(parent, ruleID, defMsg)
	rp := e.rulePathPrefix + ruleID
	gen.P("\tswitch ", valVar, " {")
	gen.P("\tcase ", caseCSV, ":")
	if negate {
		gen.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ",
			strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
	}
	if !negate {
		gen.P("\tdefault:")
		gen.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ",
			strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
	}
	gen.P("\t}")
}

func (e *fileEmitter) emitStringRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	e.emitStringLengthRules(valVar, str, parent, forKey)
	e.emitStringPatternAndMatchRules(valVar, str, parent, forKey)
	e.emitStringWellKnownRules(valVar, str, parent, forKey)
}

func (e *fileEmitter) emitStringLengthRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	if str.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, strconv.Quote(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len != nil || str.MinLen != nil || str.MaxLen != nil {
		lenVar := e.nextVar("_rlen")
		e.g.P("\t", lenVar, " := ", rtIdent(e.g, "UTF8Len"), "(", valVar, ")")
		if str.Len != nil {
			e.emitViolationIf(
				fmt.Sprintf("%s != %d", lenVar, *str.Len),
				"string.len", fmt.Sprintf("value length must be %d characters", *str.Len), parent, forKey,
			)
		}
		if str.MinLen != nil {
			e.emitViolationIf(
				fmt.Sprintf("%s < %d", lenVar, *str.MinLen),
				"string.min_len", fmt.Sprintf("value length must be at least %d characters", *str.MinLen), parent, forKey,
			)
		}
		if str.MaxLen != nil {
			e.emitViolationIf(
				fmt.Sprintf("%s > %d", lenVar, *str.MaxLen),
				"string.max_len", fmt.Sprintf("value length must be at most %d characters", *str.MaxLen), parent, forKey,
			)
		}
	}
	if str.LenBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) != %d", valVar, *str.LenBytes),
			"string.len_bytes", fmt.Sprintf("value length must be %d bytes", *str.LenBytes), parent, forKey,
		)
	}
	if str.MinBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) < %d", valVar, *str.MinBytes),
			"string.min_bytes", fmt.Sprintf("value length must be at least %d bytes", *str.MinBytes), parent, forKey,
		)
	}
	if str.MaxBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) > %d", valVar, *str.MaxBytes),
			"string.max_bytes", fmt.Sprintf("value length must be at most %d bytes", *str.MaxBytes), parent, forKey,
		)
	}
}

func (e *fileEmitter) emitStringPatternAndMatchRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	if str.PatternAssetID != "" {
		e.emitViolationIf(
			fmt.Sprintf("!%s.MatchString(%s)", e.reVar(str.PatternAssetID), valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		cond := fmt.Sprintf("!%s(%s, %s)", stdIdent(gen, stringsPkgPath, "HasPrefix"), valVar, strconv.Quote(*str.Prefix))
		e.emitViolationIf(cond, "string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey)
	}
	if str.Suffix != nil {
		cond := fmt.Sprintf("!%s(%s, %s)", stdIdent(gen, stringsPkgPath, "HasSuffix"), valVar, strconv.Quote(*str.Suffix))
		e.emitViolationIf(cond, "string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey)
	}
	if str.Contains != nil {
		cond := fmt.Sprintf("!%s(%s, %s)", stdIdent(gen, stringsPkgPath, "Contains"), valVar, strconv.Quote(*str.Contains))
		e.emitViolationIf(cond, "string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey)
	}
	if str.NotContains != nil {
		cond := fmt.Sprintf("%s(%s, %s)", stdIdent(gen, stringsPkgPath, "Contains"), valVar, strconv.Quote(*str.NotContains))
		e.emitViolationIf(cond, "string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *str.NotContains), parent, forKey)
	}
	if len(str.In) > 0 {
		e.emitStringSetCheck(valVar, str.In, false, "string.in", "value must be in list", parent, forKey)
	}
	if len(str.NotIn) > 0 {
		e.emitStringSetCheck(valVar, str.NotIn, true, "string.not_in", "value must not be in list", parent, forKey)
	}
}

func (e *fileEmitter) emitStringWellKnownRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	type formatSpec struct {
		enabled bool
		rtFunc  string
		extra   string
		ruleID  string
		msg     string
		noEmpty bool
	}
	specs := []formatSpec{
		{str.Email, "IsEmail", "", "string.email", "value must be a valid email address", false},
		{str.Hostname, "IsHostname", "", "string.hostname", "value must be a valid hostname", false},
		{str.IP, "IsIP", "", "string.ip", "value must be a valid IP address", false},
		{str.IPv4, "IsIPv4", "", "string.ipv4", "value must be a valid IPv4 address", false},
		{str.IPv6, "IsIPv6", "", "string.ipv6", "value must be a valid IPv6 address", false},
		{str.URI, "IsURI", "", "string.uri", "value must be a valid URI", false},
		{str.URIRef, "IsURIRef", "", "string.uri_ref", "value must be a valid URI reference", true},
		{str.Address, "IsAddress", "", "string.address", "value must be a valid hostname or IP address", false},
		{str.UUID, "IsUUID", "", "string.uuid", "value must be a valid UUID", false},
		{str.TUUID, "IsTUUID", "", "string.tuuid", "value must be a valid trimmed UUID", false},
		{str.IPWithPrefixLen, "IsIPWithPrefixLen", "", "string.ip_with_prefixlen", "value must be a valid IP with prefix length", false},
		{
			str.IPv4WithPrefixLn, "IsIPv4WithPrefixLen", "",
			"string.ipv4_with_prefixlen", "value must be a valid IPv4 with prefix length", false,
		},
		{
			str.IPv6WithPrefixLn, "IsIPv6WithPrefixLen", "",
			"string.ipv6_with_prefixlen", "value must be a valid IPv6 with prefix length", false,
		},
		{str.IPPrefix, "IsIPPrefix", "", "string.ip_prefix", "value must be a valid IP network prefix", false},
		{str.IPv4Prefix, "IsIPv4Prefix", "", "string.ipv4_prefix", "value must be a valid IPv4 network prefix", false},
		{str.IPv6Prefix, "IsIPv6Prefix", "", "string.ipv6_prefix", "value must be a valid IPv6 network prefix", false},
		{str.HostAndPort, "IsHostAndPort", ", true", "string.host_and_port", "value must be a valid host:port", false},
		{str.ULID, "IsULID", "", "string.ulid", "value must be a valid ULID", false},
		{str.ProtobufFQN, "IsProtobufFQN", "", "string.protobuf_fqn", "value must be a valid protobuf FQN", false},
		{str.ProtobufDotFQN, "IsProtobufDotFQN", "", "string.protobuf_dot_fqn", "value must be a valid dot-prefixed protobuf FQN", false},
	}
	for _, spec := range specs {
		if !spec.enabled {
			continue
		}
		expr := fmt.Sprintf("%s(%s%s)", rtIdent(gen, spec.rtFunc), valVar, spec.extra)
		if spec.noEmpty {
			e.emitViolationIf("!"+expr, spec.ruleID, spec.msg, parent, forKey)
		} else {
			e.emitStringFormatCheck(valVar, expr, spec.ruleID, spec.ruleID, spec.msg, parent, forKey)
		}
	}
	e.emitStringWellKnownRegex(valVar, str, parent, forKey)
}

func (e *fileEmitter) emitStringWellKnownRegex(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	strict := true
	if str.Strict != nil {
		strict = *str.Strict
	}
	switch str.WellKnownRegex {
	case valir.KnownRegexUnspecified:
	case valir.KnownRegexHTTPHeaderName:
		expr := fmt.Sprintf("%s(%s, %t)", rtIdent(gen, "IsHTTPHeaderName"), valVar, strict)
		e.emitStringFormatCheck(valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("!%s(%s, %t)", rtIdent(gen, "IsHTTPHeaderValue"), valVar, strict)
		e.emitRuleViolationIf(cond, "string.well_known_regex.header_value",
			"string.well_known_regex", "value must be a valid HTTP header value", parent, forKey)
	}
}

func (e *fileEmitter) emitStringSetCheck(
	valVar string,
	vals []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	e.emitSwitchSetCheck(valVar, quotedCSV(vals), negate, ruleID, defMsg, parent, forKey)
}

func (e *fileEmitter) emitBytesRules(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	e.emitBytesLengthAndPattern(valVar, br, parent, forKey)
	e.emitBytesSubstringAndSet(valVar, br, parent, forKey)
	e.emitBytesWellKnown(valVar, br, parent, forKey)
}

func (e *fileEmitter) emitBytesLengthAndPattern(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	if br.HasConst {
		cond := fmt.Sprintf("!%s(%s, %s)", stdIdent(gen, bytesPkgPath, "Equal"), valVar, bytesLit(br.Const))
		e.emitViolationIf(cond, "bytes.const", "value does not equal required bytes", parent, forKey)
	}
	if br.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) != %d", valVar, *br.Len),
			"bytes.len", fmt.Sprintf("value length must be %d bytes", *br.Len), parent, forKey,
		)
	}
	if br.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) < %d", valVar, *br.MinLen),
			"bytes.min_len", fmt.Sprintf("value length must be at least %d bytes", *br.MinLen), parent, forKey,
		)
	}
	if br.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) > %d", valVar, *br.MaxLen),
			"bytes.max_len", fmt.Sprintf("value length must be at most %d bytes", *br.MaxLen), parent, forKey,
		)
	}
	if br.PatternAssetID != "" {
		gen.P("\tif !", rtIdent(gen, "IsValidUTF8"), "(", valVar, ") {")
		gen.P("\t\tst.SetRuntimeError(\"value must be valid UTF-8 to apply regexp\")")
		gen.P("\t\treturn")
		gen.P("\t}")
		cond := fmt.Sprintf("!%s.Match(%s)", e.reVar(br.PatternAssetID), valVar)
		e.emitViolationIf(cond, "bytes.pattern", "value does not match regex pattern", parent, forKey)
	}
}

func (e *fileEmitter) emitBytesSubstringAndSet(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	if br.HasPrefix {
		cond := fmt.Sprintf("!%s(%s, %s)", stdIdent(gen, bytesPkgPath, "HasPrefix"), valVar, bytesLit(br.Prefix))
		e.emitViolationIf(cond, "bytes.prefix", "value does not have required prefix", parent, forKey)
	}
	if br.HasSuffix {
		cond := fmt.Sprintf("!%s(%s, %s)", stdIdent(gen, bytesPkgPath, "HasSuffix"), valVar, bytesLit(br.Suffix))
		e.emitViolationIf(cond, "bytes.suffix", "value does not have required suffix", parent, forKey)
	}
	if br.HasContains {
		cond := fmt.Sprintf("!%s(%s, %s)", stdIdent(gen, bytesPkgPath, "Contains"), valVar, bytesLit(br.Contains))
		e.emitViolationIf(cond, "bytes.contains", "value does not contain required bytes", parent, forKey)
	}
	if len(br.In) > 0 {
		matchVar := e.nextVar("_bin")
		gen.P("\t", matchVar, " := false")
		for _, item := range br.In {
			gen.P("\tif ", stdIdent(gen, bytesPkgPath, "Equal"), "(", valVar, ", ", bytesLit(item), ") { ", matchVar, " = true }")
		}
		e.emitViolationIf("!"+matchVar, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	if len(br.NotIn) > 0 {
		for _, item := range br.NotIn {
			cond := fmt.Sprintf("%s(%s, %s)", stdIdent(gen, bytesPkgPath, "Equal"), valVar, bytesLit(item))
			e.emitViolationIf(cond, "bytes.not_in", "value must not be in forbidden list", parent, forKey)
		}
	}
}

func (e *fileEmitter) emitBytesWellKnown(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	if br.IP {
		cond := fmt.Sprintf("!%s(%s)", rtIdent(gen, "IsIPBytes"), valVar)
		e.emitViolationIf(cond, "bytes.ip", "value must be a valid IP address", parent, forKey)
	}
	if br.IPv4 {
		cond := fmt.Sprintf("!%s(%s)", rtIdent(gen, "IsIPv4Bytes"), valVar)
		e.emitViolationIf(cond, "bytes.ipv4", "value must be a valid IPv4 address", parent, forKey)
	}
	if br.IPv6 {
		cond := fmt.Sprintf("!%s(%s)", rtIdent(gen, "IsIPv6Bytes"), valVar)
		e.emitViolationIf(cond, "bytes.ipv6", "value must be a valid IPv6 address", parent, forKey)
	}
	if br.UUID {
		code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
		msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
		rp := e.rulePathPrefix + "bytes.uuid"
		gen.P("\tif len(", valVar, ") == 0 {")
		gen.P("\t\tif st.AddViolation(\"bytes.uuid_empty\", ", strconv.Quote(rp), ", ",
			strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
		gen.P("\t} else if !", rtIdent(gen, "IsUUIDBytes"), "(", valVar, ") {")
		gen.P("\t\tif st.AddViolation(\"bytes.uuid\", ", strconv.Quote(rp), ", ",
			strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", parent.Shadow, ") { return }")
		gen.P("\t}")
	}
}

func (e *fileEmitter) emitEnumRules(valVar string, pfld *protogen.Field, er *valir.EnumRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	numVar := fmt.Sprintf("int32(%s)", valVar)
	if er.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %d", numVar, *er.Const),
			"enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey,
		)
	}
	if er.DefinedOnly && pfld != nil && pfld.Enum != nil {
		mapIdent := gen.QualifiedGoIdent(protogen.GoIdent{
			GoName:       pfld.Enum.GoIdent.GoName + "_name",
			GoImportPath: pfld.Enum.GoIdent.GoImportPath,
		})
		cond := fmt.Sprintf("func() bool { _, ok := %s[%s]; return !ok }()", mapIdent, numVar)
		e.emitViolationIf(cond, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		e.emitNumericSetCheck(numVar, formatNumericLits(er.In), false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		e.emitNumericSetCheck(numVar, formatNumericLits(er.NotIn), true, "enum.not_in", "value must not be in list", parent, forKey)
	}
}

func (e *fileEmitter) emitAnyRules(valVar string, ar *valir.AnyRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	gen.P("\tif ", valVar, " != nil {")
	tuVar := e.nextVar("_tu")
	gen.P("\t\t", tuVar, " := ", valVar, ".GetTypeUrl()")
	if len(ar.In) > 0 {
		e.emitStringSetCheck(tuVar, ar.In, false, "any.in", "type URL must be in allowed list", parent, forKey)
	}
	if len(ar.NotIn) > 0 {
		e.emitStringSetCheck(tuVar, ar.NotIn, true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
	}
	gen.P("\t}")
}

func (e *fileEmitter) emitDurationRules(valVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	gen.P("\tif ", valVar, " != nil {")
	dVar := e.nextVar("_dur")
	gen.P("\t\t", dVar, " := ", valVar, ".AsDuration()")
	if dr.Const != nil {
		cond := fmt.Sprintf("%s != %s(%d)", dVar, stdIdent(gen, timePkgPath, "Duration"), int64(*dr.Const))
		e.emitViolationIf(cond, "duration.const", "duration must equal required value", parent, forKey)
	}
	hasLow := dr.Gt != nil || dr.Gte != nil
	hasHigh := dr.Lt != nil || dr.Lte != nil
	if hasLow && hasHigh {
		e.emitDurationRange(dVar, dr, parent, forKey)
	} else {
		e.emitDurationSingleBounds(dVar, dr, parent, forKey)
	}
	if len(dr.In) > 0 {
		e.emitNumericSetCheck(fmt.Sprintf("int64(%s)", dVar), formatDurationNanos(dr.In), false,
			"duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		e.emitNumericSetCheck(fmt.Sprintf("int64(%s)", dVar), formatDurationNanos(dr.NotIn), true,
			"duration.not_in", "duration must not be in list", parent, forKey)
	}
	gen.P("\t}")
}

func (e *fileEmitter) emitDurationRange(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	lowVal, lowInc := durBound(dr.Gt, dr.Gte)
	highVal, highInc := durBound(dr.Lt, dr.Lte)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	suf := rangeRuleSuffix(lowInc, highInc)
	rpLeaf := "duration.gt"
	if lowInc {
		rpLeaf = "duration.gte"
	}
	durIdent := stdIdent(e.g, timePkgPath, "Duration")
	lowExpr := fmt.Sprintf("%s %s %s(%d)", dVar, lowOp, durIdent, int64(lowVal))
	highExpr := fmt.Sprintf("%s %s %s(%d)", dVar, highOp, durIdent, int64(highVal))
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr), "duration."+suf, rpLeaf, "duration out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(
		fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey,
	)
}

func (e *fileEmitter) emitDurationSingleBounds(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	durIdent := stdIdent(e.g, timePkgPath, "Duration")
	if dr.Lt != nil {
		cond := fmt.Sprintf("!(%s < %s(%d))", dVar, durIdent, int64(*dr.Lt))
		e.emitViolationIf(cond, "duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		cond := fmt.Sprintf("!(%s <= %s(%d))", dVar, durIdent, int64(*dr.Lte))
		e.emitViolationIf(cond, "duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		cond := fmt.Sprintf("!(%s > %s(%d))", dVar, durIdent, int64(*dr.Gt))
		e.emitViolationIf(cond, "duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		cond := fmt.Sprintf("!(%s >= %s(%d))", dVar, durIdent, int64(*dr.Gte))
		e.emitViolationIf(cond, "duration.gte", "duration must be greater than or equal to bound", parent, forKey)
	}
}

func formatDurationNanos(durs []time.Duration) []string {
	out := make([]string, len(durs))
	for idx, dur := range durs {
		out[idx] = strconv.FormatInt(int64(dur), 10)
	}

	return out
}

func (e *fileEmitter) emitTimestampRules(valVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	gen.P("\tif ", valVar, " != nil {")
	tVar := e.nextVar("_ts")
	gen.P("\t\t", tVar, " := ", valVar, ".AsTime()")
	if tr.Const != nil {
		cond := fmt.Sprintf("!%s.Equal(%s)", tVar, timeLit(gen, *tr.Const))
		e.emitViolationIf(cond, "timestamp.const", "timestamp must equal required value", parent, forKey)
	}
	if tr.LtNow {
		e.emitViolationIf(fmt.Sprintf("!%s.Before(st.Now())", tVar), "timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		e.emitViolationIf(fmt.Sprintf("!%s.After(st.Now())", tVar), "timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		wExpr := fmt.Sprintf("%s(%d)", stdIdent(gen, timePkgPath, "Duration"), int64(*tr.Within))
		cond := fmt.Sprintf("(%s.Sub(st.Now()) > %s || st.Now().Sub(%s) > %s)", tVar, wExpr, tVar, wExpr)
		e.emitViolationIf(cond, "timestamp.within", "timestamp must be within duration of now", parent, forKey)
	}
	hasLow := tr.Gt != nil || tr.Gte != nil
	hasHigh := tr.Lt != nil || tr.Lte != nil
	if hasLow && hasHigh {
		e.emitTimestampRange(tVar, tr, parent, forKey)
	} else {
		e.emitTimestampSingleBounds(tVar, tr, parent, forKey)
	}
	gen.P("\t}")
}

func (e *fileEmitter) emitTimestampRange(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	lowVal, lowInc := timeBound(tr.Gt, tr.Gte)
	highVal, highInc := timeBound(tr.Lt, tr.Lte)
	lowCheck := fmt.Sprintf("%s.After(%s)", tVar, timeLit(gen, lowVal))
	if lowInc {
		lowCheck = fmt.Sprintf("!%s.Before(%s)", tVar, timeLit(gen, lowVal))
	}
	highCheck := fmt.Sprintf("%s.Before(%s)", tVar, timeLit(gen, highVal))
	if highInc {
		highCheck = fmt.Sprintf("!%s.After(%s)", tVar, timeLit(gen, highVal))
	}
	suf := rangeRuleSuffix(lowInc, highInc)
	rpLeaf := "timestamp.gt"
	if lowInc {
		rpLeaf = "timestamp.gte"
	}
	if lowVal.Before(highVal) || (lowVal.Equal(highVal) && lowInc && highInc) {
		e.emitRuleViolationIf(
			fmt.Sprintf("!(%s && %s)", lowCheck, highCheck),
			"timestamp."+suf, rpLeaf, "timestamp out of range", parent, forKey,
		)

		return
	}
	e.emitRuleViolationIf(
		fmt.Sprintf("!(%s || %s)", lowCheck, highCheck),
		"timestamp."+suf+"_exclusive", rpLeaf, "timestamp must be outside range", parent, forKey,
	)
}

func (e *fileEmitter) emitTimestampSingleBounds(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	if tr.Lt != nil {
		cond := fmt.Sprintf("!%s.Before(%s)", tVar, timeLit(gen, *tr.Lt))
		e.emitViolationIf(cond, "timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		cond := fmt.Sprintf("%s.After(%s)", tVar, timeLit(gen, *tr.Lte))
		e.emitViolationIf(cond, "timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		cond := fmt.Sprintf("!%s.After(%s)", tVar, timeLit(gen, *tr.Gt))
		e.emitViolationIf(cond, "timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		cond := fmt.Sprintf("%s.Before(%s)", tVar, timeLit(gen, *tr.Gte))
		e.emitViolationIf(cond, "timestamp.gte", "timestamp must be at or after bound", parent, forKey)
	}
}

func (e *fileEmitter) emitFieldMaskRules(valVar string, fmr *valir.FieldMaskRules, parent *valir.FieldRules, forKey bool) {
	gen := e.g
	gen.P("\tif ", valVar, " != nil {")
	pVar := e.nextVar("_fmp")
	gen.P("\t\t", pVar, " := ", valVar, ".GetPaths()")
	if fmr.HasConst {
		cond := fmt.Sprintf("!%s(%s, []string{%s})", rtIdent(gen, "FieldMaskEqual"), pVar, quotedCSV(fmr.Const))
		e.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		gen.P("\t\tfor _, _p := range ", pVar, " {")
		cond := fmt.Sprintf("!%s(_p, []string{%s})", rtIdent(gen, "FieldMaskMatchesAny"), quotedCSV(fmr.In))
		e.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
		gen.P("\t\t}")
	}
	if len(fmr.NotIn) > 0 {
		gen.P("\t\tfor _, _p := range ", pVar, " {")
		cond := fmt.Sprintf("%s(_p, []string{%s})", rtIdent(gen, "FieldMaskMatchesAny"), quotedCSV(fmr.NotIn))
		e.emitViolationIf(cond, "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
		gen.P("\t\t}")
	}
	gen.P("\t}")
}

func (e *fileEmitter) emitRepeatedValidation(
	valVar string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	hasRepeatedMsg bool,
) {
	var rr *valir.RepeatedRules
	if rules != nil {
		rr = rules.Repeated
	}
	e.emitRepeatedBoundsAndUnique(valVar, fld, rr, rules)

	var itemsRules *valir.FieldRules
	if rr != nil {
		itemsRules = rr.Items
	}
	if itemsRules != nil && (itemsRules.Ignore == valir.IgnoreAlways || itemsRules.PGVMessageSkip) {
		return
	}
	if !hasExecutableElemRule(itemsRules, isMsgOrGroup(fld.Kind)) && !hasRepeatedMsg {
		return
	}

	gen := e.g
	idxVar := e.nextVar("_i")
	itemVar := e.nextVar("_item")
	gen.P("\t\tfor ", idxVar, ", ", itemVar, " := range ", valVar, " {")
	gen.P("\t\t\tst.SetTopIndex(uint64(", idxVar, "))")
	e.emitRepeatedItemRules(itemVar, fld, pfld, itemsRules)
	if hasRepeatedMsg {
		e.emitSubMessageCall(itemVar, pfld.Message)
	}
	gen.P("\t\t\tif st.Stop() { break }")
	gen.P("\t\t}")
	gen.P("\t\tst.ClearTopSubscript()")
}

func (e *fileEmitter) emitRepeatedBoundsAndUnique(
	valVar string,
	fld *valir.Field,
	rr *valir.RepeatedRules,
	parent *valir.FieldRules,
) {
	if rr == nil {
		return
	}
	if rr.MinItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) < %d", valVar, *rr.MinItems),
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) > %d", valVar, *rr.MaxItems),
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if !rr.Unique {
		return
	}
	if fld.Kind == protoreflect.BytesKind {
		cond := fmt.Sprintf("!%s(%s)", rtIdent(e.g, "UniqueBytes"), valVar)
		e.emitViolationIf(cond, "repeated.unique", "repeated value must contain unique items", parent, false)
	} else if !isMsgOrGroup(fld.Kind) {
		cond := fmt.Sprintf("!%s(%s)", rtIdent(e.g, "UniqueComparable"), valVar)
		e.emitViolationIf(cond, "repeated.unique", "repeated value must contain unique items", parent, false)
	}
}

func (e *fileEmitter) emitRepeatedItemRules(itemVar string, fld *valir.Field, pfld *protogen.Field, itemsRules *valir.FieldRules) {
	if itemsRules == nil {
		return
	}
	gen := e.g
	e.withRulePrefix("repeated.items.", func() {
		if itemsRules.Required && isMsgOrGroup(fld.Kind) {
			code, _ := valir.ResolveCode(e.irFile.CodePrefix, itemsRules.Code, itemsRules.RuleCodes, "required")
			msg := resolveMessage(itemsRules, "required", "value is required")
			gen.P("\t\t\tif ", itemVar, " == nil {")
			gen.P("\t\t\t\tst.AddViolation(\"required\", ", strconv.Quote(e.rulePathPrefix+"required"), ", ",
				strconv.Quote(code), ", ", strconv.Quote(msg), ", false, ", itemsRules.Shadow, ")")
			gen.P("\t\t\t\tif st.Stop() { break }")
			gen.P("\t\t\t\tcontinue")
			gen.P("\t\t\t}")
		}
		if fld.IsWrapper {
			gen.P("\t\t\tif ", itemVar, " != nil {")
			wVar := e.nextVar("_iw")
			gen.P("\t\t\t\t", wVar, " := ", itemVar, ".GetValue()")
			e.emitValueRules(wVar, fld.WrapperKind, "", pfld, itemsRules, false)
			e.emitFieldCELRules(wVar, fld.Descriptor, itemsRules, false)
			gen.P("\t\t\t}")

			return
		}
		if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(fld.Kind) {
			gen.P("\t\t\tif ", nonZeroExpr(itemVar, fld.Kind), " {")
			e.emitValueRules(itemVar, fld.Kind, fld.MessageName, pfld, itemsRules, false)
			e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
			gen.P("\t\t\t}")

			return
		}
		e.emitValueRules(itemVar, fld.Kind, fld.MessageName, pfld, itemsRules, false)
		e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
	})
}

func (e *fileEmitter) emitMapValidation(
	valVar string,
	fld *valir.Field,
	pfld *protogen.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	var mr *valir.MapRules
	if rules != nil {
		mr = rules.Map
	}
	e.emitMapPairBounds(valVar, mr, rules)

	var keyRules, valRules *valir.FieldRules
	var noSparse bool
	if mr != nil {
		keyRules, valRules, noSparse = mr.Keys, mr.Values, mr.NoSparse
	}
	hasKeyChecks := keyRules != nil && hasExecutableElemRule(keyRules, false) && keyRules.Ignore != valir.IgnoreAlways
	skipVal := valRules != nil && (valRules.Ignore == valir.IgnoreAlways || valRules.PGVMessageSkip)
	valFD := fld.Descriptor.MapValue()
	hasValChecks := !skipVal && (hasExecutableElemRule(valRules, isMsgOrGroup(valFD.Kind())) || hasMapValMsg || noSparse)
	if !hasKeyChecks && !hasValChecks {
		return
	}

	gen := e.g
	kVar := e.nextVar("_mk")
	vVar := ""
	keyFD := fld.Descriptor.MapKey()
	var mapValPF *protogen.Field
	if pfld != nil && pfld.Message != nil && len(pfld.Message.Fields) >= celBinaryArgs {
		mapValPF = pfld.Message.Fields[1]
	}

	if hasValChecks {
		vVar = e.nextVar("_mv")
		gen.P("\t\tfor ", kVar, ", ", vVar, " := range ", valVar, " {")
	} else {
		gen.P("\t\tfor ", kVar, " := range ", valVar, " {")
	}
	e.emitMapKeySubscript(kVar, keyFD.Kind())
	if hasKeyChecks {
		e.emitMapKeyChecks(kVar, keyFD, keyRules)
	}
	if hasValChecks {
		e.emitMapValueChecks(vVar, fld.MessageName, valFD, mapValPF, valRules, rules, noSparse, hasMapValMsg)
	}
	gen.P("\t\t\tif st.Stop() { break }")
	gen.P("\t\t}")
	gen.P("\t\tst.ClearTopSubscript()")
}

func (e *fileEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil {
		return
	}
	if mr.MinPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) < %d", valVar, *mr.MinPairs),
			"map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), parent, false,
		)
	}
	if mr.MaxPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("uint64(len(%s)) > %d", valVar, *mr.MaxPairs),
			"map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), parent, false,
		)
	}
}

func (e *fileEmitter) emitMapKeySubscript(kVar string, keyKind protoreflect.Kind) {
	switch keyKind {
	case protoreflect.StringKind:
		e.g.P("\t\t\tst.SetTopStringKey(", kVar, ")")
	case protoreflect.BoolKind:
		e.g.P("\t\t\tst.SetTopBoolKey(", kVar, ")")
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind, protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		e.g.P("\t\t\tst.SetTopUintKey(uint64(", kVar, "))")
	default:
		e.g.P("\t\t\tst.SetTopIntKey(int64(", kVar, "))")
	}
}

func (e *fileEmitter) emitMapKeyChecks(kVar string, keyFD protoreflect.FieldDescriptor, keyRules *valir.FieldRules) {
	e.withRulePrefix("map.keys.", func() {
		if keyRules.Ignore == valir.IgnoreIfZeroValue {
			e.g.P("\t\t\tif ", nonZeroExpr(kVar, keyFD.Kind()), " {")
			e.emitValueRules(kVar, keyFD.Kind(), "", nil, keyRules, true)
			e.emitFieldCELRules(kVar, keyFD, keyRules, true)
			e.g.P("\t\t\t}")

			return
		}
		e.emitValueRules(kVar, keyFD.Kind(), "", nil, keyRules, true)
		e.emitFieldCELRules(kVar, keyFD, keyRules, true)
	})
}

func (e *fileEmitter) emitMapValueChecks(
	vVar, msgName string,
	valFD protoreflect.FieldDescriptor,
	mapValPF *protogen.Field,
	valRules, parent *valir.FieldRules,
	noSparse, hasMapValMsg bool,
) {
	if noSparse && valFD.Kind() == protoreflect.MessageKind {
		e.emitViolationIf(vVar+" == nil", "map.no_sparse", "map value must not be nil", parent, false)
	}
	if valRules != nil {
		e.withRulePrefix("map.values.", func() {
			e.emitMapValueRuleBody(vVar, msgName, valFD, mapValPF, valRules)
		})
	}
	if hasMapValMsg && mapValPF != nil {
		e.emitSubMessageCall(vVar, mapValPF.Message)
	}
}

func (e *fileEmitter) emitMapValueRuleBody(
	vVar, msgName string,
	valFD protoreflect.FieldDescriptor,
	mapValPF *protogen.Field,
	valRules *valir.FieldRules,
) {
	gen := e.g
	if valRules.Required && isMsgOrGroup(valFD.Kind()) {
		code, _ := valir.ResolveCode(e.irFile.CodePrefix, valRules.Code, valRules.RuleCodes, "required")
		msg := resolveMessage(valRules, "required", "value is required")
		gen.P("\t\t\tif ", vVar, " == nil {")
		gen.P("\t\t\t\tst.AddViolation(\"required\", ", strconv.Quote(e.rulePathPrefix+"required"), ", ",
			strconv.Quote(code), ", ", strconv.Quote(msg), ", false, ", valRules.Shadow, ")")
		gen.P("\t\t\t\tif st.Stop() { break }")
		gen.P("\t\t\t\tcontinue")
		gen.P("\t\t\t}")
	}
	if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(valFD.Kind()) {
		gen.P("\t\t\tif ", nonZeroExpr(vVar, valFD.Kind()), " {")
		e.emitValueRules(vVar, valFD.Kind(), msgName, mapValPF, valRules, false)
		e.emitFieldCELRules(vVar, valFD, valRules, false)
		gen.P("\t\t\t}")

		return
	}
	e.emitValueRules(vVar, valFD.Kind(), msgName, mapValPF, valRules, false)
	e.emitFieldCELRules(vVar, valFD, valRules, false)
}

func (e *fileEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	gen := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	gen.P("\tif ", valVar, " == \"\" {")
	gen.P("\t\tif st.AddViolation(", strconv.Quote(ruleID+"_empty"), ", ", strconv.Quote(rp), ", ",
		strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", rules.Shadow, ") { return }")
	gen.P("\t} else if !", validExpr, " {")
	gen.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ",
		strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", rules.Shadow, ") { return }")
	gen.P("\t}")
}

func (e *fileEmitter) emitViolationIf(cond, ruleID, defMsg string, rules *valir.FieldRules, forKey bool) {
	e.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, rules, forKey)
}

func (e *fileEmitter) emitRuleViolationIf(cond, ruleID, rulePathLeaf, defMsg string, rules *valir.FieldRules, forKey bool) {
	gen := e.g
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	gen.P("\tif ", cond, " {")
	gen.P("\t\tif st.AddViolation(", strconv.Quote(ruleID), ", ", strconv.Quote(rp), ", ",
		strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", rules.Shadow, ") { return }")
	gen.P("\t}")
}

func resolveMessage(rules *valir.FieldRules, ruleID, defMsg string) string {
	if rules != nil {
		if custom, ok := rules.RuleMessages[ruleID]; ok && custom != "" {
			return custom
		}
		if rules.ErrorMessage != "" {
			return rules.ErrorMessage
		}
	}

	return defMsg
}

func fieldPathElemLiteral(gen *protogen.GeneratedFile, fld *valir.Field) string {
	if fld.IsMap {
		return fmt.Sprintf("%s{FieldNumber: %d, FieldName: %s, FieldType: %d, KeyType: %d, ValueType: %d}",
			rtIdent(gen, "FieldPathElement"),
			fld.Number, strconv.Quote(fld.Name), int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()), int32(fld.Descriptor.MapValue().Kind()),
		)
	}

	return fmt.Sprintf("%s{FieldNumber: %d, FieldName: %s, FieldType: %d}",
		rtIdent(gen, "FieldPathElement"),
		fld.Number, strconv.Quote(fld.Name), int32(fld.Kind),
	)
}

func formatNumericLit[T valir.NumericType](val T) string {
	switch typed := any(val).(type) {
	case float32:
		if math.IsNaN(float64(typed)) {
			return "float32(0)"
		}

		return strconv.FormatFloat(float64(typed), 'g', -1, 32)
	case float64:
		if math.IsNaN(typed) {
			return "float64(0)"
		}

		return strconv.FormatFloat(typed, 'g', -1, 64)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case uint32:
		return strconv.FormatUint(uint64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	default:
		return fmt.Sprint(val)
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

func timeLit(gen *protogen.GeneratedFile, ts time.Time) string {
	return fmt.Sprintf("%s(%d, %d)", stdIdent(gen, timePkgPath, "Unix"), ts.Unix(), ts.Nanosecond())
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

func bytesLit(raw []byte) string {
	if len(raw) == 0 {
		return "[]byte(nil)"
	}

	return "[]byte(" + strconv.Quote(string(raw)) + ")"
}

func quotedCSV(items []string) string {
	out := make([]string, len(items))
	for idx, item := range items {
		out[idx] = strconv.Quote(item)
	}

	return joinComma(out)
}

func joinComma(parts []string) string {
	return strings.Join(parts, ", ")
}

func skipKey(fields []string) string {
	return quotedCSV(fields)
}

func collectSkipAssets(file *valir.File, fileHash string) ([]skipAsset, map[string]string) {
	var assets []skipAsset
	byKey := make(map[string]string)
	add := func(fields []string) {
		if len(fields) == 0 {
			return
		}
		key := skipKey(fields)
		if _, exists := byKey[key]; exists {
			return
		}
		id := fmt.Sprintf("_evSkip_%s_%d", fileHash, len(assets)+1)
		byKey[key] = id
		assets = append(assets, skipAsset{ID: id, Fields: fields})
	}
	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		for _, fld := range msg.Fields {
			if fld.Rules != nil {
				add(fld.Rules.SkippedFields)
			}
		}
		for _, nr := range msg.NestedRules {
			if nr.Rules != nil {
				add(nr.Rules.SkippedFields)
			}
		}
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range file.Messages {
		walk(msg)
	}

	return assets, byKey
}

func hasCompiledCEL(rules *valir.FieldRules) bool {
	if rules == nil {
		return false
	}
	for _, cel := range rules.CEL {
		if cel.Compiled != nil {
			return true
		}
	}
	for _, pr := range rules.Predefined {
		for _, cel := range pr.Rules {
			if cel.Compiled != nil {
				return true
			}
		}
	}

	return false
}

func hasNumericExec[T valir.NumericType](num *valir.NumericRules[T]) bool {
	return num != nil && (num.Const != nil || num.Lt != nil || num.Lte != nil || num.Gt != nil || num.Gte != nil ||
		len(num.In) > 0 || len(num.NotIn) > 0 || (num.Finite != nil && *num.Finite))
}

func hasExecutableValueRules(rules *valir.FieldRules) bool {
	if rules == nil {
		return false
	}
	if hasAnyNumericExec(rules) {
		return true
	}

	return hasNonNumericExec(rules)
}

func hasAnyNumericExec(rules *valir.FieldRules) bool {
	return hasNumericExec(rules.Float) || hasNumericExec(rules.Double) || hasNumericExec(rules.Int32) ||
		hasNumericExec(rules.Int64) || hasNumericExec(rules.UInt32) || hasNumericExec(rules.UInt64)
}

func hasNonNumericExec(rules *valir.FieldRules) bool {
	switch {
	case rules.Bool != nil && rules.Bool.Const != nil:
		return true
	case rules.String != nil:
		return hasStringExec(rules.String)
	case rules.Bytes != nil:
		return hasBytesExec(rules.Bytes)
	case rules.Enum != nil:
		return rules.Enum.Const != nil || rules.Enum.DefinedOnly || len(rules.Enum.In) > 0 || len(rules.Enum.NotIn) > 0
	case rules.Any != nil:
		return len(rules.Any.In) > 0 || len(rules.Any.NotIn) > 0
	case rules.Duration != nil:
		return hasDurationExec(rules.Duration)
	case rules.Timestamp != nil:
		return hasTimestampExec(rules.Timestamp)
	case rules.FieldMask != nil:
		return rules.FieldMask.HasConst || len(rules.FieldMask.In) > 0 || len(rules.FieldMask.NotIn) > 0
	default:
		return false
	}
}

func hasStringExec(str *valir.StringRules) bool {
	return hasStringBasicExec(str) || hasStringNetworkExec(str) || hasStringIdentityExec(str)
}

func hasStringBasicExec(str *valir.StringRules) bool {
	return str.Const != nil || str.Len != nil || str.MinLen != nil || str.MaxLen != nil ||
		str.LenBytes != nil || str.MinBytes != nil || str.MaxBytes != nil ||
		str.PatternAssetID != "" || str.Prefix != nil || str.Suffix != nil ||
		str.Contains != nil || str.NotContains != nil || len(str.In) > 0 || len(str.NotIn) > 0
}

func hasStringNetworkExec(str *valir.StringRules) bool {
	return str.Hostname || str.IP || str.IPv4 || str.IPv6 || str.URI || str.URIRef ||
		str.Address || str.IPWithPrefixLen || str.IPv4WithPrefixLn || str.IPv6WithPrefixLn ||
		str.IPPrefix || str.IPv4Prefix || str.IPv6Prefix || str.HostAndPort
}

func hasStringIdentityExec(str *valir.StringRules) bool {
	return str.Email || str.UUID || str.TUUID || str.ULID ||
		str.ProtobufFQN || str.ProtobufDotFQN || str.WellKnownRegex != valir.KnownRegexUnspecified
}

func hasBytesExec(br *valir.BytesRules) bool {
	return br.HasConst || br.Len != nil || br.MinLen != nil || br.MaxLen != nil ||
		br.PatternAssetID != "" || br.HasPrefix || br.HasSuffix || br.HasContains ||
		len(br.In) > 0 || len(br.NotIn) > 0 || br.IP || br.IPv4 || br.IPv6 || br.UUID
}

func hasDurationExec(dur *valir.DurationRules) bool {
	return dur.Const != nil || dur.Lt != nil || dur.Lte != nil || dur.Gt != nil || dur.Gte != nil ||
		len(dur.In) > 0 || len(dur.NotIn) > 0
}

func hasTimestampExec(ts *valir.TimestampRules) bool {
	return ts.Const != nil || ts.Lt != nil || ts.Lte != nil || ts.LtNow ||
		ts.Gt != nil || ts.Gte != nil || ts.GtNow || ts.Within != nil
}

func hasExecutableRepeatedRules(rules *valir.FieldRules, itemIsMsg bool) bool {
	if rules == nil || rules.Repeated == nil {
		return false
	}
	rr := rules.Repeated

	return rr.MinItems != nil || rr.MaxItems != nil || rr.Unique || hasExecutableElemRule(rr.Items, itemIsMsg)
}

func hasExecutableMapRules(rules *valir.FieldRules, valIsMsg bool) bool {
	if rules == nil || rules.Map == nil {
		return false
	}
	mr := rules.Map

	return mr.MinPairs != nil || mr.MaxPairs != nil || mr.NoSparse ||
		hasExecutableElemRule(mr.Keys, false) || hasExecutableElemRule(mr.Values, valIsMsg)
}

func hasExecutableElemRule(rules *valir.FieldRules, isMsg bool) bool {
	if rules == nil || rules.Ignore == valir.IgnoreAlways || rules.PGVMessageSkip {
		return false
	}

	return (isMsg && rules.Required) || hasExecutableValueRules(rules) || hasCompiledCEL(rules)
}

func isMsgOrGroup(kind protoreflect.Kind) bool {
	return kind == protoreflect.MessageKind || kind == protoreflect.GroupKind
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

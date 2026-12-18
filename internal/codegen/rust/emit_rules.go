package rust

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	decimalBase    = 10
	float32BitSize = 32
	float64BitSize = 64
	nanosPerSec    = 1_000_000_000
	rustFalseLit   = "false"
	rustTrueLit    = "true"
)

func (e *pkgEmitter) emitFieldOnRecv(
	recv string,
	parentMD protoreflect.MessageDescriptor,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	ctxIndex map[string]uint,
	inMessageOneof bool,
) {
	rules := fld.Rules
	flags := computeFieldMsgFlags(fld)

	if rules == nil && !flags.any() {
		return
	}
	if rules != nil && (rules.Ignore == valir.IgnoreAlways || rules.PGVMessageSkip) {
		return
	}

	var reqCtxs, skipCtxs []string
	var shadow bool
	if rules != nil {
		reqCtxs, skipCtxs, shadow = rules.Contexts, rules.SkipContexts, rules.Shadow
	}

	e.emitContextWrapper(ctxIndex, reqCtxs, skipCtxs, shadow, func() {
		e.wr.Linef("if !st.should_skip_field(%s) {", rustQuote(fld.Name))
		e.wr.Indent()
		e.emitPushField(fld)

		hasSkips := rules != nil && len(rules.SkippedFields) > 0
		if hasSkips {
			e.wr.Linef("st.push_skips(%s);", e.skipVarByKey[skipKey(rules.SkippedFields)])
		}

		e.emitFieldBody(recv, parentMD, fld, fd, rules, flags, inMessageOneof)

		if hasSkips {
			e.wr.Line("st.pop_skips();")
		}
		e.wr.Line("st.pop_field();")
		e.wr.Line("if st.stop() { return; }")
		e.wr.Dedent()
		e.wr.Line("}")
	})
}

type fieldMsgFlags struct {
	nestedMsg   bool
	repeatedMsg bool
	mapValMsg   bool
}

func (f fieldMsgFlags) any() bool {
	return f.nestedMsg || f.repeatedMsg || f.mapValMsg
}

func computeFieldMsgFlags(fld *valir.Field) fieldMsgFlags {
	isValidatedMsg := isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)

	return fieldMsgFlags{
		nestedMsg:   !fld.IsMap && fld.Cardinality != protoreflect.Repeated && isValidatedMsg,
		repeatedMsg: !fld.IsMap && fld.Cardinality == protoreflect.Repeated && isValidatedMsg,
		mapValMsg:   fld.IsMap && fld.MessageName != "" && !isWKTLeaf(fld.MessageName),
	}
}

func (e *pkgEmitter) emitPushField(fld *valir.Field) {
	if fld.IsMap {
		e.wr.Linef("st.push_field(%d, %s, %d, %d, %d);",
			fld.Number, rustQuote(fld.Name), int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()), int32(fld.Descriptor.MapValue().Kind()))

		return
	}
	e.wr.Linef("st.push_field(%d, %s, %d, 0, 0);", fld.Number, rustQuote(fld.Name), int32(fld.Kind))
}

func (e *pkgEmitter) emitFieldBody(
	recv string,
	parentMD protoreflect.MessageDescriptor,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	flags fieldMsgFlags,
	inMessageOneof bool,
) {
	switch {
	case fld.IsMap:
		e.emitMapFieldBody(recv, fld, fd, rules, flags.mapValMsg, inMessageOneof)
	case fld.Cardinality == protoreflect.Repeated:
		e.emitRepeatedFieldBody(recv, fld, fd, rules, flags.repeatedMsg, inMessageOneof)
	case isRealOneofMember(fd):
		e.emitOneofFieldBody(recv, parentMD, fld, fd, rules, flags.nestedMsg, inMessageOneof)
	case isRustOptionField(fd):
		e.emitOptionFieldBody(recv, fld, fd, rules, flags.nestedMsg, inMessageOneof)
	default:
		e.emitDirectSingularFieldBody(recv, fld, fd, rules, flags.nestedMsg, inMessageOneof)
	}
}

func (e *pkgEmitter) emitOneofFieldBody(
	recv string,
	parentMD protoreflect.MessageDescriptor,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg, inMessageOneof bool,
) {
	oneofPath := OneofEnumRustPath(parentMD, fd.ContainingOneof())
	oneofField := prostOneofFieldName(fd.ContainingOneof())
	variant := prostOneofVariantName(fd)
	rawVar := e.nextVar("_raw")

	e.wr.Linef("if let ::core::option::Option::Some(%s::%s(%s)) = &%s.%s {",
		oneofPath, variant, rawVar, recv, oneofField)
	e.wr.Indent()
	e.emitBoundSingularValidation(rawVar, fld, fd, rules, nestedMsg, inMessageOneof)
	e.wr.Dedent()
	if rules != nil && rules.Required {
		e.emitRequiredElseViolation(rules)
	} else {
		e.wr.Line("}")
	}
}

func (e *pkgEmitter) emitOptionFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg, inMessageOneof bool,
) {
	fName := prostFieldName(fd)
	rawVar := e.nextVar("_raw")
	e.wr.Linef("if let ::core::option::Option::Some(%s) = %s.%s.as_ref() {", rawVar, recv, fName)
	e.wr.Indent()
	e.emitBoundSingularValidation(rawVar, fld, fd, rules, nestedMsg, inMessageOneof)
	e.wr.Dedent()
	if rules != nil && rules.Required {
		e.emitRequiredElseViolation(rules)
	} else {
		e.wr.Line("}")
	}
}

func (e *pkgEmitter) emitDirectSingularFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg, inMessageOneof bool,
) {
	fName := prostFieldName(fd)
	rawVar := e.nextVar("_raw")
	e.wr.Linef("let %s = &%s.%s;", rawVar, recv, fName)

	// Proto2 `required` / editions `LEGACY_REQUIRED` fields are always populated in prost.
	if fd.Cardinality() == protoreflect.Required {
		e.emitBoundSingularValidation(rawVar, fld, fd, rules, nestedMsg, inMessageOneof)

		return
	}

	valVar, effKind := e.bindSingularValue(rawVar, fld)
	if rules != nil && rules.Required {
		e.wr.Linef("if !(%s) {", rustNonZeroExpr(valVar, effKind))
		e.wr.Indent()
		e.emitRequiredViolationLine(rules)
		e.wr.Dedent()
		e.wr.Line("} else {")
		e.wr.Indent()
		e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}

	if shouldIgnoreZero(rules, inMessageOneof) && !isMsgOrGroup(effKind) {
		e.wr.Linef("if %s {", rustNonZeroExpr(valVar, effKind))
		e.wr.Indent()
		e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}

	e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
}

func (e *pkgEmitter) emitBoundSingularValidation(
	rawVar string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg, inMessageOneof bool,
) {
	if !hasSingularExec(rules, nestedMsg) {
		return
	}

	valVar, effKind := e.bindSingularValue(rawVar, fld)
	if needsBoundZeroGuard(fld, rules, inMessageOneof) {
		e.wr.Linef("if %s {", rustNonZeroExpr(valVar, effKind))
		e.wr.Indent()
		e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}

	e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
}

func hasSingularExec(rules *valir.FieldRules, nestedMsg bool) bool {
	return nestedMsg || hasExecutableValueRules(rules) || hasCompiledCEL(rules)
}

func needsBoundZeroGuard(fld *valir.Field, rules *valir.FieldRules, inMessageOneof bool) bool {
	if rules == nil {
		return false
	}
	if fld.IsWrapper {
		return rules.Ignore == valir.IgnoreIfZeroValue
	}

	return shouldIgnoreZero(rules, inMessageOneof) && rules.PGVCompat && !isMsgOrGroup(fld.Kind)
}

func (e *pkgEmitter) bindSingularValue(rawVar string, fld *valir.Field) (string, protoreflect.Kind) {
	effKind := fld.Kind
	if fld.IsWrapper {
		effKind = fld.WrapperKind
	}
	if isMsgOrGroup(effKind) {
		return rawVar, effKind
	}
	valVar := e.nextVar("_v")
	switch effKind {
	case protoreflect.StringKind:
		e.wr.Linef("let %s: &str = %s.as_str();", valVar, rawVar)
	case protoreflect.BytesKind:
		e.wr.Linef("let %s: &[u8] = ::core::convert::AsRef::<[u8]>::as_ref(%s);", valVar, rawVar)
	default:
		e.wr.Linef("let %s = *%s;", valVar, rawVar)
	}

	return valVar, effKind
}

func (e *pkgEmitter) emitSingularValueChecks(
	valVar string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg bool,
) {
	if rules != nil && hasExecutableValueRules(rules) {
		e.emitValueRules(valVar, fd, rules, false)
	}
	if rules != nil && hasCompiledCEL(rules) {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
	if nestedMsg {
		e.emitSubMessageCall(valVar, fd.Message())
	}
}

func (e *pkgEmitter) emitRequiredElseViolation(rules *valir.FieldRules) {
	e.wr.Line("} else {")
	e.wr.Indent()
	e.emitRequiredViolationLine(rules)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitRequiredViolationLine(rules *valir.FieldRules) {
	code, _ := valir.ResolveCode(e.curFile.CodePrefix, rules.Code, rules.RuleCodes, "required")
	msg := resolveMessage(rules, "required", "value is required")
	e.wr.Linef("st.add_violation(\"required\", %s, %s, %s, false, %t);",
		rustQuote(e.rulePathPrefix+"required"), rustQuote(code), rustQuote(msg), rules.Shadow)
}

func shouldIgnoreZero(rules *valir.FieldRules, inMessageOneof bool) bool {
	if rules != nil && rules.Ignore == valir.IgnoreIfZeroValue {
		return true
	}

	return inMessageOneof && (rules == nil || rules.Ignore == valir.IgnoreUnspecified)
}

func isElemIgnored(elemRules *valir.FieldRules) bool {
	return elemRules != nil && (elemRules.Ignore == valir.IgnoreAlways || elemRules.PGVMessageSkip)
}

func (e *pkgEmitter) emitRepeatedFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	hasRepeatedMsg, inMessageOneof bool,
) {
	effRepMsg := hasRepeatedMsg && !isElemIgnored(repeatedItemRulesOf(rules))
	hasExec := effRepMsg || hasExecutableRepeatedRules(rules, isMsgOrGroup(fld.Kind)) || hasCompiledCEL(rules)
	if !isFieldRequired(rules) && !hasExec {
		return
	}

	valVar := e.nextVar("_v")
	e.wr.Linef("let %s = &%s.%s;", valVar, recv, prostFieldName(fd))
	e.emitCollectionGuard(valVar, rules, inMessageOneof, func() {
		if !hasExec {
			return
		}
		e.emitRepeatedValidation(valVar, fld, fd, rules, effRepMsg)
		if rules != nil {
			e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
		}
	})
}

func (e *pkgEmitter) emitMapFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	hasMapValMsg, inMessageOneof bool,
) {
	effMapValMsg := hasMapValMsg && !isElemIgnored(mapValueRulesOf(rules))
	hasExec := effMapValMsg || hasExecutableMapRules(rules, isMsgOrGroup(fld.Descriptor.MapValue().Kind())) || hasCompiledCEL(rules)
	if !isFieldRequired(rules) && !hasExec {
		return
	}

	valVar := e.nextVar("_v")
	e.wr.Linef("let %s = &%s.%s;", valVar, recv, prostFieldName(fd))
	e.emitCollectionGuard(valVar, rules, inMessageOneof, func() {
		if !hasExec {
			return
		}
		e.emitMapValidation(valVar, fld, rules, effMapValMsg)
		if rules != nil {
			e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
		}
	})
}

func (e *pkgEmitter) emitCollectionGuard(
	valVar string,
	rules *valir.FieldRules,
	inMessageOneof bool,
	emitBody func(),
) {
	if isFieldRequired(rules) {
		e.wr.Linef("if %s.is_empty() {", valVar)
		e.wr.Indent()
		e.emitRequiredViolationLine(rules)
		e.wr.Dedent()
		e.wr.Line("} else {")
		e.wr.Indent()
		emitBody()
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	if shouldIgnoreZero(rules, inMessageOneof) {
		e.wr.Linef("if !%s.is_empty() {", valVar)
		e.wr.Indent()
		emitBody()
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	emitBody()
}

func isFieldRequired(rules *valir.FieldRules) bool {
	return rules != nil && rules.Required
}

func repeatedItemRulesOf(rules *valir.FieldRules) *valir.FieldRules {
	if rules != nil && rules.Repeated != nil {
		return rules.Repeated.Items
	}

	return nil
}

func mapValueRulesOf(rules *valir.FieldRules) *valir.FieldRules {
	if rules != nil && rules.Map != nil {
		return rules.Map.Values
	}

	return nil
}

func (e *pkgEmitter) emitSubMessageCall(valVar string, subMD protoreflect.MessageDescriptor) {
	if subMD == nil {
		return
	}
	subFull := string(subMD.FullName())
	if irMsg, inBatch := e.idx.irMsgByFullName[subFull]; inBatch && !irMsg.HasValidation && !e.opts.EmitEmpty {
		return
	}
	e.wr.Line("if !st.stop() {")
	e.wr.Indent()
	e.wr.Linef("%s::Validatable::validate_with_state(%s, st);", e.rtPath, valVar)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitFieldCELRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	for _, cr := range rules.CEL {
		if cr.Compiled != nil {
			e.emitCELCheck(valVar, nil, fd, cr, forKey)
		}
	}
	for _, pr := range rules.Predefined {
		for _, cr := range pr.Rules {
			if cr.Compiled != nil {
				e.emitCELCheck(valVar, nil, fd, cr, forKey)
			}
		}
	}
}

func (e *pkgEmitter) emitValueRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	if rules == nil {
		return
	}
	if e.emitNumericValueRules(valVar, rules, forKey) {
		return
	}
	e.emitNonNumericValueRules(valVar, fd, rules, forKey)
}

func (e *pkgEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
	switch {
	case rules.Float != nil:
		emitNumericRules(e, valVar, rules.Float, rules, forKey, true, true)
	case rules.Double != nil:
		emitNumericRules(e, valVar, rules.Double, rules, forKey, true, false)
	case rules.Int32 != nil:
		emitNumericRules(e, valVar, rules.Int32, rules, forKey, false, false)
	case rules.Int64 != nil:
		emitNumericRules(e, valVar, rules.Int64, rules, forKey, false, false)
	case rules.UInt32 != nil:
		emitNumericRules(e, valVar, rules.UInt32, rules, forKey, false, false)
	case rules.UInt64 != nil:
		emitNumericRules(e, valVar, rules.UInt64, rules, forKey, false, false)
	default:
		return false
	}

	return true
}

func (e *pkgEmitter) emitNonNumericValueRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	switch {
	case rules.Bool != nil && rules.Bool.Const != nil:
		e.emitViolationIf(
			fmt.Sprintf("%s != %t", valVar, *rules.Bool.Const),
			"bool.const", fmt.Sprintf("value must equal %t", *rules.Bool.Const), rules, forKey,
		)
	case rules.String != nil:
		e.emitStringRules(valVar, rules.String, rules, forKey)
	case rules.Bytes != nil:
		e.emitBytesRules(valVar, rules.Bytes, rules, forKey)
	case rules.Enum != nil:
		e.emitEnumRules(valVar, fd, rules.Enum, rules, forKey)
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
	emitter *pkgEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey, isFloat, isFloat32 bool,
) {
	prefix := num.RulePrefix
	if isFloat && num.Finite != nil && *num.Finite {
		fn := "is_finite_f64"
		if isFloat32 {
			fn = "is_finite_f32"
		}
		emitter.emitViolationIf(
			fmt.Sprintf("!%s::%s(%s)", emitter.rtPath, fn, valVar),
			prefix+".finite", "value must be finite", parent, forKey,
		)
	}
	emitNumericConstAndBounds(emitter, valVar, num, parent, forKey)
	if len(num.In) > 0 {
		lits := formatRustNumericLits(num.In)
		if isFloat {
			emitter.emitFloatSetCheck(valVar, lits, false, prefix+".in", "value must be in list", parent, forKey)
		} else {
			emitter.emitMatchesSetCheck(valVar, lits, false, prefix+".in", "value must be in list", parent, forKey)
		}
	}
	if len(num.NotIn) > 0 {
		lits := formatRustNumericLits(num.NotIn)
		if isFloat {
			emitter.emitFloatSetCheck(valVar, lits, true, prefix+".not_in", "value must not be in list", parent, forKey)
		} else {
			emitter.emitMatchesSetCheck(valVar, lits, true, prefix+".not_in", "value must not be in list", parent, forKey)
		}
	}
}

func emitNumericConstAndBounds[T valir.NumericType](
	emitter *pkgEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Const != nil {
		lit := formatRustNumericLit(*num.Const)
		emitter.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			prefix+".const", fmt.Sprintf("value must equal %v", *num.Const), parent, forKey,
		)
	}
	hasLow := num.Gt != nil || num.Gte != nil
	hasHigh := num.Lt != nil || num.Lte != nil
	if hasLow && hasHigh {
		emitNumericRange(emitter, valVar, num, parent, forKey)

		return
	}
	emitNumericSingleBounds(emitter, valVar, num, parent, forKey)
}

func emitNumericRange[T valir.NumericType](
	emitter *pkgEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit, highLit := formatRustNumericLit(lowVal), formatRustNumericLit(highVal)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	ruleSuffix := rangeRuleSuffix(lowInc, highInc)
	rulePathLeaf := prefix + ".gt"
	if lowInc {
		rulePathLeaf = prefix + ".gte"
	}
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		cond := fmt.Sprintf("!(%s %s %s && %s %s %s)", valVar, lowOp, lowLit, valVar, highOp, highLit)
		msg := fmt.Sprintf("value must be within range (%v, %v)", lowVal, highVal)
		emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix, rulePathLeaf, msg, parent, forKey)

		return
	}
	cond := fmt.Sprintf("!(%s %s %s || %s %s %s)", valVar, lowOp, lowLit, valVar, highOp, highLit)
	msg := fmt.Sprintf("value must be outside range (%v, %v)", highVal, lowVal)
	emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix+"_exclusive", rulePathLeaf, msg, parent, forKey)
}

func emitNumericSingleBounds[T valir.NumericType](
	emitter *pkgEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s < %s)", valVar, formatRustNumericLit(*num.Lt)),
			prefix+".lt", fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey,
		)
	}
	if num.Lte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s <= %s)", valVar, formatRustNumericLit(*num.Lte)),
			prefix+".lte", fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey,
		)
	}
	if num.Gt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s > %s)", valVar, formatRustNumericLit(*num.Gt)),
			prefix+".gt", fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey,
		)
	}
	if num.Gte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s >= %s)", valVar, formatRustNumericLit(*num.Gte)),
			prefix+".gte", fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey,
		)
	}
}

func (e *pkgEmitter) emitMatchesSetCheck(
	valVar string,
	caseLits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	pattern := strings.Join(caseLits, " | ")
	cond := fmt.Sprintf("!matches!(%s, %s)", valVar, pattern)
	if negate {
		cond = fmt.Sprintf("matches!(%s, %s)", valVar, pattern)
	}
	e.emitViolationIf(cond, ruleID, defMsg, parent, forKey)
}

func (e *pkgEmitter) emitFloatSetCheck(
	valVar string,
	caseLits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	parts := make([]string, len(caseLits))
	for idx, lit := range caseLits {
		parts[idx] = fmt.Sprintf("%s == %s", valVar, lit)
	}
	joined := strings.Join(parts, " || ")
	cond := fmt.Sprintf("!(%s)", joined)
	if negate {
		cond = joined
	}
	e.emitViolationIf(cond, ruleID, defMsg, parent, forKey)
}

func (e *pkgEmitter) emitStringRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	e.emitStringLengthRules(valVar, str, parent, forKey)
	e.emitStringByteLengthRules(valVar, str, parent, forKey)
	e.emitStringPatternAndMatchRules(valVar, str, parent, forKey)
	e.emitStringWellKnownRules(valVar, str, parent, forKey)
}

func (e *pkgEmitter) emitStringLengthRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, rustQuote(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len == nil && str.MinLen == nil && str.MaxLen == nil {
		return
	}
	lenVar := e.nextVar("_rlen")
	e.wr.Linef("let %s = %s::utf8_len(%s);", lenVar, e.rtPath, valVar)
	if str.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %d_u64", lenVar, *str.Len),
			"string.len", fmt.Sprintf("value length must be %d characters", *str.Len), parent, forKey,
		)
	}
	if str.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s < %d_u64", lenVar, *str.MinLen),
			"string.min_len", fmt.Sprintf("value length must be at least %d characters", *str.MinLen), parent, forKey,
		)
	}
	if str.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s > %d_u64", lenVar, *str.MaxLen),
			"string.max_len", fmt.Sprintf("value length must be at most %d characters", *str.MaxLen), parent, forKey,
		)
	}
}

func (e *pkgEmitter) emitStringByteLengthRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.LenBytes == nil && str.MinBytes == nil && str.MaxBytes == nil {
		return
	}
	blenVar := e.nextVar("_blen")
	e.wr.Linef("let %s = %s.len() as u64;", blenVar, valVar)
	if str.LenBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %d_u64", blenVar, *str.LenBytes),
			"string.len_bytes", fmt.Sprintf("value length must be %d bytes", *str.LenBytes), parent, forKey,
		)
	}
	if str.MinBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s < %d_u64", blenVar, *str.MinBytes),
			"string.min_bytes", fmt.Sprintf("value length must be at least %d bytes", *str.MinBytes), parent, forKey,
		)
	}
	if str.MaxBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s > %d_u64", blenVar, *str.MaxBytes),
			"string.max_bytes", fmt.Sprintf("value length must be at most %d bytes", *str.MaxBytes), parent, forKey,
		)
	}
}

func (e *pkgEmitter) emitStringPatternAndMatchRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.PatternAssetID != "" {
		e.emitViolationIf(
			fmt.Sprintf("!%s().is_match(%s)", e.reFn(str.PatternAssetID), valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.starts_with(%s)", valVar, rustQuote(*str.Prefix)),
			"string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey,
		)
	}
	if str.Suffix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.ends_with(%s)", valVar, rustQuote(*str.Suffix)),
			"string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey,
		)
	}
	if str.Contains != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.contains(%s)", valVar, rustQuote(*str.Contains)),
			"string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey,
		)
	}
	if str.NotContains != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.contains(%s)", valVar, rustQuote(*str.NotContains)),
			"string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *str.NotContains), parent, forKey,
		)
	}
	if len(str.In) > 0 {
		e.emitMatchesSetCheck(valVar, quoteRustSlice(str.In), false, "string.in", "value must be in list", parent, forKey)
	}
	if len(str.NotIn) > 0 {
		e.emitMatchesSetCheck(valVar, quoteRustSlice(str.NotIn), true, "string.not_in", "value must not be in list", parent, forKey)
	}
}

type rustFormatSpec struct {
	enabled bool
	rtFunc  string
	extra   string
	ruleID  string
	msg     string
	noEmpty bool
}

func stringFormatSpecs(str *valir.StringRules) []rustFormatSpec {
	return []rustFormatSpec{
		{str.Email, "is_email", "", "string.email", "value must be a valid email address", false},
		{str.Hostname, "is_hostname", "", "string.hostname", "value must be a valid hostname", false},
		{str.IP, "is_ip", "", "string.ip", "value must be a valid IP address", false},
		{str.IPv4, "is_ipv4", "", "string.ipv4", "value must be a valid IPv4 address", false},
		{str.IPv6, "is_ipv6", "", "string.ipv6", "value must be a valid IPv6 address", false},
		{str.URI, "is_uri", "", "string.uri", "value must be a valid URI", false},
		{str.URIRef, "is_uri_ref", "", "string.uri_ref", "value must be a valid URI reference", true},
		{str.Address, "is_address", "", "string.address", "value must be a valid hostname or IP address", false},
		{str.UUID, "is_uuid", "", "string.uuid", "value must be a valid UUID", false},
		{str.TUUID, "is_tuuid", "", "string.tuuid", "value must be a valid trimmed UUID", false},
		{str.IPWithPrefixLen, "is_ip_with_prefixlen", "", "string.ip_with_prefixlen", "value must be a valid IP with prefix length", false},
		{
			str.IPv4WithPrefixLn, "is_ipv4_with_prefixlen", "",
			"string.ipv4_with_prefixlen", "value must be a valid IPv4 with prefix length", false,
		},
		{
			str.IPv6WithPrefixLn, "is_ipv6_with_prefixlen", "",
			"string.ipv6_with_prefixlen", "value must be a valid IPv6 with prefix length", false,
		},
		{str.IPPrefix, "is_ip_prefix", "", "string.ip_prefix", "value must be a valid IP network prefix", false},
		{str.IPv4Prefix, "is_ipv4_prefix", "", "string.ipv4_prefix", "value must be a valid IPv4 network prefix", false},
		{str.IPv6Prefix, "is_ipv6_prefix", "", "string.ipv6_prefix", "value must be a valid IPv6 network prefix", false},
		{str.HostAndPort, "is_host_and_port", ", true", "string.host_and_port", "value must be a valid host:port", false},
		{str.ULID, "is_ulid", "", "string.ulid", "value must be a valid ULID", false},
		{str.ProtobufFQN, "is_protobuf_fqn", "", "string.protobuf_fqn", "value must be a valid protobuf FQN", false},
		{str.ProtobufDotFQN, "is_protobuf_dot_fqn", "", "string.protobuf_dot_fqn", "value must be a valid dot-prefixed protobuf FQN", false},
	}
}

func (e *pkgEmitter) emitStringWellKnownRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	for _, spec := range stringFormatSpecs(str) {
		if !spec.enabled {
			continue
		}
		expr := fmt.Sprintf("%s::%s(%s%s)", e.rtPath, spec.rtFunc, valVar, spec.extra)
		if spec.noEmpty {
			e.emitViolationIf("!"+expr, spec.ruleID, spec.msg, parent, forKey)
		} else {
			e.emitStringFormatCheck(valVar, expr, spec.ruleID, spec.ruleID, spec.msg, parent, forKey)
		}
	}
	e.emitStringWellKnownRegex(valVar, str, parent, forKey)
}

func (e *pkgEmitter) emitStringWellKnownRegex(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	strict := true
	if str.Strict != nil {
		strict = *str.Strict
	}
	switch str.WellKnownRegex {
	case valir.KnownRegexUnspecified:
	case valir.KnownRegexHTTPHeaderName:
		expr := fmt.Sprintf("%s::is_http_header_name(%s, %t)", e.rtPath, valVar, strict)
		e.emitStringFormatCheck(valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("!%s::is_http_header_value(%s, %t)", e.rtPath, valVar, strict)
		e.emitRuleViolationIf(cond, "string.well_known_regex.header_value",
			"string.well_known_regex", "value must be a valid HTTP header value", parent, forKey)
	}
}

func (e *pkgEmitter) emitBytesRules(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	e.emitBytesLengthAndPattern(valVar, br, parent, forKey)
	e.emitBytesSubstringAndSet(valVar, br, parent, forKey)
	e.emitBytesWellKnown(valVar, br, parent, forKey)
}

func (e *pkgEmitter) emitBytesLengthAndPattern(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.HasConst {
		cond := fmt.Sprintf("%s != %s.as_slice()", valVar, rustBytesLit(br.Const))
		e.emitViolationIf(cond, "bytes.const", "value does not equal required bytes", parent, forKey)
	}
	if br.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("(%s.len() as u64) != %d_u64", valVar, *br.Len),
			"bytes.len", fmt.Sprintf("value length must be %d bytes", *br.Len), parent, forKey,
		)
	}
	if br.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("(%s.len() as u64) < %d_u64", valVar, *br.MinLen),
			"bytes.min_len", fmt.Sprintf("value length must be at least %d bytes", *br.MinLen), parent, forKey,
		)
	}
	if br.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("(%s.len() as u64) > %d_u64", valVar, *br.MaxLen),
			"bytes.max_len", fmt.Sprintf("value length must be at most %d bytes", *br.MaxLen), parent, forKey,
		)
	}
	if br.PatternAssetID != "" {
		utf8Var := e.nextVar("_utf8")
		e.wr.Linef("let %s = match ::core::str::from_utf8(%s) {", utf8Var, valVar)
		e.wr.Indent()
		e.wr.Line("::core::result::Result::Ok(_s) => _s,")
		e.wr.Line("::core::result::Result::Err(_) => {")
		e.wr.Indent()
		e.wr.Line(`st.set_runtime_error("value must be valid UTF-8 to apply regexp");`)
		e.wr.Line("return;")
		e.wr.Dedent()
		e.wr.Line("}")
		e.wr.Dedent()
		e.wr.Line("};")
		e.emitViolationIf(
			fmt.Sprintf("!%s().is_match(%s)", e.reFn(br.PatternAssetID), utf8Var),
			"bytes.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
}

func (e *pkgEmitter) emitBytesSubstringAndSet(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.HasPrefix {
		cond := fmt.Sprintf("!%s.starts_with(%s.as_slice())", valVar, rustBytesLit(br.Prefix))
		e.emitViolationIf(cond, "bytes.prefix", "value does not have required prefix", parent, forKey)
	}
	if br.HasSuffix {
		cond := fmt.Sprintf("!%s.ends_with(%s.as_slice())", valVar, rustBytesLit(br.Suffix))
		e.emitViolationIf(cond, "bytes.suffix", "value does not have required suffix", parent, forKey)
	}
	if br.HasContains {
		cond := fmt.Sprintf("!%s::bytes_contains(%s, %s.as_slice())", e.rtPath, valVar, rustBytesLit(br.Contains))
		e.emitViolationIf(cond, "bytes.contains", "value does not contain required bytes", parent, forKey)
	}
	if len(br.In) > 0 {
		parts := make([]string, len(br.In))
		for idx, item := range br.In {
			parts[idx] = fmt.Sprintf("%s == %s.as_slice()", valVar, rustBytesLit(item))
		}
		e.emitViolationIf("!("+strings.Join(parts, " || ")+")", "bytes.in", "value must be in allowed list", parent, forKey)
	}
	if len(br.NotIn) > 0 {
		parts := make([]string, len(br.NotIn))
		for idx, item := range br.NotIn {
			parts[idx] = fmt.Sprintf("%s == %s.as_slice()", valVar, rustBytesLit(item))
		}
		e.emitViolationIf(strings.Join(parts, " || "), "bytes.not_in", "value must not be in forbidden list", parent, forKey)
	}
}

func (e *pkgEmitter) emitBytesWellKnown(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.IP {
		e.emitViolationIf(fmt.Sprintf("!%s::is_ip_bytes(%s)", e.rtPath, valVar),
			"bytes.ip", "value must be a valid IP address", parent, forKey)
	}
	if br.IPv4 {
		e.emitViolationIf(fmt.Sprintf("!%s::is_ipv4_bytes(%s)", e.rtPath, valVar),
			"bytes.ipv4", "value must be a valid IPv4 address", parent, forKey)
	}
	if br.IPv6 {
		e.emitViolationIf(fmt.Sprintf("!%s::is_ipv6_bytes(%s)", e.rtPath, valVar),
			"bytes.ipv6", "value must be a valid IPv6 address", parent, forKey)
	}
	if br.UUID {
		e.emitBytesUUIDCheck(valVar, parent, forKey)
	}
}

func (e *pkgEmitter) emitBytesUUIDCheck(valVar string, parent *valir.FieldRules, forKey bool) {
	code, _ := valir.ResolveCode(e.curFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
	msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
	rp := e.rulePathPrefix + "bytes.uuid"
	e.wr.Linef("if %s.is_empty() {", valVar)
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(\"bytes.uuid_empty\", %s, %s, %s, %t, %t) { return; }",
		rustQuote(rp), rustQuote(code), rustQuote(msg), forKey, parent.Shadow)
	e.wr.Dedent()
	e.wr.Linef("} else if !%s::is_uuid_bytes(%s) {", e.rtPath, valVar)
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(\"bytes.uuid\", %s, %s, %s, %t, %t) { return; }",
		rustQuote(rp), rustQuote(code), rustQuote(msg), forKey, parent.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitEnumRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	er *valir.EnumRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if er.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %d_i32", valVar, *er.Const),
			"enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey,
		)
	}
	if er.DefinedOnly && fd != nil && fd.Enum() != nil {
		nums := definedEnumNumberLits(fd.Enum())
		e.emitMatchesSetCheck(valVar, nums, false, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		e.emitMatchesSetCheck(valVar, formatRustNumericLits(er.In), false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		e.emitMatchesSetCheck(valVar, formatRustNumericLits(er.NotIn), true, "enum.not_in", "value must not be in list", parent, forKey)
	}
}

func definedEnumNumberLits(ed protoreflect.EnumDescriptor) []string {
	vals := ed.Values()
	seen := make(map[int32]struct{}, vals.Len())
	nums := make([]int32, 0, vals.Len())
	for idx := range vals.Len() {
		num := int32(vals.Get(idx).Number())
		if _, dup := seen[num]; !dup {
			seen[num] = struct{}{}
			nums = append(nums, num)
		}
	}
	slices.Sort(nums)
	out := make([]string, len(nums))
	for idx, num := range nums {
		out[idx] = formatRustInt32Lit(num)
	}

	return out
}

func (e *pkgEmitter) emitAnyRules(
	valVar string,
	ar *valir.AnyRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	tuVar := e.nextVar("_tu")
	e.wr.Linef("let %s: &str = %s.type_url.as_str();", tuVar, valVar)
	if len(ar.In) > 0 {
		e.emitMatchesSetCheck(tuVar, quoteRustSlice(ar.In), false, "any.in", "type URL must be in allowed list", parent, forKey)
	}
	if len(ar.NotIn) > 0 {
		e.emitMatchesSetCheck(tuVar, quoteRustSlice(ar.NotIn), true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
	}
}

func (e *pkgEmitter) emitDurationRules(
	valVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	dVar := e.nextVar("_dur")
	e.wr.Linef("let %s: i128 = %s::duration_to_nanos(%s);", dVar, e.rtPath, valVar)
	if dr.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", dVar, formatRustI128Lit(int64(*dr.Const))),
			"duration.const", "duration must equal required value", parent, forKey,
		)
	}
	hasLow := dr.Gt != nil || dr.Gte != nil
	hasHigh := dr.Lt != nil || dr.Lte != nil
	if hasLow && hasHigh {
		e.emitDurationRange(dVar, dr, parent, forKey)
	} else {
		e.emitDurationSingleBounds(dVar, dr, parent, forKey)
	}
	if len(dr.In) > 0 {
		e.emitMatchesSetCheck(dVar, formatDurationNanosLits(dr.In), false, "duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		e.emitMatchesSetCheck(dVar, formatDurationNanosLits(dr.NotIn), true, "duration.not_in", "duration must not be in list", parent, forKey)
	}
}

func (e *pkgEmitter) emitDurationRange(
	dVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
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
	lowExpr := fmt.Sprintf("%s %s %s", dVar, lowOp, formatRustI128Lit(int64(lowVal)))
	highExpr := fmt.Sprintf("%s %s %s", dVar, highOp, formatRustI128Lit(int64(highVal)))
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr),
			"duration."+suf, rpLeaf, "duration out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey)
}

func (e *pkgEmitter) emitDurationSingleBounds(
	dVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if dr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", dVar, formatRustI128Lit(int64(*dr.Lt))),
			"duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", dVar, formatRustI128Lit(int64(*dr.Lte))),
			"duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", dVar, formatRustI128Lit(int64(*dr.Gt))),
			"duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", dVar, formatRustI128Lit(int64(*dr.Gte))),
			"duration.gte", "duration must be greater than or equal to bound", parent, forKey)
	}
}

func (e *pkgEmitter) emitTimestampRules(
	valVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	tVar := e.nextVar("_ts")
	e.wr.Linef("let %s: i128 = %s::timestamp_to_nanos(%s);", tVar, e.rtPath, valVar)
	if tr.Const != nil {
		e.emitViolationIf(fmt.Sprintf("%s != %s", tVar, timeNanosI128Expr(*tr.Const)),
			"timestamp.const", "timestamp must equal required value", parent, forKey)
	}
	e.emitTimestampNowRules(tVar, tr, parent, forKey)
	hasLow := tr.Gt != nil || tr.Gte != nil
	hasHigh := tr.Lt != nil || tr.Lte != nil
	if hasLow && hasHigh {
		e.emitTimestampRange(tVar, tr, parent, forKey)
	} else {
		e.emitTimestampSingleBounds(tVar, tr, parent, forKey)
	}
}

func (e *pkgEmitter) emitTimestampNowRules(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if !tr.LtNow && !tr.GtNow && tr.Within == nil {
		return
	}
	nowVar := e.nextVar("_now")
	e.wr.Linef("let %s: i128 = st.now_nanos();", nowVar)
	if tr.LtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, nowVar),
			"timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, nowVar),
			"timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		wLit := formatRustI128Lit(int64(*tr.Within))
		cond := fmt.Sprintf("(%s - %s > %s || %s - %s > %s)", tVar, nowVar, wLit, nowVar, tVar, wLit)
		e.emitViolationIf(cond, "timestamp.within", "timestamp must be within duration of now", parent, forKey)
	}
}

func (e *pkgEmitter) emitTimestampRange(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	lowVal, lowInc := timeBound(tr.Gt, tr.Gte)
	highVal, highInc := timeBound(tr.Lt, tr.Lte)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	lowExpr := fmt.Sprintf("%s %s %s", tVar, lowOp, timeNanosI128Expr(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", tVar, highOp, timeNanosI128Expr(highVal))
	suf := rangeRuleSuffix(lowInc, highInc)
	rpLeaf := "timestamp.gt"
	if lowInc {
		rpLeaf = "timestamp.gte"
	}
	if lowVal.Before(highVal) || (lowVal.Equal(highVal) && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr),
			"timestamp."+suf, rpLeaf, "timestamp out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"timestamp."+suf+"_exclusive", rpLeaf, "timestamp must be outside range", parent, forKey)
}

func (e *pkgEmitter) emitTimestampSingleBounds(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if tr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, timeNanosI128Expr(*tr.Lt)),
			"timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", tVar, timeNanosI128Expr(*tr.Lte)),
			"timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, timeNanosI128Expr(*tr.Gt)),
			"timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", tVar, timeNanosI128Expr(*tr.Gte)),
			"timestamp.gte", "timestamp must be at or after bound", parent, forKey)
	}
}

func (e *pkgEmitter) emitFieldMaskRules(
	valVar string,
	fmr *valir.FieldMaskRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	pVar := e.nextVar("_fmp")
	e.wr.Linef("let %s = %s.paths.as_slice();", pVar, valVar)
	if fmr.HasConst {
		cond := fmt.Sprintf("!%s::field_mask_equal(%s, &[%s])", e.rtPath, pVar, rustQuotedCSV(fmr.Const))
		e.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		itemVar := e.nextVar("_p")
		e.wr.Linef("for %s in %s {", itemVar, pVar)
		e.wr.Indent()
		cond := fmt.Sprintf("!%s::field_mask_matches_any(%s.as_str(), &[%s])", e.rtPath, itemVar, rustQuotedCSV(fmr.In))
		e.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
		e.wr.Dedent()
		e.wr.Line("}")
	}
	if len(fmr.NotIn) > 0 {
		itemVar := e.nextVar("_p")
		e.wr.Linef("for %s in %s {", itemVar, pVar)
		e.wr.Indent()
		cond := fmt.Sprintf("%s::field_mask_matches_any(%s.as_str(), &[%s])", e.rtPath, itemVar, rustQuotedCSV(fmr.NotIn))
		e.emitViolationIf(cond, "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
		e.wr.Dedent()
		e.wr.Line("}")
	}
}

func (e *pkgEmitter) emitRepeatedValidation(
	valVar string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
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
	if isElemIgnored(itemsRules) {
		return
	}
	if !hasExecutableElemRule(itemsRules, isMsgOrGroup(fld.Kind)) && !hasRepeatedMsg {
		return
	}

	idxVar := e.nextVar("_i")
	rawItemVar := e.nextVar("_raw_item")
	e.wr.Linef("for (%s, %s) in %s.iter().enumerate() {", idxVar, rawItemVar, valVar)
	e.wr.Indent()
	e.wr.Linef("st.set_top_index(%s as u64);", idxVar)
	e.emitRepeatedItemRules(rawItemVar, fld, fd, itemsRules)
	if hasRepeatedMsg {
		e.emitSubMessageCall(rawItemVar, fd.Message())
	}
	e.wr.Line("if st.stop() { break; }")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("st.clear_top_subscript();")
}

func (e *pkgEmitter) emitRepeatedBoundsAndUnique(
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
			fmt.Sprintf("(%s.len() as u64) < %d_u64", valVar, *rr.MinItems),
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("(%s.len() as u64) > %d_u64", valVar, *rr.MaxItems),
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if !rr.Unique {
		return
	}
	elemKind := fld.Kind
	if fld.IsWrapper {
		elemKind = fld.WrapperKind
	}
	if isMsgOrGroup(elemKind) {
		return
	}
	uniqueFn := rustUniqueHelper(elemKind)
	e.emitViolationIf(
		fmt.Sprintf("!%s::%s(%s.as_slice())", e.rtPath, uniqueFn, valVar),
		"repeated.unique", "repeated value must contain unique items", parent, false,
	)
}

func rustUniqueHelper(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BytesKind:
		return "unique_bytes"
	case protoreflect.FloatKind:
		return "unique_f32"
	case protoreflect.DoubleKind:
		return "unique_f64"
	default:
		return "unique_hash"
	}
}

func (e *pkgEmitter) emitRepeatedItemRules(
	rawItemVar string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	itemsRules *valir.FieldRules,
) {
	if itemsRules == nil {
		return
	}
	e.withRulePrefix("repeated.items.", func() {
		itemVar, effKind := e.bindSingularValue(rawItemVar, fld)
		if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(effKind) {
			e.wr.Linef("if %s {", rustNonZeroExpr(itemVar, effKind))
			e.wr.Indent()
			e.emitValueRules(itemVar, fd, itemsRules, false)
			e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
			e.wr.Dedent()
			e.wr.Line("}")

			return
		}
		e.emitValueRules(itemVar, fd, itemsRules, false)
		e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
	})
}

func (e *pkgEmitter) emitMapValidation(
	valVar string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	mr := mapRulesOf(rules)
	e.emitMapPairBounds(valVar, mr, rules)

	keyRules, valRules, noSparse := unpackMapRules(mr)
	valFD := fld.Descriptor.MapValue()
	hasKeyChecks := keyRules != nil && hasExecutableElemRule(keyRules, false) && keyRules.Ignore != valir.IgnoreAlways
	hasValChecks := !isElemIgnored(valRules) &&
		(hasExecutableElemRule(valRules, isMsgOrGroup(valFD.Kind())) || hasMapValMsg || noSparse)
	if !hasKeyChecks && !hasValChecks {
		return
	}

	e.emitMapEntryLoop(valVar, fld.Descriptor.MapKey(), valFD, keyRules, valRules, hasKeyChecks, hasValChecks, hasMapValMsg)
}

func mapRulesOf(rules *valir.FieldRules) *valir.MapRules {
	if rules == nil {
		return nil
	}

	return rules.Map
}

func unpackMapRules(mr *valir.MapRules) (*valir.FieldRules, *valir.FieldRules, bool) {
	if mr == nil {
		return nil, nil, false
	}

	return mr.Keys, mr.Values, mr.NoSparse
}

func (e *pkgEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil {
		return
	}
	if mr.MinPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("(%s.len() as u64) < %d_u64", valVar, *mr.MinPairs),
			"map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), parent, false,
		)
	}
	if mr.MaxPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("(%s.len() as u64) > %d_u64", valVar, *mr.MaxPairs),
			"map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), parent, false,
		)
	}
}

func (e *pkgEmitter) emitMapEntryLoop(
	valVar string,
	keyFD, valFD protoreflect.FieldDescriptor,
	keyRules, valRules *valir.FieldRules,
	hasKeyChecks, hasValChecks, hasMapValMsg bool,
) {
	rawKVar := e.nextVar("_mk_raw")
	rawVVar := ""
	if hasValChecks {
		rawVVar = e.nextVar("_mv_raw")
		e.wr.Linef("for (%s, %s) in %s.iter() {", rawKVar, rawVVar, valVar)
	} else {
		e.wr.Linef("for %s in %s.keys() {", rawKVar, valVar)
	}
	e.wr.Indent()
	kVar := e.bindMapKey(rawKVar, keyFD.Kind())
	e.emitMapKeySubscript(kVar, keyFD.Kind())
	if hasKeyChecks {
		e.emitMapKeyChecks(kVar, keyFD, keyRules)
	}
	if hasValChecks {
		e.emitMapValueChecks(rawVVar, valFD, valRules, hasMapValMsg)
	}
	e.wr.Line("if st.stop() { break; }")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("st.clear_top_subscript();")
}

func (e *pkgEmitter) bindMapKey(rawKVar string, keyKind protoreflect.Kind) string {
	kVar := e.nextVar("_mk")
	if keyKind == protoreflect.StringKind {
		e.wr.Linef("let %s: &str = %s.as_str();", kVar, rawKVar)
	} else {
		e.wr.Linef("let %s = *%s;", kVar, rawKVar)
	}

	return kVar
}

func (e *pkgEmitter) emitMapKeySubscript(kVar string, keyKind protoreflect.Kind) {
	switch keyKind {
	case protoreflect.StringKind:
		e.wr.Linef("st.set_top_string_key(%s);", kVar)
	case protoreflect.BoolKind:
		e.wr.Linef("st.set_top_bool_key(%s);", kVar)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		e.wr.Linef("st.set_top_uint_key(%s as u64);", kVar)
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		e.wr.Linef("st.set_top_uint_key(%s);", kVar)
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		e.wr.Linef("st.set_top_int_key(%s);", kVar)
	default:
		e.wr.Linef("st.set_top_int_key(%s as i64);", kVar)
	}
}

func (e *pkgEmitter) emitMapKeyChecks(kVar string, keyFD protoreflect.FieldDescriptor, keyRules *valir.FieldRules) {
	e.withRulePrefix("map.keys.", func() {
		if keyRules.Ignore == valir.IgnoreIfZeroValue {
			e.wr.Linef("if %s {", rustNonZeroExpr(kVar, keyFD.Kind()))
			e.wr.Indent()
			e.emitValueRules(kVar, keyFD, keyRules, true)
			e.emitFieldCELRules(kVar, keyFD, keyRules, true)
			e.wr.Dedent()
			e.wr.Line("}")

			return
		}
		e.emitValueRules(kVar, keyFD, keyRules, true)
		e.emitFieldCELRules(kVar, keyFD, keyRules, true)
	})
}

func (e *pkgEmitter) emitMapValueChecks(
	rawVVar string,
	valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
	hasMapValMsg bool,
) {
	if valRules != nil {
		e.withRulePrefix("map.values.", func() {
			e.emitMapValueRuleBody(rawVVar, valFD, valRules)
		})
	}
	if hasMapValMsg && valFD.Message() != nil {
		e.emitSubMessageCall(rawVVar, valFD.Message())
	}
}

func (e *pkgEmitter) emitMapValueRuleBody(
	rawVVar string,
	valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
) {
	synth := buildSyntheticField(valFD, valRules)
	vVar, effKind := e.bindSingularValue(rawVVar, synth)
	if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(effKind) {
		e.wr.Linef("if %s {", rustNonZeroExpr(vVar, effKind))
		e.wr.Indent()
		e.emitValueRules(vVar, valFD, valRules, false)
		e.emitFieldCELRules(vVar, valFD, valRules, false)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	e.emitValueRules(vVar, valFD, valRules, false)
	e.emitFieldCELRules(vVar, valFD, valRules, false)
}

func (e *pkgEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.curFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.wr.Linef("if %s.is_empty() {", valVar)
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(%s, %s, %s, %s, %t, %t) { return; }",
		rustQuote(ruleID+"_empty"), rustQuote(rp), rustQuote(code), rustQuote(msg), forKey, rules.Shadow)
	e.wr.Dedent()
	e.wr.Linef("} else if !(%s) {", validExpr)
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(%s, %s, %s, %s, %t, %t) { return; }",
		rustQuote(ruleID), rustQuote(rp), rustQuote(code), rustQuote(msg), forKey, rules.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitViolationIf(
	cond, ruleID, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	e.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, rules, forKey)
}

func (e *pkgEmitter) emitRuleViolationIf(
	cond, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.curFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.wr.Linef("if %s {", cond)
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(%s, %s, %s, %s, %t, %t) { return; }",
		rustQuote(ruleID), rustQuote(rp), rustQuote(code), rustQuote(msg), forKey, rules.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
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

func rustHasFieldExpr(recv string, parentMD protoreflect.MessageDescriptor, fd protoreflect.FieldDescriptor) string {
	if isRealOneofMember(fd) {
		oneofPath := OneofEnumRustPath(parentMD, fd.ContainingOneof())
		oneofField := prostOneofFieldName(fd.ContainingOneof())
		variant := prostOneofVariantName(fd)

		return fmt.Sprintf("matches!(%s.%s, ::core::option::Option::Some(%s::%s(..)))",
			recv, oneofField, oneofPath, variant)
	}
	fName := prostFieldName(fd)
	if isRustOptionField(fd) {
		return fmt.Sprintf("%s.%s.is_some()", recv, fName)
	}
	if fd.IsMap() || fd.IsList() {
		return fmt.Sprintf("!%s.%s.is_empty()", recv, fName)
	}
	if fd.Cardinality() == protoreflect.Required {
		return rustTrueLit
	}

	return rustNonZeroFieldExpr(recv+"."+fName, fd.Kind())
}

func rustNonZeroFieldExpr(fieldAccess string, kind protoreflect.Kind) string {
	return rustNonZeroExpr(fieldAccess, kind)
}

func rustNonZeroExpr(valVar string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return valVar
	case protoreflect.StringKind, protoreflect.BytesKind:
		return "!" + valVar + ".is_empty()"
	case protoreflect.FloatKind:
		return valVar + " != 0.0_f32"
	case protoreflect.DoubleKind:
		return valVar + " != 0.0_f64"
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.EnumKind:
		return valVar + " != 0_i32"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return valVar + " != 0_i64"
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return valVar + " != 0_u32"
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return valVar + " != 0_u64"
	default:
		return rustTrueLit
	}
}

func formatRustNumericLit[T valir.NumericType](val T) string {
	switch typed := any(val).(type) {
	case float32:
		return formatRustFloat32Lit(typed)
	case float64:
		return formatRustFloat64Lit(typed)
	case int32:
		return formatRustInt32Lit(typed)
	case int64:
		return formatRustInt64Lit(typed)
	case uint32:
		return strconv.FormatUint(uint64(typed), decimalBase) + "_u32"
	case uint64:
		return strconv.FormatUint(typed, decimalBase) + "_u64"
	default:
		return fmt.Sprint(val)
	}
}

func formatRustInt32Lit(val int32) string {
	if val == math.MinInt32 {
		return "i32::MIN"
	}

	return strconv.FormatInt(int64(val), decimalBase) + "_i32"
}

func formatRustInt64Lit(val int64) string {
	if val == math.MinInt64 {
		return "i64::MIN"
	}

	return strconv.FormatInt(val, decimalBase) + "_i64"
}

func formatRustI128Lit(val int64) string {
	return strconv.FormatInt(val, decimalBase) + "_i128"
}

func formatRustFloat32Lit(val float32) string {
	f64 := float64(val)
	if math.IsNaN(f64) {
		return "f32::NAN"
	}
	if math.IsInf(f64, 1) {
		return "f32::INFINITY"
	}
	if math.IsInf(f64, -1) {
		return "f32::NEG_INFINITY"
	}
	txt := strconv.FormatFloat(f64, 'g', -1, float32BitSize)
	if !strings.ContainsAny(txt, ".eE") {
		txt += ".0"
	}

	return txt + "_f32"
}

func formatRustFloat64Lit(val float64) string {
	if math.IsNaN(val) {
		return "f64::NAN"
	}
	if math.IsInf(val, 1) {
		return "f64::INFINITY"
	}
	if math.IsInf(val, -1) {
		return "f64::NEG_INFINITY"
	}
	txt := strconv.FormatFloat(val, 'g', -1, float64BitSize)
	if !strings.ContainsAny(txt, ".eE") {
		txt += ".0"
	}

	return txt + "_f64"
}

func formatRustNumericLits[T valir.NumericType](vals []T) []string {
	out := make([]string, len(vals))
	for idx, val := range vals {
		out[idx] = formatRustNumericLit(val)
	}

	return out
}

func formatDurationNanosLits(durs []time.Duration) []string {
	out := make([]string, len(durs))
	for idx, dur := range durs {
		out[idx] = formatRustI128Lit(int64(dur))
	}

	return out
}

func timeNanosI128Expr(ts time.Time) string {
	return fmt.Sprintf("(%d_i128 * %d_i128 + %d_i128)", ts.Unix(), nanosPerSec, ts.Nanosecond())
}

func quoteRustSlice(items []string) []string {
	out := make([]string, len(items))
	for idx, item := range items {
		out[idx] = rustQuote(item)
	}

	return out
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

func skipKey(fields []string) string {
	return rustQuotedCSV(fields)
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
	if hasScalarNonNumericExec(rules) {
		return true
	}

	return hasWKTNonNumericExec(rules)
}

func hasScalarNonNumericExec(rules *valir.FieldRules) bool {
	switch {
	case rules.Bool != nil && rules.Bool.Const != nil:
		return true
	case rules.String != nil:
		return hasStringExec(rules.String)
	case rules.Bytes != nil:
		return hasBytesExec(rules.Bytes)
	case rules.Enum != nil:
		return hasEnumExec(rules.Enum)
	default:
		return false
	}
}

func hasWKTNonNumericExec(rules *valir.FieldRules) bool {
	switch {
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

func hasEnumExec(er *valir.EnumRules) bool {
	return er.Const != nil || er.DefinedOnly || len(er.In) > 0 || len(er.NotIn) > 0
}

func hasStringExec(str *valir.StringRules) bool {
	return hasStringLenExec(str) || hasStringMatchExec(str) || hasStringIPExec(str) || hasStringHostURIExec(str) || hasStringIdentityExec(str)
}

func hasStringLenExec(str *valir.StringRules) bool {
	return str.Const != nil || str.Len != nil || str.MinLen != nil || str.MaxLen != nil ||
		str.LenBytes != nil || str.MinBytes != nil || str.MaxBytes != nil
}

func hasStringMatchExec(str *valir.StringRules) bool {
	return str.PatternAssetID != "" || str.Prefix != nil || str.Suffix != nil ||
		str.Contains != nil || str.NotContains != nil || len(str.In) > 0 || len(str.NotIn) > 0
}

func hasStringIPExec(str *valir.StringRules) bool {
	return str.IP || str.IPv4 || str.IPv6 || str.IPWithPrefixLen || str.IPv4WithPrefixLn ||
		str.IPv6WithPrefixLn || str.IPPrefix || str.IPv4Prefix || str.IPv6Prefix
}

func hasStringHostURIExec(str *valir.StringRules) bool {
	return str.Hostname || str.URI || str.URIRef || str.Address || str.HostAndPort
}

func hasStringIdentityExec(str *valir.StringRules) bool {
	return str.Email || str.UUID || str.TUUID || str.ULID ||
		str.ProtobufFQN || str.ProtobufDotFQN || str.WellKnownRegex != valir.KnownRegexUnspecified
}

func hasBytesExec(br *valir.BytesRules) bool {
	return hasBytesLenPatternExec(br) || hasBytesMatchExec(br) || hasBytesWellKnownExec(br)
}

func hasBytesLenPatternExec(br *valir.BytesRules) bool {
	return br.HasConst || br.Len != nil || br.MinLen != nil || br.MaxLen != nil || br.PatternAssetID != ""
}

func hasBytesMatchExec(br *valir.BytesRules) bool {
	return br.HasPrefix || br.HasSuffix || br.HasContains || len(br.In) > 0 || len(br.NotIn) > 0
}

func hasBytesWellKnownExec(br *valir.BytesRules) bool {
	return br.IP || br.IPv4 || br.IPv6 || br.UUID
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

func hasExecutableElemRule(elem *valir.FieldRules, elemIsMsg bool) bool {
	if elem == nil || elem.Ignore == valir.IgnoreAlways || elem.PGVMessageSkip {
		return false
	}

	return (elemIsMsg && elem.Required) || hasExecutableValueRules(elem) || hasCompiledCEL(elem)
}

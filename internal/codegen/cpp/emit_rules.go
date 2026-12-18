package cpp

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

func (e *fileEmitter) emitFieldOnRecv(
	recv string,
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
		e.src.Linef("if (!st.ShouldSkipField(%s)) {", cppStringViewLit(fld.Name))
		e.src.Indent()
		e.emitFieldScope(fld)

		if rules != nil && len(rules.SkippedFields) > 0 {
			e.src.Linef("const %s::ValidationState::SkipsScope %s(st, %s);",
				cppRuntimeNS, e.nextVar("_ss"), e.skipVarByKey[skipKey(rules.SkippedFields)])
		}

		e.emitFieldBody(recv, fld, fd, rules, flags, inMessageOneof)

		e.src.Line("if (st.Stop()) { return; }")
		e.src.Dedent()
		e.src.Line("}")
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

func (e *fileEmitter) emitFieldScope(fld *valir.Field) {
	fsVar := e.nextVar("_fs")
	if fld.IsMap {
		e.src.Linef("const %s::ValidationState::FieldScope %s(st, %d, %s, %d, %d, %d);",
			cppRuntimeNS, fsVar, fld.Number, cppStringViewLit(fld.Name), int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()), int32(fld.Descriptor.MapValue().Kind()))

		return
	}
	e.src.Linef("const %s::ValidationState::FieldScope %s(st, %d, %s, %d, 0, 0);",
		cppRuntimeNS, fsVar, fld.Number, cppStringViewLit(fld.Name), int32(fld.Kind))
}

func (e *fileEmitter) emitFieldBody(
	recv string,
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
	case fld.HasPresence:
		e.emitPresenceSingularFieldBody(recv, fld, fd, rules, flags.nestedMsg, inMessageOneof)
	default:
		e.emitImplicitSingularFieldBody(recv, fld, fd, rules, flags.nestedMsg, inMessageOneof)
	}
}

func (e *fileEmitter) emitPresenceSingularFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg, inMessageOneof bool,
) {
	hasExec := hasSingularExec(rules, nestedMsg)
	if !isFieldRequired(rules) && !hasExec {
		return
	}
	e.src.Linef("if (%s.%s()) {", recv, HasFieldMethod(fd))
	e.src.Indent()
	if hasExec {
		e.emitBoundSingularValidation(recv+"."+FieldName(fd)+"()", fld, fd, rules, nestedMsg, inMessageOneof)
	}
	e.src.Dedent()
	if isFieldRequired(rules) {
		e.emitRequiredElseViolation(rules)
	} else {
		e.src.Line("}")
	}
}

func (e *fileEmitter) emitImplicitSingularFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg, inMessageOneof bool,
) {
	hasExec := hasSingularExec(rules, nestedMsg)
	if !isFieldRequired(rules) && !hasExec {
		return
	}
	valVar, effKind := e.bindValueExpr(recv+"."+FieldName(fd)+"()", fld)
	if isFieldRequired(rules) {
		e.src.Linef("if (!(%s)) {", cppNonZeroExpr(valVar, effKind))
		e.src.Indent()
		e.emitRequiredViolationLine(rules)
		e.src.Dedent()
		e.src.Line("} else {")
		e.src.Indent()
		if hasExec {
			e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
		}
		e.src.Dedent()
		e.src.Line("}")

		return
	}
	if shouldIgnoreZero(rules, inMessageOneof) && !isMsgOrGroup(effKind) {
		e.src.Linef("if (%s) {", cppNonZeroExpr(valVar, effKind))
		e.src.Indent()
		e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
		e.src.Dedent()
		e.src.Line("}")

		return
	}
	e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
}

func (e *fileEmitter) emitBoundSingularValidation(
	accessExpr string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg, inMessageOneof bool,
) {
	valVar, effKind := e.bindValueExpr(accessExpr, fld)
	if needsBoundZeroGuard(fld, rules, inMessageOneof) {
		e.src.Linef("if (%s) {", cppNonZeroExpr(valVar, effKind))
		e.src.Indent()
		e.emitSingularValueChecks(valVar, fld, fd, rules, nestedMsg)
		e.src.Dedent()
		e.src.Line("}")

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

func (e *fileEmitter) bindValueExpr(accessExpr string, fld *valir.Field) (string, protoreflect.Kind) {
	effKind := fld.Kind
	expr := accessExpr
	if fld.IsWrapper {
		effKind = fld.WrapperKind
		expr = accessExpr + ".value()"
	}
	valVar := e.nextVar("_v")
	switch {
	case isMsgOrGroup(effKind):
		e.src.Linef("const auto& %s = %s;", valVar, expr)
	case effKind == protoreflect.StringKind || effKind == protoreflect.BytesKind:
		e.src.Linef("const std::string_view %s(%s);", valVar, expr)
	case effKind == protoreflect.EnumKind:
		e.src.Linef("const auto %s = static_cast<std::int32_t>(%s);", valVar, expr)
	default:
		e.src.Linef("const auto %s = %s;", valVar, expr)
	}

	return valVar, effKind
}

func (e *fileEmitter) emitSingularValueChecks(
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

func (e *fileEmitter) emitRequiredElseViolation(rules *valir.FieldRules) {
	e.src.Line("} else {")
	e.src.Indent()
	e.emitRequiredViolationLine(rules)
	e.src.Dedent()
	e.src.Line("}")
}

func (e *fileEmitter) emitRequiredViolationLine(rules *valir.FieldRules) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, "required")
	msg := resolveMessage(rules, "required", "value is required")
	e.src.Linef("st.AddViolation(%s, %s, %s, %s, false, %t);",
		cppStringViewLit("required"), cppStringViewLit(e.rulePathPrefix+"required"),
		cppStringViewLit(code), cppStringViewLit(msg), rules.Shadow)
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

func (e *fileEmitter) emitRepeatedFieldBody(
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
	e.src.Linef("const auto& %s = %s.%s();", valVar, recv, FieldName(fd))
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

func (e *fileEmitter) emitMapFieldBody(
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
	e.src.Linef("const auto& %s = %s.%s();", valVar, recv, FieldName(fd))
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

func (e *fileEmitter) emitCollectionGuard(
	valVar string,
	rules *valir.FieldRules,
	inMessageOneof bool,
	emitBody func(),
) {
	if isFieldRequired(rules) {
		e.src.Linef("if (%s.empty()) {", valVar)
		e.src.Indent()
		e.emitRequiredViolationLine(rules)
		e.src.Dedent()
		e.src.Line("} else {")
		e.src.Indent()
		emitBody()
		e.src.Dedent()
		e.src.Line("}")

		return
	}
	if shouldIgnoreZero(rules, inMessageOneof) {
		e.src.Linef("if (!%s.empty()) {", valVar)
		e.src.Indent()
		emitBody()
		e.src.Dedent()
		e.src.Line("}")

		return
	}
	emitBody()
}

func (e *fileEmitter) shouldEmitSubMessageCall(subMD protoreflect.MessageDescriptor) bool {
	if subMD == nil {
		return false
	}
	subFull := string(subMD.FullName())
	if isWKTLeaf(subFull) || isWrapperMsgName(subFull) {
		return false
	}
	if subMD.ParentFile() != nil && isSystemProtoPath(subMD.ParentFile().Path()) {
		return false
	}
	if irMsg, inBatch := e.idx.irMsgByFullName[subFull]; inBatch && !irMsg.HasValidation && !e.opts.EmitEmpty {
		return false
	}

	return true
}

func (e *fileEmitter) emitSubMessageCall(valVar string, subMD protoreflect.MessageDescriptor) {
	if !e.shouldEmitSubMessageCall(subMD) {
		return
	}
	pkgPrefix := QualifiedNamespacePrefix(string(subMD.ParentFile().Package()))
	e.src.Line("if (!st.Stop()) {")
	e.src.Indent()
	e.src.Linef("%sValidateWithState(%s, st);", pkgPrefix, valVar)
	e.src.Dedent()
	e.src.Line("}")
}

func (e *fileEmitter) emitFieldCELRules(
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

func (e *fileEmitter) emitValueRules(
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

func (e *fileEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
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

func (e *fileEmitter) emitNonNumericValueRules(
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
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey, isFloat, isFloat32 bool,
) {
	prefix := num.RulePrefix
	if isFloat && num.Finite != nil && *num.Finite {
		fn := "IsFinite64"
		if isFloat32 {
			fn = "IsFinite32"
		}
		emitter.emitViolationIf(
			fmt.Sprintf("!%s::%s(%s)", cppRuntimeNS, fn, valVar),
			prefix+".finite", "value must be finite", parent, forKey,
		)
	}
	emitNumericConstAndBounds(emitter, valVar, num, parent, forKey)
	if len(num.In) > 0 {
		lits := formatCPPNumericLits(num.In)
		if isFloat {
			emitter.emitEqSetCheck(valVar, lits, false, prefix+".in", "value must be in list", parent, forKey)
		} else {
			emitter.emitSwitchSetCheck(valVar, lits, false, prefix+".in", "value must be in list", parent, forKey)
		}
	}
	if len(num.NotIn) > 0 {
		lits := formatCPPNumericLits(num.NotIn)
		if isFloat {
			emitter.emitEqSetCheck(valVar, lits, true, prefix+".not_in", "value must not be in list", parent, forKey)
		} else {
			emitter.emitSwitchSetCheck(valVar, lits, true, prefix+".not_in", "value must not be in list", parent, forKey)
		}
	}
}

func emitNumericConstAndBounds[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Const != nil {
		lit := formatCPPNumericLit(*num.Const)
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
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit, highLit := formatCPPNumericLit(lowVal), formatCPPNumericLit(highVal)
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
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s < %s)", valVar, formatCPPNumericLit(*num.Lt)),
			prefix+".lt", fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey,
		)
	}
	if num.Lte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s <= %s)", valVar, formatCPPNumericLit(*num.Lte)),
			prefix+".lte", fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey,
		)
	}
	if num.Gt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s > %s)", valVar, formatCPPNumericLit(*num.Gt)),
			prefix+".gt", fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey,
		)
	}
	if num.Gte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s >= %s)", valVar, formatCPPNumericLit(*num.Gte)),
			prefix+".gte", fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey,
		)
	}
}

func (e *fileEmitter) emitSwitchSetCheck(
	valVar string,
	caseLits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	dedup := dedupStrings(caseLits)
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, ruleID)
	msg := resolveMessage(parent, ruleID, defMsg)
	rp := e.rulePathPrefix + ruleID

	e.src.Linef("switch (%s) {", valVar)
	e.src.Indent()
	for _, lit := range dedup {
		e.src.Linef("case %s:", lit)
	}
	e.src.Indent()
	if negate {
		e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			cppStringViewLit(ruleID), cppStringViewLit(rp),
			cppStringViewLit(code), cppStringViewLit(msg), forKey, parent.Shadow)
	}
	e.src.Line("break;")
	e.src.Dedent()
	e.src.Line("default:")
	e.src.Indent()
	if !negate {
		e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			cppStringViewLit(ruleID), cppStringViewLit(rp),
			cppStringViewLit(code), cppStringViewLit(msg), forKey, parent.Shadow)
	}
	e.src.Line("break;")
	e.src.Dedent()
	e.src.Dedent()
	e.src.Line("}")
}

func dedupStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if _, dup := seen[item]; dup {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}

	return out
}

func (e *fileEmitter) emitEqSetCheck(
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

func (e *fileEmitter) emitStringRules(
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

func (e *fileEmitter) emitStringLengthRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, cppStringViewLit(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len == nil && str.MinLen == nil && str.MaxLen == nil {
		return
	}
	lenVar := e.nextVar("_rlen")
	e.src.Linef("const std::uint64_t %s = %s::UTF8Len(%s);", lenVar, cppRuntimeNS, valVar)
	if str.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", lenVar, formatCPPUint64Lit(*str.Len)),
			"string.len", fmt.Sprintf("value length must be %d characters", *str.Len), parent, forKey,
		)
	}
	if str.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s < %s", lenVar, formatCPPUint64Lit(*str.MinLen)),
			"string.min_len", fmt.Sprintf("value length must be at least %d characters", *str.MinLen), parent, forKey,
		)
	}
	if str.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s > %s", lenVar, formatCPPUint64Lit(*str.MaxLen)),
			"string.max_len", fmt.Sprintf("value length must be at most %d characters", *str.MaxLen), parent, forKey,
		)
	}
}

func (e *fileEmitter) emitStringByteLengthRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.LenBytes == nil && str.MinBytes == nil && str.MaxBytes == nil {
		return
	}
	blenVar := e.nextVar("_blen")
	e.src.Linef("const std::uint64_t %s = static_cast<std::uint64_t>(%s.size());", blenVar, valVar)
	if str.LenBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", blenVar, formatCPPUint64Lit(*str.LenBytes)),
			"string.len_bytes", fmt.Sprintf("value length must be %d bytes", *str.LenBytes), parent, forKey,
		)
	}
	if str.MinBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s < %s", blenVar, formatCPPUint64Lit(*str.MinBytes)),
			"string.min_bytes", fmt.Sprintf("value length must be at least %d bytes", *str.MinBytes), parent, forKey,
		)
	}
	if str.MaxBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s > %s", blenVar, formatCPPUint64Lit(*str.MaxBytes)),
			"string.max_bytes", fmt.Sprintf("value length must be at most %d bytes", *str.MaxBytes), parent, forKey,
		)
	}
}

func (e *fileEmitter) emitStringPatternAndMatchRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.PatternAssetID != "" {
		e.emitViolationIf(
			fmt.Sprintf("!%s().Match(%s)", e.reFn(str.PatternAssetID), valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.starts_with(%s)", valVar, cppStringViewLit(*str.Prefix)),
			"string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey,
		)
	}
	if str.Suffix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.ends_with(%s)", valVar, cppStringViewLit(*str.Suffix)),
			"string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey,
		)
	}
	if str.Contains != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.find(%s) == std::string_view::npos", valVar, cppStringViewLit(*str.Contains)),
			"string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey,
		)
	}
	if str.NotContains != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.find(%s) != std::string_view::npos", valVar, cppStringViewLit(*str.NotContains)),
			"string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *str.NotContains), parent, forKey,
		)
	}
	if len(str.In) > 0 {
		e.emitEqSetCheck(valVar, quoteCPPStringViews(str.In), false, "string.in", "value must be in list", parent, forKey)
	}
	if len(str.NotIn) > 0 {
		e.emitEqSetCheck(valVar, quoteCPPStringViews(str.NotIn), true, "string.not_in", "value must not be in list", parent, forKey)
	}
}

type cppFormatSpec struct {
	enabled bool
	rtFunc  string
	extra   string
	ruleID  string
	msg     string
	noEmpty bool
}

func stringFormatSpecs(str *valir.StringRules) []cppFormatSpec {
	return []cppFormatSpec{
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
}

func (e *fileEmitter) emitStringWellKnownRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	for _, spec := range stringFormatSpecs(str) {
		if !spec.enabled {
			continue
		}
		expr := fmt.Sprintf("%s::%s(%s%s)", cppRuntimeNS, spec.rtFunc, valVar, spec.extra)
		if spec.noEmpty {
			e.emitViolationIf("!"+expr, spec.ruleID, spec.msg, parent, forKey)
		} else {
			e.emitStringFormatCheck(valVar, expr, spec.ruleID, spec.ruleID, spec.msg, parent, forKey)
		}
	}
	e.emitStringWellKnownRegex(valVar, str, parent, forKey)
}

func (e *fileEmitter) emitStringWellKnownRegex(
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
		expr := fmt.Sprintf("%s::IsHTTPHeaderName(%s, %t)", cppRuntimeNS, valVar, strict)
		e.emitStringFormatCheck(valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("!%s::IsHTTPHeaderValue(%s, %t)", cppRuntimeNS, valVar, strict)
		e.emitRuleViolationIf(cond, "string.well_known_regex.header_value",
			"string.well_known_regex", "value must be a valid HTTP header value", parent, forKey)
	}
}

func (e *fileEmitter) emitBytesRules(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	e.emitBytesLengthAndPattern(valVar, br, parent, forKey)
	e.emitBytesSubstringAndSet(valVar, br, parent, forKey)
	e.emitBytesWellKnown(valVar, br, parent, forKey)
}

func (e *fileEmitter) emitBytesLengthAndPattern(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.HasConst {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, cppBytesViewLit(br.Const)),
			"bytes.const", "value does not equal required bytes", parent, forKey,
		)
	}
	if br.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("static_cast<std::uint64_t>(%s.size()) != %s", valVar, formatCPPUint64Lit(*br.Len)),
			"bytes.len", fmt.Sprintf("value length must be %d bytes", *br.Len), parent, forKey,
		)
	}
	if br.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("static_cast<std::uint64_t>(%s.size()) < %s", valVar, formatCPPUint64Lit(*br.MinLen)),
			"bytes.min_len", fmt.Sprintf("value length must be at least %d bytes", *br.MinLen), parent, forKey,
		)
	}
	if br.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("static_cast<std::uint64_t>(%s.size()) > %s", valVar, formatCPPUint64Lit(*br.MaxLen)),
			"bytes.max_len", fmt.Sprintf("value length must be at most %d bytes", *br.MaxLen), parent, forKey,
		)
	}
	if br.PatternAssetID != "" {
		e.src.Linef("if (!%s::IsValidUTF8(%s)) {", cppRuntimeNS, valVar)
		e.src.Indent()
		e.src.Linef("st.SetRuntimeError(%s);", cppStringViewLit("value must be valid UTF-8 to apply regexp"))
		e.src.Line("return;")
		e.src.Dedent()
		e.src.Line("}")
		e.emitViolationIf(
			fmt.Sprintf("!%s().Match(%s)", e.reFn(br.PatternAssetID), valVar),
			"bytes.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
}

func (e *fileEmitter) emitBytesSubstringAndSet(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.HasPrefix {
		e.emitViolationIf(
			fmt.Sprintf("!%s.starts_with(%s)", valVar, cppBytesViewLit(br.Prefix)),
			"bytes.prefix", "value does not have required prefix", parent, forKey,
		)
	}
	if br.HasSuffix {
		e.emitViolationIf(
			fmt.Sprintf("!%s.ends_with(%s)", valVar, cppBytesViewLit(br.Suffix)),
			"bytes.suffix", "value does not have required suffix", parent, forKey,
		)
	}
	if br.HasContains {
		e.emitViolationIf(
			fmt.Sprintf("!%s::BytesContains(%s, %s)", cppRuntimeNS, valVar, cppBytesViewLit(br.Contains)),
			"bytes.contains", "value does not contain required bytes", parent, forKey,
		)
	}
	if len(br.In) > 0 {
		e.emitEqSetCheck(valVar, quoteCPPBytesViews(br.In), false, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	if len(br.NotIn) > 0 {
		e.emitEqSetCheck(valVar, quoteCPPBytesViews(br.NotIn), true, "bytes.not_in", "value must not be in forbidden list", parent, forKey)
	}
}

func (e *fileEmitter) emitBytesWellKnown(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.IP {
		e.emitViolationIf(fmt.Sprintf("!%s::IsIPBytes(%s)", cppRuntimeNS, valVar),
			"bytes.ip", "value must be a valid IP address", parent, forKey)
	}
	if br.IPv4 {
		e.emitViolationIf(fmt.Sprintf("!%s::IsIPv4Bytes(%s)", cppRuntimeNS, valVar),
			"bytes.ipv4", "value must be a valid IPv4 address", parent, forKey)
	}
	if br.IPv6 {
		e.emitViolationIf(fmt.Sprintf("!%s::IsIPv6Bytes(%s)", cppRuntimeNS, valVar),
			"bytes.ipv6", "value must be a valid IPv6 address", parent, forKey)
	}
	if br.UUID {
		e.emitBytesUUIDCheck(valVar, parent, forKey)
	}
}

func (e *fileEmitter) emitBytesUUIDCheck(valVar string, parent *valir.FieldRules, forKey bool) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
	msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
	rp := e.rulePathPrefix + "bytes.uuid"
	e.src.Linef("if (%s.empty()) {", valVar)
	e.src.Indent()
	e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		cppStringViewLit("bytes.uuid_empty"), cppStringViewLit(rp),
		cppStringViewLit(code), cppStringViewLit(msg), forKey, parent.Shadow)
	e.src.Dedent()
	e.src.Linef("} else if (!%s::IsUUIDBytes(%s)) {", cppRuntimeNS, valVar)
	e.src.Indent()
	e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		cppStringViewLit("bytes.uuid"), cppStringViewLit(rp),
		cppStringViewLit(code), cppStringViewLit(msg), forKey, parent.Shadow)
	e.src.Dedent()
	e.src.Line("}")
}

func (e *fileEmitter) emitEnumRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	er *valir.EnumRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if er.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, formatCPPInt32Lit(*er.Const)),
			"enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey,
		)
	}
	if er.DefinedOnly && fd != nil && fd.Enum() != nil {
		nums := definedEnumNumberLits(fd.Enum())
		e.emitSwitchSetCheck(valVar, nums, false, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		e.emitSwitchSetCheck(valVar, formatCPPNumericLits(er.In), false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		e.emitSwitchSetCheck(valVar, formatCPPNumericLits(er.NotIn), true, "enum.not_in", "value must not be in list", parent, forKey)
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
		out[idx] = formatCPPInt32Lit(num)
	}

	return out
}

func (e *fileEmitter) emitAnyRules(
	valVar string,
	ar *valir.AnyRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	tuVar := e.nextVar("_tu")
	e.src.Linef("const std::string_view %s(%s.type_url());", tuVar, valVar)
	if len(ar.In) > 0 {
		e.emitEqSetCheck(tuVar, quoteCPPStringViews(ar.In), false, "any.in", "type URL must be in allowed list", parent, forKey)
	}
	if len(ar.NotIn) > 0 {
		e.emitEqSetCheck(tuVar, quoteCPPStringViews(ar.NotIn), true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
	}
}

func (e *fileEmitter) emitDurationRules(
	valVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	dVar := e.nextVar("_dur")
	e.src.Linef("const %s %s = %s::DurationToNanoTime(%s);", cppTypeNanoTime, dVar, cppRuntimeNS, valVar)
	if dr.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", dVar, durationNanoTimeExpr(*dr.Const)),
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
		e.emitEqSetCheck(dVar, formatDurationNanoTimeLits(dr.In), false, "duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		e.emitEqSetCheck(dVar, formatDurationNanoTimeLits(dr.NotIn), true, "duration.not_in", "duration must not be in list", parent, forKey)
	}
}

func (e *fileEmitter) emitDurationRange(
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
	lowExpr := fmt.Sprintf("%s %s %s", dVar, lowOp, durationNanoTimeExpr(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", dVar, highOp, durationNanoTimeExpr(highVal))
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr),
			"duration."+suf, rpLeaf, "duration out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey)
}

func (e *fileEmitter) emitDurationSingleBounds(
	dVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if dr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", dVar, durationNanoTimeExpr(*dr.Lt)),
			"duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", dVar, durationNanoTimeExpr(*dr.Lte)),
			"duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", dVar, durationNanoTimeExpr(*dr.Gt)),
			"duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", dVar, durationNanoTimeExpr(*dr.Gte)),
			"duration.gte", "duration must be greater than or equal to bound", parent, forKey)
	}
}

func (e *fileEmitter) emitTimestampRules(
	valVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	tVar := e.nextVar("_ts")
	e.src.Linef("const %s %s = %s::TimestampToNanoTime(%s);", cppTypeNanoTime, tVar, cppRuntimeNS, valVar)
	if tr.Const != nil {
		e.emitViolationIf(fmt.Sprintf("%s != %s", tVar, timeNanoTimeExpr(*tr.Const)),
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

func (e *fileEmitter) emitTimestampNowRules(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if !tr.LtNow && !tr.GtNow && tr.Within == nil {
		return
	}
	nowVar := e.nextVar("_now")
	e.src.Linef("const %s %s = st.Now();", cppTypeNanoTime, nowVar)
	if tr.LtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, nowVar),
			"timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, nowVar),
			"timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		wVar := e.nextVar("_within")
		e.src.Linef("const %s %s = %s;", cppTypeNanoTime, wVar, durationNanoTimeExpr(*tr.Within))
		cond := fmt.Sprintf("((%s - %s) > %s || (%s - %s) > %s)", tVar, nowVar, wVar, nowVar, tVar, wVar)
		e.emitViolationIf(cond, "timestamp.within", "timestamp must be within duration of now", parent, forKey)
	}
}

func (e *fileEmitter) emitTimestampRange(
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
	lowExpr := fmt.Sprintf("%s %s %s", tVar, lowOp, timeNanoTimeExpr(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", tVar, highOp, timeNanoTimeExpr(highVal))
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

func (e *fileEmitter) emitTimestampSingleBounds(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if tr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, timeNanoTimeExpr(*tr.Lt)),
			"timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", tVar, timeNanoTimeExpr(*tr.Lte)),
			"timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, timeNanoTimeExpr(*tr.Gt)),
			"timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", tVar, timeNanoTimeExpr(*tr.Gte)),
			"timestamp.gte", "timestamp must be at or after bound", parent, forKey)
	}
}

func (e *fileEmitter) emitFieldMaskRules(
	valVar string,
	fmr *valir.FieldMaskRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	pVar := e.nextVar("_fmp")
	e.src.Linef("const auto& %s = %s.paths();", pVar, valVar)
	if fmr.HasConst {
		arrVar := e.nextVar("_fm_const")
		e.src.Linef("static constexpr std::array<std::string_view, %d> %s = {%s};",
			len(fmr.Const), arrVar, cppStringViewCSV(fmr.Const))
		cond := fmt.Sprintf("!%s::FieldMaskEqual(%s, %s)", cppRuntimeNS, pVar, arrVar)
		e.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		arrVar := e.nextVar("_fm_in")
		e.src.Linef("static constexpr std::array<std::string_view, %d> %s = {%s};",
			len(fmr.In), arrVar, cppStringViewCSV(fmr.In))
		itemVar := e.nextVar("_p")
		e.src.Linef("for (const auto& %s : %s) {", itemVar, pVar)
		e.src.Indent()
		cond := fmt.Sprintf("!%s::FieldMaskMatchesAny(%s, %s)", cppRuntimeNS, itemVar, arrVar)
		e.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
		e.src.Dedent()
		e.src.Line("}")
	}
	if len(fmr.NotIn) > 0 {
		arrVar := e.nextVar("_fm_nin")
		e.src.Linef("static constexpr std::array<std::string_view, %d> %s = {%s};",
			len(fmr.NotIn), arrVar, cppStringViewCSV(fmr.NotIn))
		itemVar := e.nextVar("_p")
		e.src.Linef("for (const auto& %s : %s) {", itemVar, pVar)
		e.src.Indent()
		cond := fmt.Sprintf("%s::FieldMaskMatchesAny(%s, %s)", cppRuntimeNS, itemVar, arrVar)
		e.emitViolationIf(cond, "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
		e.src.Dedent()
		e.src.Line("}")
	}
}

func (e *fileEmitter) emitRepeatedValidation(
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
	e.src.Linef("for (int %s = 0; %s < %s.size(); ++%s) {", idxVar, idxVar, valVar, idxVar)
	e.src.Indent()
	e.src.Linef("st.SetTopIndex(static_cast<std::uint64_t>(%s));", idxVar)
	elemAccess := fmt.Sprintf("%s[%s]", valVar, idxVar)
	e.emitRepeatedItemRules(elemAccess, fld, fd, itemsRules)
	if hasRepeatedMsg {
		e.emitSubMessageCall(elemAccess, fd.Message())
	}
	e.src.Line("if (st.Stop()) { break; }")
	e.src.Dedent()
	e.src.Line("}")
	e.src.Line("st.ClearTopSubscript();")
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
			fmt.Sprintf("static_cast<std::uint64_t>(%s.size()) < %s", valVar, formatCPPUint64Lit(*rr.MinItems)),
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("static_cast<std::uint64_t>(%s.size()) > %s", valVar, formatCPPUint64Lit(*rr.MaxItems)),
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if !rr.Unique || isMsgOrGroup(fld.Kind) {
		return
	}
	uniqueFn := cppUniqueHelper(fld.Kind)
	e.emitViolationIf(
		fmt.Sprintf("!%s::%s(%s)", cppRuntimeNS, uniqueFn, valVar),
		"repeated.unique", "repeated value must contain unique items", parent, false,
	)
}

func cppUniqueHelper(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.FloatKind:
		return "UniqueFloat32"
	case protoreflect.DoubleKind:
		return "UniqueFloat64"
	default:
		return "UniqueComparable"
	}
}

func (e *fileEmitter) emitRepeatedItemRules(
	elemAccess string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	itemsRules *valir.FieldRules,
) {
	if itemsRules == nil {
		return
	}
	e.withRulePrefix("repeated.items.", func() {
		itemVar, effKind := e.bindValueExpr(elemAccess, fld)
		if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(effKind) {
			e.src.Linef("if (%s) {", cppNonZeroExpr(itemVar, effKind))
			e.src.Indent()
			e.emitValueRules(itemVar, fd, itemsRules, false)
			e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
			e.src.Dedent()
			e.src.Line("}")

			return
		}
		e.emitValueRules(itemVar, fd, itemsRules, false)
		e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
	})
}

func (e *fileEmitter) emitMapValidation(
	valVar string,
	fld *valir.Field,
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
	valFD := fld.Descriptor.MapValue()
	hasKeyChecks := keyRules != nil && hasExecutableElemRule(keyRules, false) && keyRules.Ignore != valir.IgnoreAlways
	hasValChecks := !isElemIgnored(valRules) &&
		(hasExecutableElemRule(valRules, isMsgOrGroup(valFD.Kind())) || hasMapValMsg || noSparse)
	if !hasKeyChecks && !hasValChecks {
		return
	}

	e.emitMapEntryLoop(valVar, fld.Descriptor.MapKey(), valFD, keyRules, valRules, hasKeyChecks, hasValChecks, hasMapValMsg)
}

func (e *fileEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil {
		return
	}
	if mr.MinPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("static_cast<std::uint64_t>(%s.size()) < %s", valVar, formatCPPUint64Lit(*mr.MinPairs)),
			"map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), parent, false,
		)
	}
	if mr.MaxPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("static_cast<std::uint64_t>(%s.size()) > %s", valVar, formatCPPUint64Lit(*mr.MaxPairs)),
			"map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), parent, false,
		)
	}
}

func (e *fileEmitter) emitMapEntryLoop(
	valVar string,
	keyFD, valFD protoreflect.FieldDescriptor,
	keyRules, valRules *valir.FieldRules,
	hasKeyChecks, hasValChecks, hasMapValMsg bool,
) {
	kvVar := e.nextVar("_kv")
	e.src.Linef("for (const auto& %s : %s) {", kvVar, valVar)
	e.src.Indent()
	kVar := e.bindMapKey(kvVar+".first", keyFD.Kind())
	e.emitMapKeySubscript(kVar, keyFD.Kind())
	if hasKeyChecks {
		e.emitMapKeyChecks(kVar, keyFD, keyRules)
	}
	if hasValChecks {
		e.emitMapValueChecks(kvVar+".second", valFD, valRules, hasMapValMsg)
	}
	e.src.Line("if (st.Stop()) { break; }")
	e.src.Dedent()
	e.src.Line("}")
	e.src.Line("st.ClearTopSubscript();")
}

func (e *fileEmitter) bindMapKey(rawExpr string, keyKind protoreflect.Kind) string {
	kVar := e.nextVar("_mk")
	if keyKind == protoreflect.StringKind {
		e.src.Linef("const std::string_view %s(%s);", kVar, rawExpr)
	} else {
		e.src.Linef("const auto %s = %s;", kVar, rawExpr)
	}

	return kVar
}

func (e *fileEmitter) emitMapKeySubscript(kVar string, keyKind protoreflect.Kind) {
	switch keyKind {
	case protoreflect.StringKind:
		e.src.Linef("st.SetTopStringKey(%s);", kVar)
	case protoreflect.BoolKind:
		e.src.Linef("st.SetTopBoolKey(%s);", kVar)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		e.src.Linef("st.SetTopUintKey(static_cast<std::uint64_t>(%s));", kVar)
	default:
		e.src.Linef("st.SetTopIntKey(static_cast<std::int64_t>(%s));", kVar)
	}
}

func (e *fileEmitter) emitMapKeyChecks(kVar string, keyFD protoreflect.FieldDescriptor, keyRules *valir.FieldRules) {
	e.withRulePrefix("map.keys.", func() {
		if keyRules.Ignore == valir.IgnoreIfZeroValue {
			e.src.Linef("if (%s) {", cppNonZeroExpr(kVar, keyFD.Kind()))
			e.src.Indent()
			e.emitValueRules(kVar, keyFD, keyRules, true)
			e.emitFieldCELRules(kVar, keyFD, keyRules, true)
			e.src.Dedent()
			e.src.Line("}")

			return
		}
		e.emitValueRules(kVar, keyFD, keyRules, true)
		e.emitFieldCELRules(kVar, keyFD, keyRules, true)
	})
}

func (e *fileEmitter) emitMapValueChecks(
	rawValExpr string,
	valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
	hasMapValMsg bool,
) {
	if valRules != nil {
		e.withRulePrefix("map.values.", func() {
			e.emitMapValueRuleBody(rawValExpr, valFD, valRules)
		})
	}
	if hasMapValMsg && valFD.Message() != nil {
		e.emitSubMessageCall(rawValExpr, valFD.Message())
	}
}

func (e *fileEmitter) emitMapValueRuleBody(
	rawValExpr string,
	valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
) {
	synth := buildSyntheticField(valFD, valRules)
	vVar, effKind := e.bindValueExpr(rawValExpr, synth)
	if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(effKind) {
		e.src.Linef("if (%s) {", cppNonZeroExpr(vVar, effKind))
		e.src.Indent()
		e.emitValueRules(vVar, valFD, valRules, false)
		e.emitFieldCELRules(vVar, valFD, valRules, false)
		e.src.Dedent()
		e.src.Line("}")

		return
	}
	e.emitValueRules(vVar, valFD, valRules, false)
	e.emitFieldCELRules(vVar, valFD, valRules, false)
}

func (e *fileEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.src.Linef("if (%s.empty()) {", valVar)
	e.src.Indent()
	e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		cppStringViewLit(ruleID+"_empty"), cppStringViewLit(rp),
		cppStringViewLit(code), cppStringViewLit(msg), forKey, rules.Shadow)
	e.src.Dedent()
	e.src.Linef("} else if (!(%s)) {", validExpr)
	e.src.Indent()
	e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		cppStringViewLit(ruleID), cppStringViewLit(rp),
		cppStringViewLit(code), cppStringViewLit(msg), forKey, rules.Shadow)
	e.src.Dedent()
	e.src.Line("}")
}

func (e *fileEmitter) emitViolationIf(
	cond, ruleID, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	e.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, rules, forKey)
}

func (e *fileEmitter) emitRuleViolationIf(
	cond, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.src.Linef("if (%s) {", cond)
	e.src.Indent()
	e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		cppStringViewLit(ruleID), cppStringViewLit(rp),
		cppStringViewLit(code), cppStringViewLit(msg), forKey, rules.Shadow)
	e.src.Dedent()
	e.src.Line("}")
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

func cppHasFieldExpr(recv string, fd protoreflect.FieldDescriptor) string {
	if fd.HasPresence() {
		return fmt.Sprintf("%s.%s()", recv, HasFieldMethod(fd))
	}
	fName := FieldName(fd)
	if fd.IsMap() || fd.IsList() {
		return fmt.Sprintf("!%s.%s().empty()", recv, fName)
	}

	return cppNonZeroExpr(fmt.Sprintf("%s.%s()", recv, fName), fd.Kind())
}

func cppNonZeroExpr(valExpr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return valExpr
	case protoreflect.StringKind, protoreflect.BytesKind:
		return "!" + valExpr + ".empty()"
	case protoreflect.FloatKind:
		return valExpr + " != 0.0f"
	case protoreflect.DoubleKind:
		return valExpr + " != 0.0"
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.EnumKind:
		return "static_cast<std::int32_t>(" + valExpr + ") != 0"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return valExpr + " != " + cppZeroI64
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return valExpr + " != UINT32_C(0)"
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return valExpr + " != " + cppZeroU64
	default:
		return cppTrueLit
	}
}

func formatCPPNumericLit[T valir.NumericType](val T) string {
	switch typed := any(val).(type) {
	case float32:
		return formatCPPFloat32Lit(typed)
	case float64:
		return formatCPPFloat64Lit(typed)
	case int32:
		return formatCPPInt32Lit(typed)
	case int64:
		return formatCPPInt64Lit(typed)
	case uint32:
		return fmt.Sprintf("UINT32_C(%s)", strconv.FormatUint(uint64(typed), decimalBase))
	case uint64:
		return formatCPPUint64Lit(typed)
	default:
		return fmt.Sprint(val)
	}
}

func formatCPPInt32Lit(val int32) string {
	if val == math.MinInt32 {
		return "std::numeric_limits<std::int32_t>::min()"
	}

	return fmt.Sprintf("INT32_C(%s)", strconv.FormatInt(int64(val), decimalBase))
}

func formatCPPInt64Lit(val int64) string {
	if val == math.MinInt64 {
		return "std::numeric_limits<std::int64_t>::min()"
	}

	return fmt.Sprintf("INT64_C(%s)", strconv.FormatInt(val, decimalBase))
}

func formatCPPUint64Lit(val uint64) string {
	return fmt.Sprintf("UINT64_C(%s)", strconv.FormatUint(val, decimalBase))
}

func formatCPPFloat32Lit(val float32) string {
	f64 := float64(val)
	if math.IsNaN(f64) {
		return "std::numeric_limits<float>::quiet_NaN()"
	}
	if math.IsInf(f64, 1) {
		return "std::numeric_limits<float>::infinity()"
	}
	if math.IsInf(f64, -1) {
		return "-std::numeric_limits<float>::infinity()"
	}
	txt := strconv.FormatFloat(f64, 'g', -1, float32BitSize)
	if !strings.ContainsAny(txt, ".eE") {
		txt += ".0"
	}

	return txt + "f"
}

func formatCPPFloat64Lit(val float64) string {
	if math.IsNaN(val) {
		return "std::numeric_limits<double>::quiet_NaN()"
	}
	if math.IsInf(val, 1) {
		return "std::numeric_limits<double>::infinity()"
	}
	if math.IsInf(val, -1) {
		return "-std::numeric_limits<double>::infinity()"
	}
	txt := strconv.FormatFloat(val, 'g', -1, float64BitSize)
	if !strings.ContainsAny(txt, ".eE") {
		txt += ".0"
	}

	return txt
}

func formatCPPNumericLits[T valir.NumericType](vals []T) []string {
	out := make([]string, len(vals))
	for idx, val := range vals {
		out[idx] = formatCPPNumericLit(val)
	}

	return out
}

func durationNanoTimeExpr(dur time.Duration) string {
	return fmt.Sprintf("%s::FromNanos(%s)", cppTypeNanoTime, formatCPPInt64Lit(int64(dur)))
}

func formatDurationNanoTimeLits(durs []time.Duration) []string {
	out := make([]string, len(durs))
	for idx, dur := range durs {
		out[idx] = durationNanoTimeExpr(dur)
	}

	return out
}

func timeNanoTimeExpr(ts time.Time) string {
	return fmt.Sprintf("%s::Normalize(%s, %s)",
		cppTypeNanoTime, formatCPPInt64Lit(ts.Unix()), formatCPPInt64Lit(int64(ts.Nanosecond())))
}

func quoteCPPStringViews(items []string) []string {
	out := make([]string, len(items))
	for idx, item := range items {
		out[idx] = cppStringViewLit(item)
	}

	return out
}

func quoteCPPBytesViews(items [][]byte) []string {
	out := make([]string, len(items))
	for idx, item := range items {
		out[idx] = cppBytesViewLit(item)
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
	return cppStringViewCSV(fields)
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

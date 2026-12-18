package python

import (
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func (e *pyFileEmitter) emitCELCheck(
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
	cr *valir.CELRule,
	forKey bool,
) {
	code := cr.Code
	if code == "" {
		code, _ = valir.ResolveCode(e.irFile.CodePrefix, "", nil, cr.ID)
	}
	rp := cr.RulePathSpec
	if rp != "" {
		rp = e.rulePathPrefix + rp
	}
	exprStr := e.emitExpr(cr.Compiled, thisVar, thisMsg, thisFD)

	e.withBlock("try:", func() {
		if cr.Compiled.Type().Kind == valir.ExprKindString {
			msgVar := e.nextVar("_cel_msg")
			e.lineMaybeLong(fmt.Sprintf("%s = %s", msgVar, exprStr))
			addCall := fmt.Sprintf("st.add_violation(%s, %s, %s, %s, %s, %s)",
				pyStringLit(cr.ID), pyStringLit(rp), pyStringLit(code), msgVar, pyBoolLit(forKey), pyBoolLit(cr.Shadow))
			e.withBlock(fmt.Sprintf(`if %s != "" and %s:`, msgVar, addCall), func() {
				e.w.Line("return")
			})

			return
		}
		msg := cr.Message
		if msg == "" {
			msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
		}
		okVar := e.nextVar("_cel_ok")
		e.lineMaybeLong(fmt.Sprintf("%s = %s", okVar, exprStr))
		addCall := formatAddViolationCall(cr.ID, rp, code, msg, forKey, cr.Shadow)
		e.withBlock(fmt.Sprintf("if not %s and %s:", okVar, addCall), func() {
			e.w.Line("return")
		})
	})
	e.withBlock("except _ev_rt.ValidationRuntimeError as _cel_err:", func() {
		e.w.Line("st.set_runtime_error(_cel_err.message)")
		e.w.Line("return")
	})
}

func (e *pyFileEmitter) emitExpr(
	expr valir.Expr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if out, ok := e.emitLeafOrAccessExpr(expr, thisVar, thisMsg, thisFD); ok {
		return out
	}

	return e.emitCompoundExpr(expr, thisVar, thisMsg, thisFD)
}

func (e *pyFileEmitter) emitLeafOrAccessExpr(
	expr valir.Expr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	switch node := expr.(type) {
	case *valir.LiteralExpr:
		return emitPyLiteralExpr(node), true
	case *valir.IdentExpr:
		return emitPyIdentExpr(node, thisVar), true
	case *valir.SelectExpr:
		return e.emitPySelectExpr(node, thisVar, thisMsg, thisFD), true
	case *valir.IndexExpr:
		return e.emitPyIndexExpr(node, thisVar, thisMsg, thisFD), true
	case *valir.UnaryExpr:
		return e.emitPyUnaryExpr(node, thisVar, thisMsg, thisFD), true
	default:
		return "", false
	}
}

func (e *pyFileEmitter) emitCompoundExpr(
	expr valir.Expr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	switch node := expr.(type) {
	case *valir.BinaryExpr:
		return e.emitPyBinaryExpr(node, thisVar, thisMsg, thisFD)
	case *valir.TernaryExpr:
		return e.emitPyTernaryExpr(node, thisVar, thisMsg, thisFD)
	case *valir.ListExpr:
		return e.emitPyListExpr(node, thisVar, thisMsg, thisFD)
	case *valir.MapExpr:
		return e.emitPyMapExpr(node, thisVar, thisMsg, thisFD)
	case *valir.CallExpr:
		return e.emitPyCallExpr(node, thisVar, thisMsg, thisFD)
	case *valir.ComprehensionExpr:
		return e.emitPyComprehensionExpr(node, thisVar, thisMsg, thisFD)
	default:
		return pyFalseLiteral
	}
}

func emitPyLiteralExpr(node *valir.LiteralExpr) string {
	if out, ok := emitPyScalarLiteral(node); ok {
		return out
	}

	return emitPyTemporalOrBytesLiteral(node)
}

func emitPyScalarLiteral(node *valir.LiteralExpr) (string, bool) {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		return pyBoolLit(node.BoolVal), true
	case valir.ExprKindInt64:
		return strconv.FormatInt(node.IntVal, decimalBase), true
	case valir.ExprKindUint64:
		return strconv.FormatUint(node.UintVal, decimalBase), true
	case valir.ExprKindFloat64:
		return pyFloatLit(node.FloatVal), true
	case valir.ExprKindString:
		return pyStringLit(node.StringVal), true
	default:
		return "", false
	}
}

func emitPyTemporalOrBytesLiteral(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBytes:
		return pyBytesLit(node.BytesVal)
	case valir.ExprKindDuration:
		return pyDurationNanosLit(node.DurationVal)
	case valir.ExprKindTimestamp:
		return pyTimestampNanosLit(node.TimestampVal)
	case valir.ExprKindNull:
		return pyNoneLiteral
	default:
		return pyNoneLiteral
	}
}

func emitPyIdentExpr(node *valir.IdentExpr, thisVar string) string {
	switch node.Name {
	case "this":
		return coerceToPyCELType(thisVar, node.ValType)
	case "now":
		return "st.now_ns()"
	default:
		return coerceToPyCELType("_cel_"+node.Name, node.ValType)
	}
}

func coerceToPyCELType(val string, exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("_ev_rt.ts_to_ns(%s)", val)
	case valir.ExprKindDuration:
		return fmt.Sprintf("_ev_rt.dur_to_ns(%s)", val)
	default:
		return val
	}
}

type selectFieldMeta struct {
	found          bool
	isCollection   bool
	hasPresence    bool
	oneofName      string
	kind           protoreflect.Kind
	singularMsgFQN string
}

func (e *pyFileEmitter) emitPySelectExpr(
	node *valir.SelectExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	meta := e.lookupSelectFieldMeta(node.Operand.Type().MessageName, node.FieldName)
	if node.TestOnly {
		return formatSelectPresence(opCode, node.FieldName, meta)
	}

	rawRead := pyFieldAccess(opCode, node.FieldName)
	if meta.singularMsgFQN != "" {
		return emitWellKnownPySelectRead(rawRead, meta.singularMsgFQN)
	}

	return rawRead
}

func formatSelectPresence(opCode, fieldName string, meta selectFieldMeta) string {
	if !meta.found {
		return fmt.Sprintf("(%s is not None and %s.HasField(%s))", opCode, opCode, pyStringLit(fieldName))
	}
	var expr string
	switch {
	case meta.isCollection:
		expr = "len(" + pyFieldAccess(opCode, fieldName) + ") > 0"
	case meta.oneofName != "":
		expr = fmt.Sprintf("%s.WhichOneof(%s) == %s", opCode, pyStringLit(meta.oneofName), pyStringLit(fieldName))
	case meta.hasPresence:
		expr = fmt.Sprintf("%s.HasField(%s)", opCode, pyStringLit(fieldName))
	default:
		expr = pyNonZeroExpr(pyFieldAccess(opCode, fieldName), meta.kind)
	}

	return fmt.Sprintf("(%s is not None and %s)", opCode, expr)
}

func emitWellKnownPySelectRead(rawRead, fullName string) string {
	switch fullName {
	case "google.protobuf.Timestamp":
		return fmt.Sprintf("_ev_rt.ts_to_ns(%s)", rawRead)
	case "google.protobuf.Duration":
		return fmt.Sprintf("_ev_rt.dur_to_ns(%s)", rawRead)
	default:
		if _, isWrap := isWrapperMessage(fullName); isWrap {
			return rawRead + ".value"
		}

		return rawRead
	}
}

func (e *pyFileEmitter) emitPyIndexExpr(
	node *valir.IndexExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	idxCode := e.emitExpr(node.Index, thisVar, thisMsg, thisFD)
	read := fmt.Sprintf("_ev_rt.cel_index(%s, %s)", opCode, idxCode)

	return coerceToPyCELType(read, node.ValType)
}

func (e *pyFileEmitter) emitPyUnaryExpr(
	node *valir.UnaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if node.Op == valir.UnaryNot {
		if bin, ok := node.Operand.(*valir.BinaryExpr); ok && (bin.Op == valir.BinaryEq || bin.Op == valir.BinaryNeq) {
			left := e.emitExpr(bin.Left, thisVar, thisMsg, thisFD)
			right := e.emitExpr(bin.Right, thisVar, thisMsg, thisFD)
			invOp := "!="
			if bin.Op == valir.BinaryNeq {
				invOp = "=="
			}

			return fmt.Sprintf("(%s %s %s)", left, invOp, right)
		}
		opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(not %s)", opCode)
	}
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)

	return fmt.Sprintf("(-%s)", opCode)
}

func (e *pyFileEmitter) emitPyTernaryExpr(
	node *valir.TernaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	cond := e.emitExpr(node.Cond, thisVar, thisMsg, thisFD)
	tb := e.emitExpr(node.TrueBranch, thisVar, thisMsg, thisFD)
	fb := e.emitExpr(node.FalseBranch, thisVar, thisMsg, thisFD)

	return fmt.Sprintf("(%s if %s else %s)", tb, cond, fb)
}

func (e *pyFileEmitter) emitPyListExpr(
	node *valir.ListExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		parts[idx] = e.emitExpr(el, thisVar, thisMsg, thisFD)
	}

	return "[" + strings.Join(parts, ", ") + "]"
}

func (e *pyFileEmitter) emitPyMapExpr(
	node *valir.MapExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		keyExpr := e.emitExpr(ent.Key, thisVar, thisMsg, thisFD)
		valExpr := e.emitExpr(ent.Value, thisVar, thisMsg, thisFD)
		parts[idx] = fmt.Sprintf("%s: %s", keyExpr, valExpr)
	}

	return "{" + strings.Join(parts, ", ") + "}"
}

func (e *pyFileEmitter) emitPyBinaryExpr(
	node *valir.BinaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	left := e.emitExpr(node.Left, thisVar, thisMsg, thisFD)
	right := e.emitExpr(node.Right, thisVar, thisMsg, thisFD)
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind

	if out, ok := emitPySpecialBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out
	}

	opMap := map[valir.BinaryOp]string{
		valir.BinaryAnd: "and",
		valir.BinaryOr:  "or",
		valir.BinaryEq:  "==",
		valir.BinaryNeq: "!=",
		valir.BinaryLt:  "<",
		valir.BinaryLte: "<=",
		valir.BinaryGt:  ">",
		valir.BinaryGte: ">=",
		valir.BinaryAdd: "+",
		valir.BinarySub: "-",
		valir.BinaryMul: "*",
		valir.BinaryIn:  "in",
	}

	return fmt.Sprintf("(%s %s %s)", left, opMap[node.Op], right)
}

func emitPySpecialBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	switch op {
	case valir.BinaryAdd:
		if lk == valir.ExprKindList || rk == valir.ExprKindList {
			return fmt.Sprintf("(list(%s) + list(%s))", left, right), true
		}
	case valir.BinaryDiv:
		if lk == valir.ExprKindFloat64 || rk == valir.ExprKindFloat64 {
			return fmt.Sprintf("_ev_rt.cel_float_div(%s, %s)", left, right), true
		}

		return fmt.Sprintf("_ev_rt.cel_div(%s, %s)", left, right), true
	case valir.BinaryMod:
		return fmt.Sprintf("_ev_rt.cel_mod(%s, %s)", left, right), true
	default:
		return "", false
	}

	return "", false
}

func (e *pyFileEmitter) emitPyCallExpr(
	node *valir.CallExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	var target string
	var targetKind valir.ExprKind
	if node.Target != nil {
		target = e.emitExpr(node.Target, thisVar, thisMsg, thisFD)
		targetKind = node.Target.Type().Kind
	}
	args := make([]string, len(node.Args))
	for idx, arg := range node.Args {
		args[idx] = e.emitExpr(arg, thisVar, thisMsg, thisFD)
	}

	if out, ok := e.emitPyStringCall(node, target, args); ok {
		return out
	}
	if out, ok := emitPyValidatorCall(node, target, args); ok {
		return out
	}
	if out, ok := emitPyCastCall(node, args); ok {
		return out
	}
	if out, ok := emitPyTimeCall(node.Function, target, targetKind); ok {
		return out
	}

	return pyFalseLiteral
}

func (e *pyFileEmitter) emitPyStringCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	if out, ok := emitPySimpleStringMethod(node.Function, target, args); ok {
		return out, true
	}

	return e.emitPySpecialStringCall(node, target, args)
}

func (e *pyFileEmitter) emitPySpecialStringCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	switch node.Function {
	case "size":
		return fmt.Sprintf("len(%s)", firstNonEmptyArg(target, args)), true
	case "matches":
		return fmt.Sprintf("(%s.search(%s) is not None)", e.reVar(node.RegexAssetID), firstNonEmptyArg(target, args)), true
	case "split":
		return formatOptionalTwoArgCall("_ev_rt.cel_split", target, args), true
	case "replace":
		return formatPyReplaceCall(target, args), true
	case "format":
		return formatPyCELFormatCall(target, args), true
	default:
		return "", false
	}
}

func firstNonEmptyArg(target string, args []string) string {
	if target != "" {
		return target
	}
	if len(args) > 0 {
		return args[0]
	}

	return ""
}

func formatPyReplaceCall(target string, args []string) string {
	if len(args) == celTernaryArgs {
		return fmt.Sprintf("_ev_rt.cel_replace(%s, %s, %s, %s)", target, args[0], args[1], args[2])
	}

	return fmt.Sprintf("_ev_rt.cel_replace(%s, %s, %s)", target, args[0], args[1])
}

func formatPyCELFormatCall(target string, args []string) string {
	if len(args) == 1 {
		return fmt.Sprintf("_ev_rt.cel_format(%s, %s)", target, args[0])
	}

	return fmt.Sprintf("_ev_rt.cel_format(%s, ())", target)
}

func emitPySimpleStringMethod(fn, target string, args []string) (string, bool) {
	if out, ok := emitPyBasicStringMethod(fn, target, args); ok {
		return out, true
	}

	return emitPyExtendedStringMethod(fn, target, args)
}

func emitPyBasicStringMethod(fn, target string, args []string) (string, bool) {
	switch fn {
	case "contains":
		return fmt.Sprintf("(%s in %s)", args[0], target), true
	case "startsWith":
		return fmt.Sprintf("%s.startswith(%s)", target, args[0]), true
	case "endsWith":
		return fmt.Sprintf("%s.endswith(%s)", target, args[0]), true
	case "lowerAscii":
		return fmt.Sprintf("_ev_rt.cel_lower_ascii(%s)", target), true
	case "upperAscii":
		return fmt.Sprintf("_ev_rt.cel_upper_ascii(%s)", target), true
	case "trim":
		return fmt.Sprintf("_ev_rt.cel_trim(%s)", target), true
	default:
		return "", false
	}
}

func emitPyExtendedStringMethod(fn, target string, args []string) (string, bool) {
	switch fn {
	case "indexOf":
		return formatOptionalTwoArgCall("_ev_rt.cel_index_of", target, args), true
	case "lastIndexOf":
		return formatOptionalTwoArgCall("_ev_rt.cel_last_index_of", target, args), true
	case "substring":
		return formatOptionalTwoArgCall("_ev_rt.cel_substring", target, args), true
	case "charAt":
		return fmt.Sprintf("_ev_rt.cel_char_at(%s, %s)", target, args[0]), true
	case "reverse":
		return fmt.Sprintf("_ev_rt.cel_reverse(%s)", target), true
	case "join":
		if len(args) == 1 {
			return fmt.Sprintf("_ev_rt.cel_join(%s, %s)", target, args[0]), true
		}

		return fmt.Sprintf("_ev_rt.cel_join(%s)", target), true
	default:
		return "", false
	}
}

func formatOptionalTwoArgCall(helper, target string, args []string) string {
	if len(args) == celBinaryArgs {
		return fmt.Sprintf("%s(%s, %s, %s)", helper, target, args[0], args[1])
	}

	return fmt.Sprintf("%s(%s, %s)", helper, target, args[0])
}

func emitPyValidatorCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	unaryMap := map[string]string{
		"isEmail":    "_ev_rt.is_email",
		"isHostname": "_ev_rt.is_hostname",
		"isUri":      "_ev_rt.is_uri",
		"isUriRef":   "_ev_rt.is_uri_ref",
		"isNan":      "_ev_rt.is_nan",
		"unique":     "_ev_rt.unique_items",
	}
	if helper, ok := unaryMap[node.Function]; ok {
		return fmt.Sprintf("%s(%s)", helper, target), true
	}

	switch node.Function {
	case "isIp":
		if len(args) == 1 {
			return fmt.Sprintf("_ev_rt.is_ip_version(%s, %s)", target, args[0]), true
		}

		return fmt.Sprintf("_ev_rt.is_ip(%s)", target), true
	case "isIpPrefix":
		return emitPyIsIPPrefixCall(node, target, args), true
	case "isHostAndPort":
		return fmt.Sprintf("_ev_rt.is_host_and_port(%s, %s)", target, args[0]), true
	case "isInf":
		sign := "0"
		if len(args) == 1 {
			sign = args[0]
		}

		return fmt.Sprintf("_ev_rt.is_inf(%s, %s)", target, sign), true
	default:
		return "", false
	}
}

func emitPyIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := "0", pyFalseLiteral
	switch len(args) {
	case 1:
		if node.Args[0].Type().Kind == valir.ExprKindBool {
			strict = args[0]
		} else {
			ver = args[0]
		}
	case celBinaryArgs:
		ver, strict = args[0], args[1]
	}

	return fmt.Sprintf("_ev_rt.is_ip_prefix_check(%s, %s, %s)", target, ver, strict)
}

func emitPyCastCall(node *valir.CallExpr, args []string) (string, bool) {
	if len(args) != 1 {
		return "", false
	}
	switch node.Function {
	case "int":
		if node.Args[0].Type().Kind == valir.ExprKindTimestamp {
			return fmt.Sprintf("_ev_rt.cel_ts_unix(%s)", args[0]), true
		}

		return fmt.Sprintf("_ev_rt.cel_int(%s)", args[0]), true
	case "uint":
		return fmt.Sprintf("_ev_rt.cel_uint(%s)", args[0]), true
	case "double":
		return fmt.Sprintf("float(%s)", args[0]), true
	case "string":
		return fmt.Sprintf("_ev_rt.cel_string(%s)", args[0]), true
	case "bytes":
		return fmt.Sprintf("_ev_rt.cel_bytes(%s)", args[0]), true
	case "bool":
		return fmt.Sprintf("_ev_rt.cel_bool(%s)", args[0]), true
	default:
		return "", false
	}
}

func emitPyTimeCall(fn, target string, targetKind valir.ExprKind) (string, bool) {
	if targetKind == valir.ExprKindDuration {
		durMap := map[string]string{
			"getHours":        "_ev_rt.cel_dur_hours",
			"getMinutes":      "_ev_rt.cel_dur_minutes",
			"getSeconds":      "_ev_rt.cel_dur_seconds",
			"getMilliseconds": "_ev_rt.cel_dur_milliseconds",
		}
		if helper, ok := durMap[fn]; ok {
			return fmt.Sprintf("%s(%s)", helper, target), true
		}

		return "", false
	}
	tsMap := map[string]string{
		"getFullYear":     "_ev_rt.cel_ts_year",
		"getMonth":        "_ev_rt.cel_ts_month",
		"getDate":         "_ev_rt.cel_ts_date",
		"getDayOfWeek":    "_ev_rt.cel_ts_day_of_week",
		"getHours":        "_ev_rt.cel_ts_hours",
		"getMinutes":      "_ev_rt.cel_ts_minutes",
		"getSeconds":      "_ev_rt.cel_ts_seconds",
		"getMilliseconds": "_ev_rt.cel_ts_milliseconds",
	}
	if helper, ok := tsMap[fn]; ok {
		return fmt.Sprintf("%s(%s)", helper, target), true
	}

	return "", false
}

func (e *pyFileEmitter) emitPyComprehensionExpr(
	node *valir.ComprehensionExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	iterCode := e.emitExpr(node.IterRange, thisVar, thisMsg, thisFD)
	loopVar := "_cel_" + node.IterVar

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("all(%s for %s in %s)", pred, loopVar, iterCode)
	case valir.ComprehensionExists:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("any(%s for %s in %s)", pred, loopVar, iterCode)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(sum(1 for %s in %s if %s) == 1)", loopVar, iterCode, pred)
	case valir.ComprehensionFilter:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("[%s for %s in %s if %s]", loopVar, loopVar, iterCode, pred)
	case valir.ComprehensionMap:
		tr := e.emitExpr(node.Transform, thisVar, thisMsg, thisFD)
		if node.Predicate != nil {
			pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

			return fmt.Sprintf("[%s for %s in %s if %s]", tr, loopVar, iterCode, pred)
		}

		return fmt.Sprintf("[%s for %s in %s]", tr, loopVar, iterCode)
	default:
		return pyFalseLiteral
	}
}

func (e *pyFileEmitter) lookupSelectFieldMeta(msgFullName, fieldName string) selectFieldMeta {
	md := e.msgDescByFull[msgFullName]
	if md == nil {
		return selectFieldMeta{}
	}
	fd := md.Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil {
		return selectFieldMeta{}
	}
	meta := selectFieldMeta{
		found:        true,
		isCollection: fd.IsMap() || fd.Cardinality() == protoreflect.Repeated,
		hasPresence:  fd.HasPresence(),
		kind:         fd.Kind(),
	}
	if fd.ContainingOneof() != nil && !fd.ContainingOneof().IsSynthetic() {
		meta.oneofName = string(fd.ContainingOneof().Name())
	}
	if fd.Kind() == protoreflect.MessageKind && !meta.isCollection && fd.Message() != nil {
		meta.singularMsgFQN = string(fd.Message().FullName())
	}

	return meta
}

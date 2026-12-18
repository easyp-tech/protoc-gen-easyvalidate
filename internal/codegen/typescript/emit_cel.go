package typescript

import (
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	celBinaryArgs  = 2
	celTernaryArgs = 3
)

func (e *fileEmitter) emitCELCheck(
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
	e.wr.Line("try {")
	e.wr.Indent()
	if cr.Compiled.Type().Kind == valir.ExprKindString {
		msgVar := e.nextVar("_celMsg")
		e.wr.Linef("const %s = %s;", msgVar, exprStr)
		e.wr.Linef(`if (%s !== "") {`, msgVar)
		e.wr.Indent()
		e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			tsQuote(cr.ID), tsQuote(rp), tsQuote(code), msgVar, forKey, cr.Shadow)
		e.wr.Dedent()
		e.wr.Line("}")
	} else {
		msg := cr.Message
		if msg == "" {
			msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
		}
		e.wr.Linef("if (!(%s)) {", exprStr)
		e.wr.Indent()
		e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			tsQuote(cr.ID), tsQuote(rp), tsQuote(code), tsQuote(msg), forKey, cr.Shadow)
		e.wr.Dedent()
		e.wr.Line("}")
	}
	e.wr.Dedent()
	errVar := e.nextVar("_celErr")
	e.wr.Linef("} catch (%s) {", errVar)
	e.wr.Indent()
	e.wr.Linef("if (%s instanceof %s.ValidationRuntimeError) { st.setRuntimeError(%s.detail); return; }",
		errVar, tsRuntimeAlias, errVar)
	e.wr.Linef("st.setRuntimeError(String(%s));", errVar)
	e.wr.Line("return;")
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitExpr(
	expr valir.Expr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	switch node := expr.(type) {
	case *valir.LiteralExpr:
		return e.emitLiteralExpr(node)
	case *valir.IdentExpr:
		return e.emitIdentExpr(node, thisVar)
	case *valir.SelectExpr:
		return e.emitSelectExpr(node, thisVar, thisMsg, thisFD)
	case *valir.IndexExpr:
		return e.emitIndexExpr(node, thisVar, thisMsg, thisFD)
	case *valir.UnaryExpr:
		return e.emitUnaryExpr(node, thisVar, thisMsg, thisFD)
	case *valir.BinaryExpr:
		return e.emitBinaryExpr(node, thisVar, thisMsg, thisFD)
	default:
		return e.emitCompositeExpr(expr, thisVar, thisMsg, thisFD)
	}
}

func (e *fileEmitter) emitCompositeExpr(
	expr valir.Expr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	switch node := expr.(type) {
	case *valir.TernaryExpr:
		return e.emitTernaryExpr(node, thisVar, thisMsg, thisFD)
	case *valir.ListExpr:
		return e.emitListExpr(node, thisVar, thisMsg, thisFD)
	case *valir.MapExpr:
		return e.emitMapExpr(node, thisVar, thisMsg, thisFD)
	case *valir.CallExpr:
		return e.emitCallExpr(node, thisVar, thisMsg, thisFD)
	case *valir.ComprehensionExpr:
		return e.emitComprehensionExpr(node, thisVar, thisMsg, thisFD)
	default:
		return tsFalseLiteral
	}
}

func (e *fileEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		return strconv.FormatBool(node.BoolVal)
	case valir.ExprKindInt64:
		return strconv.FormatInt(node.IntVal, decimalBase) + "n"
	case valir.ExprKindUint64:
		return strconv.FormatUint(node.UintVal, decimalBase) + "n"
	case valir.ExprKindFloat64:
		return formatTSFloat64Lit(node.FloatVal)
	case valir.ExprKindString:
		return tsQuote(node.StringVal)
	default:
		return e.emitSpecialLiteralExpr(node)
	}
}

func (e *fileEmitter) emitSpecialLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBytes:
		return e.internBytes(node.BytesVal)
	case valir.ExprKindDuration:
		return strconv.FormatInt(int64(node.DurationVal), decimalBase) + "n"
	case valir.ExprKindTimestamp:
		return timeNanosBigIntLit(node.TimestampVal)
	default:
		return tsUndefinedLit
	}
}

func (e *fileEmitter) emitIdentExpr(node *valir.IdentExpr, thisVar string) string {
	switch node.Name {
	case "this":
		return e.coerceToCELTSType(thisVar, node.ValType)
	case "now":
		return "st.nowNanos()"
	default:
		return e.coerceToCELTSType("_cel_"+node.Name, node.ValType)
	}
}

func (e *fileEmitter) emitSelectExpr(
	node *valir.SelectExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	var fd protoreflect.FieldDescriptor
	if md := e.idx.msgDescByFullName[node.Operand.Type().MessageName]; md != nil {
		fd = md.Fields().ByName(protoreflect.Name(node.FieldName))
	}
	if fd == nil {
		prop := safeObjectProperty(protoCamelCase(node.FieldName))
		if node.TestOnly {
			return fmt.Sprintf("(%s !== undefined && (%s as Record<string, unknown>)[%s] !== undefined)",
				opCode, opCode, tsQuote(prop))
		}

		return fmt.Sprintf("(%s as Record<string, unknown> | undefined)?.[%s]", opCode, tsQuote(prop))
	}
	if node.TestOnly {
		return fmt.Sprintf("((%s) !== undefined && (%s))", opCode, e.sdk.HasField(opCode, fd))
	}

	return e.emitSafeSelectRead(opCode, fd)
}

func (e *fileEmitter) emitSafeSelectRead(opCode string, fd protoreflect.FieldDescriptor) string {
	if isRealOneofMember(fd) {
		return e.emitOneofSelectRead(opCode, fd)
	}
	prop := e.sdk.FieldPropName(fd)
	optRead := fmt.Sprintf("(%s)?.%s", opCode, prop)
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		if converted, ok := e.emitWellKnownSelectRead(optRead, fd, false); ok {
			return converted
		}

		return optRead
	}
	if fd.IsMap() {
		return fmt.Sprintf("(%s ?? {})", optRead)
	}
	if fd.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("(%s ?? [])", optRead)
	}
	coalesced := fmt.Sprintf("(%s ?? %s)", optRead, tsZeroLiteral(fd.Kind()))

	return coerceProtoScalarToCEL(coalesced, fd.Kind())
}

func (e *fileEmitter) emitOneofSelectRead(opCode string, fd protoreflect.FieldDescriptor) string {
	oneofProp := e.sdk.OneofPropName(fd.ContainingOneof())
	fieldProp := e.sdk.FieldPropName(fd)
	oneofCond := fmt.Sprintf("(%s)?.%s.case === %s", opCode, oneofProp, tsQuote(fieldProp))
	memberVal := fmt.Sprintf("(%s)!.%s.value", opCode, oneofProp)

	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		if converted, ok := e.emitWellKnownSelectRead(memberVal, fd, true); ok {
			return fmt.Sprintf("(%s ? %s : %s)", oneofCond, converted, wktZeroCELValue(string(fd.Message().FullName())))
		}

		return fmt.Sprintf("(%s ? %s : undefined)", oneofCond, memberVal)
	}

	return fmt.Sprintf("(%s ? %s : %s)",
		oneofCond, coerceProtoScalarToCEL(memberVal, fd.Kind()), celZeroForKind(fd.Kind()))
}

func (e *fileEmitter) emitWellKnownSelectRead(
	rawRead string,
	fd protoreflect.FieldDescriptor,
	inOneof bool,
) (string, bool) {
	msgName := string(fd.Message().FullName())
	switch msgName {
	case wktTimestamp, wktDuration:
		return e.sdk.WKTExpr(msgName, rawRead), true
	default:
		if !isWrapperMsgName(msgName) {
			return "", false
		}
		inner := rawRead
		if inOneof || e.sdk.UnwrapWrapper("v", fd, false) != "v" {
			inner = fmt.Sprintf("(%s)?.value", rawRead)
		}

		return coerceWrapperSelectToCEL(inner, msgName), true
	}
}

func coerceWrapperSelectToCEL(expr, msgName string) string {
	switch msgName {
	case wktBoolValue:
		return fmt.Sprintf("(%s ?? false)", expr)
	case wktStringValue:
		return fmt.Sprintf(`(%s ?? "")`, expr)
	case wktBytesValue:
		return fmt.Sprintf("(%s ?? new Uint8Array(0))", expr)
	case wktInt32Value, wktUInt32Value:
		return fmt.Sprintf("BigInt(%s ?? 0)", expr)
	case wktInt64Value, wktUInt64Value:
		return fmt.Sprintf("(%s ?? 0n)", expr)
	case wktFloatValue, wktDoubleValue:
		return fmt.Sprintf("(%s ?? 0)", expr)
	default:
		return expr
	}
}

func wktZeroCELValue(msgName string) string {
	switch msgName {
	case wktTimestamp, wktDuration,
		wktInt32Value, wktInt64Value,
		wktUInt32Value, wktUInt64Value:
		return "0n"
	case wktBoolValue:
		return tsFalseLiteral
	case wktStringValue:
		return `""`
	case wktBytesValue:
		return "new Uint8Array(0)"
	case wktFloatValue, wktDoubleValue:
		return "0"
	default:
		return tsUndefinedLit
	}
}

func (e *fileEmitter) emitIndexExpr(
	node *valir.IndexExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	idxCode := e.emitExpr(node.Index, thisVar, thisMsg, thisFD)
	if node.Operand.Type().Kind == valir.ExprKindMap {
		rawAccess := fmt.Sprintf("(%s as Record<string, %s>)[String(%s)]",
			opCode, e.irTypeToRawMapValTS(node.ValType), idxCode)

		return e.coerceToCELTSType(rawAccess, node.ValType)
	}

	return e.coerceToCELTSType(fmt.Sprintf("(%s)[Number(%s)]", opCode, idxCode), node.ValType)
}

func (e *fileEmitter) emitUnaryExpr(
	node *valir.UnaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	if node.Op == valir.UnaryNot {
		return fmt.Sprintf("!(%s)", opCode)
	}

	return fmt.Sprintf("-(%s)", opCode)
}

func (e *fileEmitter) emitTernaryExpr(
	node *valir.TernaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	cond := e.emitExpr(node.Cond, thisVar, thisMsg, thisFD)
	tb := e.emitExpr(node.TrueBranch, thisVar, thisMsg, thisFD)
	fb := e.emitExpr(node.FalseBranch, thisVar, thisMsg, thisFD)

	return fmt.Sprintf("((%s) ? (%s) : (%s))", cond, tb, fb)
}

func (e *fileEmitter) emitListExpr(
	node *valir.ListExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		parts[idx] = e.emitExpr(el, thisVar, thisMsg, thisFD)
	}

	return fmt.Sprintf("[%s]", strings.Join(parts, ", "))
}

func (e *fileEmitter) emitMapExpr(
	node *valir.MapExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		keyExpr := e.emitExpr(ent.Key, thisVar, thisMsg, thisFD)
		valExpr := e.emitExpr(ent.Value, thisVar, thisMsg, thisFD)
		parts[idx] = fmt.Sprintf("[String(%s)]: %s", keyExpr, valExpr)
	}

	return fmt.Sprintf("({ %s })", strings.Join(parts, ", "))
}

func (e *fileEmitter) emitBinaryExpr(
	node *valir.BinaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	left := e.emitExpr(node.Left, thisVar, thisMsg, thisFD)
	right := e.emitExpr(node.Right, thisVar, thisMsg, thisFD)
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind

	if out, ok := emitSpecialBinaryExpr(node, lk, rk, left, right); ok {
		return out
	}

	opMap := map[valir.BinaryOp]string{
		valir.BinaryAnd: "&&",
		valir.BinaryOr:  "||",
		valir.BinaryEq:  "===",
		valir.BinaryNeq: "!==",
		valir.BinaryLt:  "<",
		valir.BinaryLte: "<=",
		valir.BinaryGt:  ">",
		valir.BinaryGte: ">=",
		valir.BinaryAdd: "+",
		valir.BinarySub: "-",
		valir.BinaryMul: "*",
		valir.BinaryDiv: "/",
		valir.BinaryMod: "%",
	}

	return fmt.Sprintf("((%s) %s (%s))", left, opMap[node.Op], right)
}

func emitSpecialBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
) (string, bool) {
	if node.Op == valir.BinaryIn {
		return emitInBinaryExpr(lk, rk, left, right)
	}
	if lk == valir.ExprKindBytes && rk == valir.ExprKindBytes {
		return emitBytesBinaryExpr(node.Op, left, right)
	}
	if node.Op == valir.BinaryAdd && lk == valir.ExprKindList && rk == valir.ExprKindList {
		return fmt.Sprintf("[...(%s), ...(%s)]", left, right), true
	}

	return emitNullEqBinaryExpr(node.Op, lk, rk, left, right)
}

func emitNullEqBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	if lk != valir.ExprKindNull && rk != valir.ExprKindNull {
		return "", false
	}
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("((%s) == (%s))", left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("((%s) != (%s))", left, right), true
	default:
		return "", false
	}
}

func emitBytesBinaryExpr(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.bytesEqual(%s, %s)", tsRuntimeAlias, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.bytesEqual(%s, %s)", tsRuntimeAlias, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("new Uint8Array([...(%s), ...(%s)])", left, right), true
	default:
		return "", false
	}
}

func emitInBinaryExpr(lk, rk valir.ExprKind, left, right string) (string, bool) {
	if rk == valir.ExprKindMap {
		return fmt.Sprintf("Object.prototype.hasOwnProperty.call(%s, String(%s))", right, left), true
	}
	if rk == valir.ExprKindList {
		if lk == valir.ExprKindBytes {
			return fmt.Sprintf("(%s).some((_el) => %s.bytesEqual(_el, %s))", right, tsRuntimeAlias, left), true
		}
		if lk == valir.ExprKindInt64 || lk == valir.ExprKindUint64 {
			return fmt.Sprintf("(%s).some((_el) => BigInt(_el) === (%s))", right, left), true
		}

		return fmt.Sprintf("(%s).includes(%s)", right, left), true
	}

	return "", false
}

func (e *fileEmitter) emitCallExpr(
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

	if out, ok := e.emitStringCall(node, target, targetKind, args, thisVar, thisMsg, thisFD); ok {
		return out
	}
	if out, ok := e.emitValidatorCall(node, target, args); ok {
		return out
	}
	if out, ok := e.emitCastOrTimeCall(node, target, targetKind, args); ok {
		return out
	}

	return tsFalseLiteral
}

func (e *fileEmitter) emitStringCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if out, ok := emitSimpleStringMethodCall(node.Function, target, args); ok {
		return out, true
	}
	switch node.Function {
	case "size":
		return emitSizeCall(node, target, targetKind, args), true
	case "matches":
		return e.emitMatchesCall(node, target, args), true
	case "split":
		return emitVarArgHelperCall("celSplit", target, args, celBinaryArgs), true
	case "replace":
		return emitVarArgHelperCall("celReplace", target, args, celTernaryArgs), true
	case "format":
		return e.emitCELFormatCall(node, target, thisVar, thisMsg, thisFD), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitMatchesCall(node *valir.CallExpr, target string, args []string) string {
	subj := target
	if subj == "" && len(args) >= 1 {
		subj = args[0]
	}

	return fmt.Sprintf("%s.test(%s)", e.reVar(node.RegexAssetID), subj)
}

func emitVarArgHelperCall(helper, target string, args []string, maxArgs int) string {
	used := args
	if len(used) > maxArgs {
		used = used[:maxArgs]
	}

	return fmt.Sprintf("%s.%s(%s, %s)", tsRuntimeAlias, helper, target, strings.Join(used, ", "))
}

func emitSizeCall(node *valir.CallExpr, target string, targetKind valir.ExprKind, args []string) string {
	val, vk := target, targetKind
	if val == "" && len(args) == 1 {
		val, vk = args[0], node.Args[0].Type().Kind
	}
	switch vk {
	case valir.ExprKindString:
		return fmt.Sprintf("BigInt(%s.utf8Len(%s))", tsRuntimeAlias, val)
	case valir.ExprKindMap:
		return fmt.Sprintf("BigInt(Object.keys(%s).length)", val)
	default:
		return fmt.Sprintf("BigInt((%s).length)", val)
	}
}

func emitSimpleStringMethodCall(fn, target string, args []string) (string, bool) {
	if out, ok := emitBasicStringMethod(fn, target, args); ok {
		return out, true
	}

	return emitExtendedStringMethod(fn, target, args)
}

func emitBasicStringMethod(fn, target string, args []string) (string, bool) {
	unaryHelper := map[string]string{
		"lowerAscii": "celLowerAscii",
		"upperAscii": "celUpperAscii",
		"reverse":    "celReverse",
	}
	if helper, ok := unaryHelper[fn]; ok {
		return fmt.Sprintf("%s.%s(%s)", tsRuntimeAlias, helper, target), true
	}
	switch fn {
	case "contains":
		return fmt.Sprintf("(%s).includes(%s)", target, args[0]), true
	case "startsWith":
		return fmt.Sprintf("(%s).startsWith(%s)", target, args[0]), true
	case "endsWith":
		return fmt.Sprintf("(%s).endsWith(%s)", target, args[0]), true
	case "trim":
		return fmt.Sprintf("(%s).trim()", target), true
	case "join":
		sep := `""`
		if len(args) == 1 {
			sep = args[0]
		}

		return fmt.Sprintf("(%s).join(%s)", target, sep), true
	default:
		return "", false
	}
}

func emitExtendedStringMethod(fn, target string, args []string) (string, bool) {
	switch fn {
	case "indexOf":
		if len(args) == celBinaryArgs {
			return fmt.Sprintf("%s.celIndexOf(%s, %s, %s)", tsRuntimeAlias, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s.celIndexOf(%s, %s)", tsRuntimeAlias, target, args[0]), true
	case "lastIndexOf":
		if len(args) == celBinaryArgs {
			return fmt.Sprintf("%s.celLastIndexOf(%s, %s, %s)", tsRuntimeAlias, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s.celLastIndexOf(%s, %s)", tsRuntimeAlias, target, args[0]), true
	case "substring":
		if len(args) == celBinaryArgs {
			return fmt.Sprintf("%s.celSubstring(%s, %s, %s)", tsRuntimeAlias, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s.celSubstring(%s, %s)", tsRuntimeAlias, target, args[0]), true
	case "charAt":
		return fmt.Sprintf("%s.celCharAt(%s, %s)", tsRuntimeAlias, target, args[0]), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitCELFormatCall(
	node *valir.CallExpr,
	target string,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if len(node.Args) == 1 {
		if le, ok := node.Args[0].(*valir.ListExpr); ok {
			fArgs := make([]string, 0, len(le.Elems)+1)
			fArgs = append(fArgs, target)
			for _, el := range le.Elems {
				fArgs = append(fArgs, e.emitExpr(el, thisVar, thisMsg, thisFD))
			}

			return fmt.Sprintf("%s.celFormat(%s)", tsRuntimeAlias, strings.Join(fArgs, ", "))
		}
	}

	return fmt.Sprintf("%s.celFormat(%s)", tsRuntimeAlias, target)
}

func (e *fileEmitter) emitValidatorCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	simpleMap := map[string]string{
		fnIsEmail:    fnIsEmail,
		fnIsHostname: fnIsHostname,
		fnIsURI:      fnIsURI,
		fnIsURIRef:   fnIsURIRef,
	}
	if rtFn, ok := simpleMap[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s)", tsRuntimeAlias, rtFn, target), true
	}

	return emitParamValidatorCall(node, target, args)
}

func emitParamValidatorCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	switch node.Function {
	case "isIp":
		return emitIsIPCall(target, args), true
	case "isIpPrefix":
		return emitIsIPPrefixCall(node, target, args), true
	case "isHostAndPort":
		return fmt.Sprintf("%s.isHostAndPort(%s, %s)", tsRuntimeAlias, target, args[0]), true
	case "isNan":
		return fmt.Sprintf("Number.isNaN(%s)", target), true
	case "isInf":
		return emitIsInfCall(target, args), true
	case "unique":
		return emitUniqueCall(node, target), true
	default:
		return "", false
	}
}

func emitIsIPCall(target string, args []string) string {
	if len(args) == 1 {
		return fmt.Sprintf("%s.isIpVersion(%s, %s)", tsRuntimeAlias, target, args[0])
	}

	return fmt.Sprintf("%s.isIp(%s)", tsRuntimeAlias, target)
}

func emitIsInfCall(target string, args []string) string {
	sign := "0"
	if len(args) == 1 {
		sign = args[0]
	}

	return fmt.Sprintf("%s.isInfFloat64(%s, %s)", tsRuntimeAlias, target, sign)
}

func emitUniqueCall(node *valir.CallExpr, target string) string {
	if node.Target != nil && node.Target.Type().ElemType != nil && node.Target.Type().ElemType.Kind == valir.ExprKindBytes {
		return fmt.Sprintf("%s.uniqueBytes(%s)", tsRuntimeAlias, target)
	}

	return fmt.Sprintf("%s.uniqueValues(%s)", tsRuntimeAlias, target)
}

func emitIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := "0", tsFalseLiteral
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

	return fmt.Sprintf("%s.isIpPrefixCheck(%s, %s, %s)", tsRuntimeAlias, target, ver, strict)
}

func (e *fileEmitter) emitCastOrTimeCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) (string, bool) {
	if out, ok := emitCastCall(node, args); ok {
		return out, true
	}

	return emitTimeAccessorCall(node.Function, target, targetKind)
}

func emitCastCall(node *valir.CallExpr, args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch node.Function {
	case "int":
		return emitIntCast(node, args[0]), true
	case "uint":
		return fmt.Sprintf("BigInt(%s)", args[0]), true
	case "double":
		return fmt.Sprintf("Number(%s)", args[0]), true
	case "string":
		return fmt.Sprintf("%s.celToString(%s)", tsRuntimeAlias, args[0]), true
	case "bytes":
		return fmt.Sprintf("%s.celToBytes(%s)", tsRuntimeAlias, args[0]), true
	case "bool":
		return fmt.Sprintf("Boolean(%s)", args[0]), true
	default:
		return "", false
	}
}

func emitIntCast(node *valir.CallExpr, arg string) string {
	if len(node.Args) != 1 {
		return fmt.Sprintf("BigInt(Math.trunc(Number(%s)))", arg)
	}
	switch node.Args[0].Type().Kind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s.tsUnixSeconds(%s)", tsRuntimeAlias, arg)
	case valir.ExprKindInt64, valir.ExprKindUint64, valir.ExprKindString:
		return fmt.Sprintf("BigInt(%s)", arg)
	default:
		return fmt.Sprintf("BigInt(Math.trunc(Number(%s)))", arg)
	}
}

func emitTimeAccessorCall(fn, target string, targetKind valir.ExprKind) (string, bool) {
	if targetKind == valir.ExprKindDuration {
		durFnByName := map[string]string{
			"getHours":        "durHours",
			"getMinutes":      "durMinutes",
			"getSeconds":      "durSeconds",
			"getMilliseconds": "durMilliseconds",
		}
		if rtFn, ok := durFnByName[fn]; ok {
			return fmt.Sprintf("%s.%s(%s)", tsRuntimeAlias, rtFn, target), true
		}

		return "", false
	}
	tsFnByName := map[string]string{
		"getFullYear":     "tsFullYear",
		"getMonth":        "tsMonth",
		"getDate":         "tsDate",
		"getDayOfWeek":    "tsDayOfWeek",
		"getHours":        "tsHours",
		"getMinutes":      "tsMinutes",
		"getSeconds":      "tsSeconds",
		"getMilliseconds": "tsMilliseconds",
	}
	if rtFn, ok := tsFnByName[fn]; ok {
		return fmt.Sprintf("%s.%s(%s)", tsRuntimeAlias, rtFn, target), true
	}

	return "", false
}

func (e *fileEmitter) emitComprehensionExpr(
	node *valir.ComprehensionExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	iterCode := e.emitExpr(node.IterRange, thisVar, thisMsg, thisFD)
	rawVar := e.nextVar("_raw")
	loopVar := "_cel_" + node.IterVar
	iterHeader, bindStmt := e.buildComprehensionIter(node.IterRange.Type(), iterCode, rawVar, loopVar)

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() => { %s { %s if (!(%s)) { return false; } } return true; })()",
			iterHeader, bindStmt, pred)
	case valir.ComprehensionExists:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() => { %s { %s if (%s) { return true; } } return false; })()",
			iterHeader, bindStmt, pred)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() => { let _c = 0; %s { %s if (%s) { _c++; } } return _c === 1; })()",
			iterHeader, bindStmt, pred)
	case valir.ComprehensionFilter, valir.ComprehensionMap:
		return e.emitListComprehension(node, loopVar, iterHeader, bindStmt, thisVar, thisMsg, thisFD)
	default:
		return tsFalseLiteral
	}
}

func (e *fileEmitter) buildComprehensionIter(
	rangeType valir.ExprType,
	iterCode, rawVar, loopVar string,
) (string, string) {
	if rangeType.Kind == valir.ExprKindMap {
		header := fmt.Sprintf("for (const %s of Object.keys(%s))", rawVar, iterCode)
		conv := rawVar
		if rangeType.KeyType != nil {
			conv = convertMapKeyForCEL(rawVar, rangeType.KeyType.Kind)
		}

		return header, fmt.Sprintf("const %s = %s;", loopVar, conv)
	}
	header := fmt.Sprintf("for (const %s of %s)", rawVar, iterCode)
	conv := rawVar
	if rangeType.ElemType != nil {
		conv = e.coerceToCELTSType(rawVar, *rangeType.ElemType)
	}

	return header, fmt.Sprintf("const %s = %s;", loopVar, conv)
}

func convertMapKeyForCEL(rawVar string, keyKind valir.ExprKind) string {
	switch keyKind {
	case valir.ExprKindInt64, valir.ExprKindUint64:
		return fmt.Sprintf("BigInt(%s)", rawVar)
	case valir.ExprKindBool:
		return rawVar + ` === "true"`
	default:
		return rawVar
	}
}

func (e *fileEmitter) emitListComprehension(
	node *valir.ComprehensionExpr,
	loopVar, iterHeader, bindStmt, thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	elemTS := "unknown"
	if node.ValType.ElemType != nil {
		elemTS = e.irTypeToTS(*node.ValType.ElemType)
	}
	if node.Kind == valir.ComprehensionFilter {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() => { const _out: %s[] = []; %s { %s if (%s) { _out.push(%s); } } return _out; })()",
			elemTS, iterHeader, bindStmt, pred, loopVar)
	}
	tr := e.emitExpr(node.Transform, thisVar, thisMsg, thisFD)
	if node.Predicate != nil {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() => { const _out: %s[] = []; %s { %s if (%s) { _out.push(%s); } } return _out; })()",
			elemTS, iterHeader, bindStmt, pred, tr)
	}

	return fmt.Sprintf("(() => { const _out: %s[] = []; %s { %s _out.push(%s); } return _out; })()",
		elemTS, iterHeader, bindStmt, tr)
}

func coerceProtoScalarToCEL(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.EnumKind:
		return fmt.Sprintf("BigInt(%s)", expr)
	default:
		return expr
	}
}

func celZeroForKind(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.EnumKind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "0n"
	default:
		return tsZeroLiteral(kind)
	}
}

func (e *fileEmitter) coerceToCELTSType(val string, exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindInt64, valir.ExprKindUint64:
		return fmt.Sprintf("BigInt(%s)", val)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("Number(%s)", val)
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("(typeof (%s) === \"bigint\" ? (%s) : %s.timestampToNanos(%s))",
			val, val, tsRuntimeAlias, val)
	case valir.ExprKindDuration:
		return fmt.Sprintf("(typeof (%s) === \"bigint\" ? (%s) : %s.durationToNanos(%s))",
			val, val, tsRuntimeAlias, val)
	default:
		return val
	}
}

func (e *fileEmitter) irTypeToTS(exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindBool:
		return "boolean"
	case valir.ExprKindInt64, valir.ExprKindUint64, valir.ExprKindDuration, valir.ExprKindTimestamp:
		return "bigint"
	case valir.ExprKindFloat64:
		return "number"
	case valir.ExprKindString:
		return "string"
	case valir.ExprKindBytes:
		return "Uint8Array"
	case valir.ExprKindList:
		if exprType.ElemType != nil {
			return e.irTypeToTS(*exprType.ElemType) + "[]"
		}

		return "unknown[]"
	case valir.ExprKindMap:
		return "Record<string, unknown>"
	default:
		return "unknown"
	}
}

// irTypeToRawMapValTS returns the runtime JS value type stored inside a protobuf-es
// map object (where 32-bit int/enum values are `number`, 64-bit ints are `bigint`,
// and message values are typed message shapes or `any`).
func (e *fileEmitter) irTypeToRawMapValTS(exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindInt64, valir.ExprKindUint64:
		return "number | bigint"
	case valir.ExprKindMessage:
		if md := e.idx.msgDescByFullName[exprType.MessageName]; md != nil && md.ParentFile().Path() == e.irFile.Path {
			shape := e.shapeName(md)
			e.usedLocalTypes[shape] = struct{}{}

			return shape
		}

		return "any"
	default:
		return e.irTypeToTS(exprType)
	}
}

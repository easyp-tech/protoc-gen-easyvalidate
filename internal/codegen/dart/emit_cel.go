package dart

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
	dartBigIntType = "BigInt"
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
		e.wr.Linef("final %s = %s;", msgVar, exprStr)
		e.wr.Linef("if (%s.isNotEmpty) {", msgVar)
		e.wr.Indent()
		e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			dartQuote(cr.ID), dartQuote(rp), dartQuote(code), msgVar, forKey, cr.Shadow)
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
			dartQuote(cr.ID), dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, cr.Shadow)
		e.wr.Dedent()
		e.wr.Line("}")
	}
	e.wr.Dedent()
	errVar := e.nextVar("_celErr")
	e.wr.Linef("} on %s.ValidationRuntimeError catch (%s) {", dartRuntimeAlias, errVar)
	e.wr.Indent()
	e.wr.Linef("st.setRuntimeError(%s.detail);", errVar)
	e.wr.Line("return;")
	e.wr.Dedent()
	e.wr.Linef("} catch (%s) {", errVar)
	e.wr.Indent()
	e.wr.Linef("st.setRuntimeError(%s.toString());", errVar)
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
		return dartFalseLiteral
	}
}

func (e *fileEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		return strconv.FormatBool(node.BoolVal)
	case valir.ExprKindInt64:
		return e.internBigInt(strconv.FormatInt(node.IntVal, decimalBase))
	case valir.ExprKindUint64:
		return e.internBigInt(strconv.FormatUint(node.UintVal, decimalBase))
	case valir.ExprKindFloat64:
		return formatDartFloat64Lit(node.FloatVal)
	case valir.ExprKindString:
		return dartQuote(node.StringVal)
	default:
		return e.emitSpecialLiteralExpr(node)
	}
}

func (e *fileEmitter) emitSpecialLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBytes:
		return e.internBytes(node.BytesVal)
	case valir.ExprKindDuration:
		return e.internBigInt(strconv.FormatInt(int64(node.DurationVal), decimalBase))
	case valir.ExprKindTimestamp:
		return e.timeNanosLit(node.TimestampVal)
	default:
		return dartNullLiteral
	}
}

func (e *fileEmitter) emitIdentExpr(node *valir.IdentExpr, thisVar string) string {
	switch node.Name {
	case celThisIdent:
		return e.coerceValueToCELDart(thisVar, node.ValType, true)
	case "now":
		return "st.nowNanos()"
	default:
		return "_cel_" + node.Name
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
		prop := avoidInitialUnderscore(lowerCaseFirstLetter(underscoresToCamelCase(node.FieldName)))
		if node.TestOnly {
			return fmt.Sprintf("((%s) != null)", opCode)
		}

		return fmt.Sprintf("(%s).%s", opCode, prop)
	}
	if node.TestOnly {
		return fmt.Sprintf("(%s)", e.fieldPresentExpr("("+opCode+")", fd))
	}

	return e.emitSafeSelectRead("("+opCode+")", fd)
}

func (e *fileEmitter) emitSafeSelectRead(opCode string, fd protoreflect.FieldDescriptor) string {
	names := e.fieldNames(fd)
	if fd.IsMap() || fd.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("%s.%s", opCode, names.FieldName)
	}
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		if converted, ok := e.emitWellKnownSelectRead(opCode, fd); ok {
			return converted
		}

		return fmt.Sprintf("%s.%s", opCode, names.FieldName)
	}
	rawRead := e.readSingularFieldExpr(opCode, fd)

	return coerceProtoScalarToCEL(rawRead, fd.Kind())
}

func (e *fileEmitter) emitWellKnownSelectRead(
	opCode string,
	fd protoreflect.FieldDescriptor,
) (string, bool) {
	names := e.fieldNames(fd)
	msgName := string(fd.Message().FullName())
	fieldExpr := fmt.Sprintf("%s.%s", opCode, names.FieldName)
	switch msgName {
	case wktTimestamp:
		return fmt.Sprintf("%s.timestampToNanos(%s.seconds, %s.nanos)", dartRuntimeAlias, fieldExpr, fieldExpr), true
	case wktDuration:
		return fmt.Sprintf("%s.durationToNanos(%s.seconds, %s.nanos)", dartRuntimeAlias, fieldExpr, fieldExpr), true
	default:
		if !isWrapperMsgName(msgName) {
			return "", false
		}

		return coerceWrapperSelectToCEL(fieldExpr+".value", msgName), true
	}
}

func coerceWrapperSelectToCEL(valueExpr, msgName string) string {
	switch msgName {
	case wktInt32Value, wktUInt32Value:
		return fmt.Sprintf("BigInt.from(%s)", valueExpr)
	case wktInt64Value:
		return fmt.Sprintf("%s.int64ToBigInt(%s)", dartRuntimeAlias, valueExpr)
	case wktUInt64Value:
		return fmt.Sprintf("%s.uint64ToBigInt(%s)", dartRuntimeAlias, valueExpr)
	default:
		return valueExpr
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
	fromProto := isProtoContainerExpr(node.Operand)
	if node.Operand.Type().Kind == valir.ExprKindMap {
		coercedKey := e.coerceMapKeyExpr(idxCode, node.Operand, thisFD)
		rawAccess := fmt.Sprintf("%s.celMapGet(%s, %s)", dartRuntimeAlias, opCode, coercedKey)

		return e.coerceValueToCELDart(rawAccess, node.ValType, fromProto)
	}
	rawAccess := fmt.Sprintf("%s.celListGet(%s, %s)", dartRuntimeAlias, opCode, idxCode)

	return e.coerceValueToCELDart(rawAccess, node.ValType, fromProto)
}

func (e *fileEmitter) coerceMapKeyExpr(
	idxCode string,
	mapExpr valir.Expr,
	thisFD protoreflect.FieldDescriptor,
) string {
	var fd protoreflect.FieldDescriptor
	switch node := mapExpr.(type) {
	case *valir.IdentExpr:
		if node.Name == celThisIdent {
			fd = thisFD
		}
	case *valir.SelectExpr:
		if md := e.idx.msgDescByFullName[node.Operand.Type().MessageName]; md != nil {
			fd = md.Fields().ByName(protoreflect.Name(node.FieldName))
		}
	}
	if fd == nil || !fd.IsMap() {
		return idxCode
	}
	switch fd.MapKey().Kind() {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return fmt.Sprintf("(%s).toInt()", idxCode)
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return fmt.Sprintf("%s.bigIntToInt64(%s)", dartRuntimeAlias, idxCode)
	default:
		return idxCode
	}
}

func isProtoContainerExpr(expr valir.Expr) bool {
	switch node := expr.(type) {
	case *valir.IdentExpr:
		return node.Name == celThisIdent
	case *valir.SelectExpr:
		return true
	default:
		return false
	}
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
	elemType := dartObjectType
	if node.ValType.ElemType != nil {
		elemType = e.irTypeToDart(*node.ValType.ElemType)
	}
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		parts[idx] = e.emitExpr(el, thisVar, thisMsg, thisFD)
	}

	return fmt.Sprintf("<%s>[%s]", elemType, strings.Join(parts, ", "))
}

func (e *fileEmitter) emitMapExpr(
	node *valir.MapExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	kt, vt := dartObjectType, dartObjectType
	if node.ValType.KeyType != nil {
		kt = e.irTypeToDart(*node.ValType.KeyType)
	}
	if node.ValType.ElemType != nil {
		vt = e.irTypeToDart(*node.ValType.ElemType)
	}
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		keyExpr := e.emitExpr(ent.Key, thisVar, thisMsg, thisFD)
		valExpr := e.emitExpr(ent.Value, thisVar, thisMsg, thisFD)
		parts[idx] = fmt.Sprintf("%s: %s", keyExpr, valExpr)
	}

	return fmt.Sprintf("<%s, %s>{%s}", kt, vt, strings.Join(parts, ", "))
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

	if out, ok := e.emitSpecialBinaryExpr(node, lk, rk, left, right, thisFD); ok {
		return out
	}

	opMap := map[valir.BinaryOp]string{
		valir.BinaryAnd: "&&",
		valir.BinaryOr:  "||",
		valir.BinaryEq:  "==",
		valir.BinaryNeq: "!=",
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

func (e *fileEmitter) emitSpecialBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if node.Op == valir.BinaryIn {
		return e.emitInBinaryExpr(node, lk, rk, left, right, thisFD)
	}
	if lk == valir.ExprKindBytes && rk == valir.ExprKindBytes {
		return emitBytesBinaryExpr(node.Op, left, right)
	}
	if node.Op == valir.BinaryAdd && lk == valir.ExprKindList && rk == valir.ExprKindList {
		return fmt.Sprintf("[...(%s), ...(%s)]", left, right), true
	}

	return emitIntDivModBinaryExpr(node.Op, lk, left, right)
}

func emitIntDivModBinaryExpr(op valir.BinaryOp, lk valir.ExprKind, left, right string) (string, bool) {
	if lk != valir.ExprKindInt64 && lk != valir.ExprKindUint64 {
		return "", false
	}
	switch op {
	case valir.BinaryDiv:
		return fmt.Sprintf("%s.celDivInt(%s, %s)", dartRuntimeAlias, left, right), true
	case valir.BinaryMod:
		return fmt.Sprintf("%s.celModInt(%s, %s)", dartRuntimeAlias, left, right), true
	default:
		return "", false
	}
}

func emitBytesBinaryExpr(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.bytesEqual(%s, %s)", dartRuntimeAlias, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.bytesEqual(%s, %s)", dartRuntimeAlias, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("%s.bytesConcat(%s, %s)", dartRuntimeAlias, left, right), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitInBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if rk == valir.ExprKindMap {
		coercedKey := e.coerceMapKeyExpr(left, node.Right, thisFD)

		return fmt.Sprintf("(%s).containsKey(%s)", right, coercedKey), true
	}
	if rk == valir.ExprKindList {
		switch lk {
		case valir.ExprKindBytes:
			return fmt.Sprintf("(%s).any((_el) => %s.bytesEqual(_el, %s))", right, dartRuntimeAlias, left), true
		case valir.ExprKindInt64, valir.ExprKindEnum:
			return fmt.Sprintf("(%s).any((_el) => %s.celSignedBigInt(_el) == (%s))", right, dartRuntimeAlias, left), true
		case valir.ExprKindUint64:
			return fmt.Sprintf("(%s).any((_el) => %s.celUnsignedBigInt(_el) == (%s))", right, dartRuntimeAlias, left), true
		default:
			return fmt.Sprintf("(%s).contains(%s)", right, left), true
		}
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

	return dartFalseLiteral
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

	return fmt.Sprintf("%s.hasMatch(%s)", e.reVar(node.RegexAssetID), subj)
}

func emitVarArgHelperCall(helper, target string, args []string, maxArgs int) string {
	used := args
	if len(used) > maxArgs {
		used = used[:maxArgs]
	}

	return fmt.Sprintf("%s.%s(%s, %s)", dartRuntimeAlias, helper, target, strings.Join(used, ", "))
}

func emitSizeCall(node *valir.CallExpr, target string, targetKind valir.ExprKind, args []string) string {
	val, vk := target, targetKind
	if val == "" && len(args) == 1 {
		val, vk = args[0], node.Args[0].Type().Kind
	}
	if vk == valir.ExprKindString {
		return fmt.Sprintf("BigInt.from(%s.utf8Len(%s))", dartRuntimeAlias, val)
	}

	return fmt.Sprintf("BigInt.from((%s).length)", val)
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
		return fmt.Sprintf("%s.%s(%s)", dartRuntimeAlias, helper, target), true
	}
	switch fn {
	case "contains":
		return fmt.Sprintf("(%s).contains(%s)", target, args[0]), true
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
			return fmt.Sprintf("%s.celIndexOf(%s, %s, %s)", dartRuntimeAlias, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s.celIndexOf(%s, %s)", dartRuntimeAlias, target, args[0]), true
	case "lastIndexOf":
		if len(args) == celBinaryArgs {
			return fmt.Sprintf("%s.celLastIndexOf(%s, %s, %s)", dartRuntimeAlias, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s.celLastIndexOf(%s, %s)", dartRuntimeAlias, target, args[0]), true
	case "substring":
		if len(args) == celBinaryArgs {
			return fmt.Sprintf("%s.celSubstring(%s, %s, %s)", dartRuntimeAlias, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s.celSubstring(%s, %s)", dartRuntimeAlias, target, args[0]), true
	case "charAt":
		return fmt.Sprintf("%s.celCharAt(%s, %s)", dartRuntimeAlias, target, args[0]), true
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
			fArgs := make([]string, len(le.Elems))
			for idx, el := range le.Elems {
				fArgs[idx] = e.emitExpr(el, thisVar, thisMsg, thisFD)
			}

			return fmt.Sprintf("%s.celFormat(%s, <Object?>[%s])", dartRuntimeAlias, target, strings.Join(fArgs, ", "))
		}
	}

	return fmt.Sprintf("%s.celFormat(%s, const <Object?>[])", dartRuntimeAlias, target)
}

func (e *fileEmitter) emitValidatorCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	simpleMap := map[string]string{
		fnIsEmail:    fnIsEmail,
		fnIsHostname: fnIsHostname,
		fnIsURI:      fnIsURI,
		fnIsURIRef:   fnIsURIRef,
	}
	if rtFn, ok := simpleMap[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s)", dartRuntimeAlias, rtFn, target), true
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
		return fmt.Sprintf("%s.isHostAndPort(%s, %s)", dartRuntimeAlias, target, args[0]), true
	case "isNan":
		return fmt.Sprintf("(%s).isNaN", target), true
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
		return fmt.Sprintf("%s.isIpVersion(%s, %s)", dartRuntimeAlias, target, args[0])
	}

	return fmt.Sprintf("%s.isIp(%s)", dartRuntimeAlias, target)
}

func emitIsInfCall(target string, args []string) string {
	sign := "0"
	if len(args) == 1 {
		sign = args[0]
	}

	return fmt.Sprintf("%s.isInfFloat64(%s, %s)", dartRuntimeAlias, target, sign)
}

func emitUniqueCall(node *valir.CallExpr, target string) string {
	if node.Target != nil && node.Target.Type().ElemType != nil && node.Target.Type().ElemType.Kind == valir.ExprKindBytes {
		return fmt.Sprintf("%s.uniqueBytes(%s)", dartRuntimeAlias, target)
	}

	return fmt.Sprintf("%s.uniqueValues(%s)", dartRuntimeAlias, target)
}

func emitIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := "0", dartFalseLiteral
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

	return fmt.Sprintf("%s.isIpPrefixCheck(%s, %s, %s)", dartRuntimeAlias, target, ver, strict)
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
	if node.Function == "int" {
		if len(node.Args) == 1 && node.Args[0].Type().Kind == valir.ExprKindTimestamp {
			return fmt.Sprintf("%s.tsUnixSeconds(%s)", dartRuntimeAlias, args[0]), true
		}

		return fmt.Sprintf("%s.celToInt(%s)", dartRuntimeAlias, args[0]), true
	}
	helperByCast := map[string]string{
		"uint":   "celToUint",
		"double": "celToDouble",
		"string": "celToString",
		"bytes":  "celToBytes",
		"bool":   "celToBool",
	}
	if helper, ok := helperByCast[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s)", dartRuntimeAlias, helper, args[0]), true
	}

	return "", false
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
			return fmt.Sprintf("%s.%s(%s)", dartRuntimeAlias, rtFn, target), true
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
		return fmt.Sprintf("%s.%s(%s)", dartRuntimeAlias, rtFn, target), true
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
	fromProto := isProtoContainerExpr(node.IterRange)
	iterHeader, bindStmt := e.buildComprehensionIter(node.IterRange.Type(), iterCode, rawVar, loopVar, fromProto)

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() { %s { %s if (!(%s)) { return false; } } return true; })()",
			iterHeader, bindStmt, pred)
	case valir.ComprehensionExists:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() { %s { %s if (%s) { return true; } } return false; })()",
			iterHeader, bindStmt, pred)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)
		cntVar := e.nextVar("_c")

		return fmt.Sprintf("(() { var %s = 0; %s { %s if (%s) { %s++; } } return %s == 1; })()",
			cntVar, iterHeader, bindStmt, pred, cntVar, cntVar)
	case valir.ComprehensionFilter, valir.ComprehensionMap:
		return e.emitListComprehension(node, loopVar, iterHeader, bindStmt, thisVar, thisMsg, thisFD)
	default:
		return dartFalseLiteral
	}
}

func (e *fileEmitter) buildComprehensionIter(
	rangeType valir.ExprType,
	iterCode, rawVar, loopVar string,
	fromProto bool,
) (string, string) {
	if rangeType.Kind == valir.ExprKindMap {
		header := fmt.Sprintf("for (final %s in (%s).keys)", rawVar, iterCode)
		conv := rawVar
		if rangeType.KeyType != nil {
			conv = e.coerceValueToCELDart(rawVar, *rangeType.KeyType, fromProto)
		}

		return header, fmt.Sprintf("final %s = %s;", loopVar, conv)
	}
	header := fmt.Sprintf("for (final %s in (%s))", rawVar, iterCode)
	conv := rawVar
	if rangeType.ElemType != nil {
		conv = e.coerceValueToCELDart(rawVar, *rangeType.ElemType, fromProto)
	}

	return header, fmt.Sprintf("final %s = %s;", loopVar, conv)
}

func (e *fileEmitter) emitListComprehension(
	node *valir.ComprehensionExpr,
	loopVar, iterHeader, bindStmt, thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	elemDart := dartObjectType
	if node.ValType.ElemType != nil {
		elemDart = e.irTypeToDart(*node.ValType.ElemType)
	}
	outVar := e.nextVar("_out")
	if node.Kind == valir.ComprehensionFilter {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() { final %s = <%s>[]; %s { %s if (%s) { %s.add(%s); } } return %s; })()",
			outVar, elemDart, iterHeader, bindStmt, pred, outVar, loopVar, outVar)
	}
	tr := e.emitExpr(node.Transform, thisVar, thisMsg, thisFD)
	if node.Predicate != nil {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("(() { final %s = <%s>[]; %s { %s if (%s) { %s.add(%s); } } return %s; })()",
			outVar, elemDart, iterHeader, bindStmt, pred, outVar, tr, outVar)
	}

	return fmt.Sprintf("(() { final %s = <%s>[]; %s { %s %s.add(%s); } return %s; })()",
		outVar, elemDart, iterHeader, bindStmt, outVar, tr, outVar)
}

func coerceProtoScalarToCEL(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.EnumKind:
		return fmt.Sprintf("BigInt.from(%s)", expr)
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return fmt.Sprintf("%s.int64ToBigInt(%s)", dartRuntimeAlias, expr)
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return fmt.Sprintf("%s.uint64ToBigInt(%s)", dartRuntimeAlias, expr)
	default:
		return expr
	}
}

func (e *fileEmitter) coerceValueToCELDart(val string, exprType valir.ExprType, fromProto bool) string {
	switch exprType.Kind {
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return fmt.Sprintf("%s.celSignedBigInt(%s)", dartRuntimeAlias, val)
	case valir.ExprKindUint64:
		return fmt.Sprintf("%s.celUnsignedBigInt(%s)", dartRuntimeAlias, val)
	case valir.ExprKindTimestamp:
		if fromProto {
			return fmt.Sprintf("%s.timestampToNanos((%s).seconds, (%s).nanos)", dartRuntimeAlias, val, val)
		}

		return val
	case valir.ExprKindDuration:
		if fromProto {
			return fmt.Sprintf("%s.durationToNanos((%s).seconds, (%s).nanos)", dartRuntimeAlias, val, val)
		}

		return val
	default:
		return val
	}
}

func (e *fileEmitter) irTypeToDart(exprType valir.ExprType) string {
	scalarTypes := map[valir.ExprKind]string{
		valir.ExprKindBool:      "bool",
		valir.ExprKindInt64:     dartBigIntType,
		valir.ExprKindUint64:    dartBigIntType,
		valir.ExprKindDuration:  dartBigIntType,
		valir.ExprKindTimestamp: dartBigIntType,
		valir.ExprKindEnum:      dartBigIntType,
		valir.ExprKindFloat64:   "double",
		valir.ExprKindString:    "String",
		valir.ExprKindBytes:     "List<int>",
	}
	if name, ok := scalarTypes[exprType.Kind]; ok {
		return name
	}
	switch exprType.Kind {
	case valir.ExprKindList:
		if exprType.ElemType != nil {
			return "List<" + e.irTypeToDart(*exprType.ElemType) + ">"
		}

		return "List<" + dartObjectType + ">"
	case valir.ExprKindMap:
		return "Map<" + dartObjectType + ", " + dartObjectType + ">"
	case valir.ExprKindMessage:
		if md := e.idx.msgDescByFullName[exprType.MessageName]; md != nil {
			return e.dartMessageType(md)
		}

		return dartObjectType
	default:
		return dartObjectType
	}
}

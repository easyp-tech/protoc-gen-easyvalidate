package rust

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

func (e *pkgEmitter) emitCELCheck(
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
	cr *valir.CELRule,
	forKey bool,
) {
	code := cr.Code
	if code == "" {
		code, _ = valir.ResolveCode(e.curFile.CodePrefix, "", nil, cr.ID)
	}
	rp := cr.RulePathSpec
	if rp != "" {
		rp = e.rulePathPrefix + rp
	}

	exprStr := e.emitExpr(cr.Compiled, thisVar, thisMsg, thisFD)
	if cr.Compiled.Type().Kind == valir.ExprKindString {
		e.emitStringCELCheck(exprStr, cr, rp, code, forKey)

		return
	}
	e.emitBoolCELCheck(exprStr, cr, rp, code, forKey)
}

func (e *pkgEmitter) emitStringCELCheck(
	exprStr string,
	cr *valir.CELRule,
	rp, code string,
	forKey bool,
) {
	e.wr.Linef("match (|| -> ::core::result::Result<::std::borrow::Cow<'_, str>, %s::ValidationRuntimeError> {", e.rtPath)
	e.wr.Indent()
	e.wr.Linef("::core::result::Result::Ok(%s)", exprStr)
	e.wr.Dedent()
	e.wr.Line("})() {")
	e.wr.Indent()
	e.wr.Line("::core::result::Result::Ok(_cel_msg) => {")
	e.wr.Indent()
	e.wr.Line("if !_cel_msg.is_empty() {")
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(%s, %s, %s, _cel_msg.into_owned(), %t, %t) { return; }",
		rustQuote(cr.ID), rustQuote(rp), rustQuote(code), forKey, cr.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("::core::result::Result::Err(_cel_err) => {")
	e.wr.Indent()
	e.wr.Line("st.set_runtime_error(_cel_err.message);")
	e.wr.Line("return;")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitBoolCELCheck(
	exprStr string,
	cr *valir.CELRule,
	rp, code string,
	forKey bool,
) {
	msg := cr.Message
	if msg == "" {
		msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
	}
	e.wr.Linef("match (|| -> ::core::result::Result<bool, %s::ValidationRuntimeError> {", e.rtPath)
	e.wr.Indent()
	e.wr.Linef("::core::result::Result::Ok(%s)", exprStr)
	e.wr.Dedent()
	e.wr.Line("})() {")
	e.wr.Indent()
	e.wr.Line("::core::result::Result::Ok(true) => {}")
	e.wr.Line("::core::result::Result::Ok(false) => {")
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(%s, %s, %s, %s, %t, %t) { return; }",
		rustQuote(cr.ID), rustQuote(rp), rustQuote(code), rustQuote(msg), forKey, cr.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("::core::result::Result::Err(_cel_err) => {")
	e.wr.Indent()
	e.wr.Line("st.set_runtime_error(_cel_err.message);")
	e.wr.Line("return;")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitExpr(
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

func (e *pkgEmitter) emitCompositeExpr(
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
		return rustFalseLit
	}
}

func (e *pkgEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		return strconv.FormatBool(node.BoolVal)
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return formatRustInt64Lit(node.IntVal)
	case valir.ExprKindUint64:
		return strconv.FormatUint(node.UintVal, decimalBase) + "_u64"
	case valir.ExprKindFloat64:
		return formatRustFloat64Lit(node.FloatVal)
	case valir.ExprKindString:
		return fmt.Sprintf("::std::borrow::Cow::Borrowed(%s)", rustQuote(node.StringVal))
	case valir.ExprKindBytes:
		return fmt.Sprintf("::std::borrow::Cow::Borrowed(%s.as_slice())", rustBytesLit(node.BytesVal))
	case valir.ExprKindDuration:
		return formatRustI128Lit(int64(node.DurationVal))
	case valir.ExprKindTimestamp:
		return timeNanosI128Expr(node.TimestampVal)
	default:
		return rustNoneExpr
	}
}

func (e *pkgEmitter) emitIdentExpr(node *valir.IdentExpr, thisVar string) string {
	switch node.Name {
	case rustThisIdent:
		return e.coerceThisToCELRust(thisVar, node.ValType)
	case "now":
		return "st.now_nanos()"
	default:
		return e.emitLoopIdentExpr("_cel_"+node.Name, node.ValType)
	}
}

func (e *pkgEmitter) emitLoopIdentExpr(varName string, exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindString, valir.ExprKindBytes:
		return fmt.Sprintf("::std::borrow::Cow::Borrowed(%s.as_ref())", varName)
	default:
		return varName
	}
}

func (e *pkgEmitter) coerceThisToCELRust(thisVar string, exprType valir.ExprType) string {
	if out, ok := coerceThisScalarToCELRust(thisVar, exprType.Kind); ok {
		return out
	}

	return e.coerceThisCompositeToCELRust(thisVar, exprType)
}

func coerceThisScalarToCELRust(thisVar string, kind valir.ExprKind) (string, bool) {
	switch kind {
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return "(" + thisVar + " as i64)", true
	case valir.ExprKindUint64:
		return "(" + thisVar + " as u64)", true
	case valir.ExprKindFloat64:
		return "(" + thisVar + " as f64)", true
	case valir.ExprKindString, valir.ExprKindBytes:
		return "::std::borrow::Cow::Borrowed(" + thisVar + ")", true
	default:
		return "", false
	}
}

func (e *pkgEmitter) coerceThisCompositeToCELRust(thisVar string, exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s::timestamp_to_nanos(%s)", e.rtPath, thisVar)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s::duration_to_nanos(%s)", e.rtPath, thisVar)
	case valir.ExprKindMessage:
		if md := e.idx.msgDescByFullName[exprType.MessageName]; md != nil {
			typePath := MessageRustPathFromPackage(e.pkgName, md)

			return fmt.Sprintf("::core::option::Option::Some(::core::borrow::Borrow::<%s>::borrow(%s))", typePath, thisVar)
		}

		return "::core::option::Option::Some(" + thisVar + ")"
	case valir.ExprKindList:
		return thisVar + ".as_slice()"
	default:
		return thisVar
	}
}

func (e *pkgEmitter) emitSelectExpr(
	node *valir.SelectExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	parentMD := e.idx.msgDescByFullName[node.Operand.Type().MessageName]
	if parentMD == nil {
		return rustFalseLit
	}
	fd := parentMD.Fields().ByName(protoreflect.Name(node.FieldName))
	if fd == nil {
		return rustFalseLit
	}

	// Fast path when selecting directly on top-level `self` (zero overhead, preserves borrows for maps/lists).
	if ident, ok := node.Operand.(*valir.IdentExpr); ok && ident.Name == rustThisIdent && thisVar == rustSelfIdent {
		if node.TestOnly {
			return rustHasFieldExpr(rustSelfIdent, parentMD, fd)
		}

		return e.emitDirectSelectOnRef(rustSelfIdent, parentMD, fd)
	}

	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	if node.TestOnly {
		return fmt.Sprintf("(%s).is_some_and(|_m| %s)", opCode, rustHasFieldExpr("_m", parentMD, fd))
	}

	return e.emitOptionSelectRead(opCode, parentMD, fd)
}

func (e *pkgEmitter) emitDirectSelectOnRef(
	recv string,
	parentMD protoreflect.MessageDescriptor,
	fd protoreflect.FieldDescriptor,
) string {
	if isRealOneofMember(fd) {
		return e.emitOneofSelectRead(fmt.Sprintf("::core::option::Option::Some(%s)", recv), parentMD, fd)
	}
	fName := prostFieldName(fd)
	if fd.IsMap() {
		return fmt.Sprintf("&%s.%s", recv, fName)
	}
	if fd.IsList() {
		return fmt.Sprintf("%s.%s.as_slice()", recv, fName)
	}

	return e.emitOptionSelectRead(fmt.Sprintf("::core::option::Option::Some(%s)", recv), parentMD, fd)
}

func (e *pkgEmitter) emitOptionSelectRead(
	opCode string,
	parentMD protoreflect.MessageDescriptor,
	fd protoreflect.FieldDescriptor,
) string {
	if isRealOneofMember(fd) {
		return e.emitOneofSelectRead(opCode, parentMD, fd)
	}
	fName := prostFieldName(fd)
	if fd.IsMap() {
		return fmt.Sprintf("(%s).map(|_m| _m.%s.clone()).unwrap_or_default()", opCode, fName)
	}
	if fd.IsList() {
		return fmt.Sprintf("(%s).map(|_m| _m.%s.as_slice()).unwrap_or(&[])", opCode, fName)
	}
	if isMsgOrGroup(fd.Kind()) && fd.Message() != nil {
		return e.emitMessageOrWKTSelectRead(opCode, fd, fName)
	}

	return e.emitScalarSelectRead(opCode, fd, fName)
}

func (e *pkgEmitter) emitMessageOrWKTSelectRead(
	opCode string,
	fd protoreflect.FieldDescriptor,
	fName string,
) string {
	msgName := string(fd.Message().FullName())
	isOpt := isRustOptionField(fd)
	switch {
	case msgName == wktTimestamp:
		if isOpt {
			return fmt.Sprintf("(%s).and_then(|_m| _m.%s.as_ref()).map(|_t| %s::timestamp_to_nanos(_t)).unwrap_or(0_i128)",
				opCode, fName, e.rtPath)
		}

		return fmt.Sprintf("(%s).map(|_m| %s::timestamp_to_nanos(&_m.%s)).unwrap_or(0_i128)", opCode, e.rtPath, fName)
	case msgName == wktDuration:
		if isOpt {
			return fmt.Sprintf("(%s).and_then(|_m| _m.%s.as_ref()).map(|_d| %s::duration_to_nanos(_d)).unwrap_or(0_i128)",
				opCode, fName, e.rtPath)
		}

		return fmt.Sprintf("(%s).map(|_m| %s::duration_to_nanos(&_m.%s)).unwrap_or(0_i128)", opCode, e.rtPath, fName)
	case isWrapperMsgName(msgName):
		return e.emitWrapperSelectRead(opCode, fName, wrapperScalarKind(msgName), isOpt)
	default:
		typePath := MessageRustPathFromPackage(e.pkgName, fd.Message())
		if isOpt {
			return fmt.Sprintf("(%s).and_then(|_m| _m.%s.as_ref()).map(::core::borrow::Borrow::<%s>::borrow)",
				opCode, fName, typePath)
		}

		return fmt.Sprintf("(%s).map(|_m| ::core::borrow::Borrow::<%s>::borrow(&_m.%s))",
			opCode, typePath, fName)
	}
}

func (e *pkgEmitter) emitWrapperSelectRead(
	opCode, fName string,
	scalarKind protoreflect.Kind,
	isOpt bool,
) string {
	switch scalarKind {
	case protoreflect.StringKind:
		if isOpt {
			return fmt.Sprintf("::std::borrow::Cow::Borrowed((%s).and_then(|_m| _m.%s.as_deref()).unwrap_or(\"\"))", opCode, fName)
		}

		return fmt.Sprintf("::std::borrow::Cow::Borrowed((%s).map(|_m| _m.%s.as_str()).unwrap_or(\"\"))", opCode, fName)
	case protoreflect.BytesKind:
		if isOpt {
			return fmt.Sprintf(
				"::std::borrow::Cow::Borrowed((%s).and_then(|_m| _m.%s.as_ref().map(::core::convert::AsRef::<[u8]>::as_ref)).unwrap_or(&[]))",
				opCode, fName,
			)
		}

		return fmt.Sprintf(
			"::std::borrow::Cow::Borrowed((%s).map(|_m| ::core::convert::AsRef::<[u8]>::as_ref(&_m.%s)).unwrap_or(&[]))",
			opCode, fName,
		)
	default:
		zero := celZeroForKind(scalarKind)
		if isOpt {
			return fmt.Sprintf("(%s).and_then(|_m| _m.%s).map(|_x| %s).unwrap_or(%s)",
				opCode, fName, coerceScalarExprToCEL("_x", scalarKind), zero)
		}

		return fmt.Sprintf("(%s).map(|_m| %s).unwrap_or(%s)",
			opCode, coerceScalarExprToCEL("_m."+fName, scalarKind), zero)
	}
}

func (e *pkgEmitter) emitScalarSelectRead(
	opCode string,
	fd protoreflect.FieldDescriptor,
	fName string,
) string {
	isOpt := isRustOptionField(fd)
	defLit := rustDefaultForField(fd)
	switch fd.Kind() {
	case protoreflect.StringKind:
		if isOpt {
			return fmt.Sprintf("::std::borrow::Cow::Borrowed((%s).and_then(|_m| _m.%s.as_deref()).unwrap_or(%s))",
				opCode, fName, defLit)
		}

		return fmt.Sprintf("::std::borrow::Cow::Borrowed((%s).map(|_m| _m.%s.as_str()).unwrap_or(%s))",
			opCode, fName, defLit)
	case protoreflect.BytesKind:
		if isOpt {
			return fmt.Sprintf(
				"::std::borrow::Cow::Borrowed((%s).and_then(|_m| _m.%s.as_ref().map(::core::convert::AsRef::<[u8]>::as_ref)).unwrap_or(%s))",
				opCode, fName, defLit,
			)
		}

		return fmt.Sprintf(
			"::std::borrow::Cow::Borrowed((%s).map(|_m| ::core::convert::AsRef::<[u8]>::as_ref(&_m.%s)).unwrap_or(%s))",
			opCode, fName, defLit,
		)
	default:
		if isOpt {
			return fmt.Sprintf("(%s).and_then(|_m| _m.%s).map(|_x| %s).unwrap_or(%s)",
				opCode, fName, coerceScalarExprToCEL("_x", fd.Kind()), defLit)
		}

		return fmt.Sprintf("(%s).map(|_m| %s).unwrap_or(%s)",
			opCode, coerceScalarExprToCEL("_m."+fName, fd.Kind()), defLit)
	}
}

func formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, bindVar, someBody string) string {
	return fmt.Sprintf(
		"(%s).and_then(|_m| match &_m.%s { ::core::option::Option::Some(%s::%s(%s)) => "+
			"::core::option::Option::Some(%s), _ => %s })",
		opCode, oneofField, oneofPath, variant, bindVar, someBody, rustNoneExpr,
	)
}

func (e *pkgEmitter) emitOneofSelectRead(
	opCode string,
	parentMD protoreflect.MessageDescriptor,
	fd protoreflect.FieldDescriptor,
) string {
	oneofPath := OneofEnumRustPath(parentMD, fd.ContainingOneof())
	oneofField := prostOneofFieldName(fd.ContainingOneof())
	variant := prostOneofVariantName(fd)

	if isMsgOrGroup(fd.Kind()) && fd.Message() != nil {
		return e.emitOneofMsgSelectRead(opCode, fd, oneofPath, oneofField, variant)
	}
	defLit := rustDefaultForField(fd)
	switch fd.Kind() {
	case protoreflect.StringKind:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_s", "_s.as_str()")

		return fmt.Sprintf("::std::borrow::Cow::Borrowed(%s.unwrap_or(%s))", matched, defLit)
	case protoreflect.BytesKind:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_b",
			"::core::convert::AsRef::<[u8]>::as_ref(_b)")

		return fmt.Sprintf("::std::borrow::Cow::Borrowed(%s.unwrap_or(%s))", matched, defLit)
	default:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_x",
			coerceScalarExprToCEL("*_x", fd.Kind()))

		return fmt.Sprintf("%s.unwrap_or(%s)", matched, defLit)
	}
}

func (e *pkgEmitter) emitOneofMsgSelectRead(
	opCode string,
	fd protoreflect.FieldDescriptor,
	oneofPath, oneofField, variant string,
) string {
	msgName := string(fd.Message().FullName())
	switch {
	case msgName == wktTimestamp:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_t",
			e.rtPath+"::timestamp_to_nanos(_t)")

		return matched + ".unwrap_or(0_i128)"
	case msgName == wktDuration:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_d",
			e.rtPath+"::duration_to_nanos(_d)")

		return matched + ".unwrap_or(0_i128)"
	case isWrapperMsgName(msgName):
		return emitOneofWrapperSelectRead(opCode, wrapperScalarKind(msgName), oneofPath, oneofField, variant)
	default:
		typePath := MessageRustPathFromPackage(e.pkgName, fd.Message())

		return formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_c",
			fmt.Sprintf("::core::borrow::Borrow::<%s>::borrow(_c)", typePath))
	}
}

func emitOneofWrapperSelectRead(
	opCode string,
	scalarKind protoreflect.Kind,
	oneofPath, oneofField, variant string,
) string {
	switch scalarKind {
	case protoreflect.StringKind:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_s", "_s.as_str()")

		return fmt.Sprintf("::std::borrow::Cow::Borrowed(%s.unwrap_or(\"\"))", matched)
	case protoreflect.BytesKind:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_b",
			"::core::convert::AsRef::<[u8]>::as_ref(_b)")

		return fmt.Sprintf("::std::borrow::Cow::Borrowed(%s.unwrap_or(&[]))", matched)
	default:
		matched := formatOneofMatchOpt(opCode, oneofField, oneofPath, variant, "_x",
			coerceScalarExprToCEL("*_x", scalarKind))

		return fmt.Sprintf("%s.unwrap_or(%s)", matched, celZeroForKind(scalarKind))
	}
}

func rustDefaultForField(fd protoreflect.FieldDescriptor) string {
	if !fd.HasDefault() {
		return celZeroForKind(fd.Kind())
	}
	def := fd.Default()
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return strconv.FormatBool(def.Bool())
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return formatRustInt64Lit(def.Int())
	case protoreflect.EnumKind:
		return formatRustInt64Lit(int64(def.Enum()))
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return strconv.FormatUint(def.Uint(), decimalBase) + "_u64"
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return formatRustFloat64Lit(def.Float())
	case protoreflect.StringKind:
		return rustQuote(def.String())
	case protoreflect.BytesKind:
		return rustBytesLit(def.Bytes()) + ".as_slice()"
	default:
		return celZeroForKind(fd.Kind())
	}
}

func celZeroForKind(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return rustFalseLit
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.EnumKind:
		return rustZeroI64
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "0_u64"
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return "0.0_f64"
	case protoreflect.StringKind:
		return `""`
	case protoreflect.BytesKind:
		return "&[]"
	default:
		return rustNoneExpr
	}
}

func coerceScalarExprToCEL(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.EnumKind:
		return fmt.Sprintf("((%s) as i64)", expr)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return fmt.Sprintf("((%s) as u64)", expr)
	case protoreflect.FloatKind:
		return fmt.Sprintf("((%s) as f64)", expr)
	default:
		return expr
	}
}

type protoFieldMeta struct {
	found      bool
	isMap      bool
	mapKeyKind protoreflect.Kind
	elemKind   protoreflect.Kind
}

func (e *pkgEmitter) emitIndexExpr(
	node *valir.IndexExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	idxCode := e.emitExpr(node.Index, thisVar, thisMsg, thisFD)
	meta := e.resolveProtoFieldMeta(node.Operand, thisFD)
	if node.Operand.Type().Kind == valir.ExprKindMap {
		keyRef := e.coerceMapKeyRefExpr(idxCode, node.Operand, node.Index.Type(), thisMsg, thisFD)
		rawElem := fmt.Sprintf("%s::cel_index_map(&(%s), %s)?", e.rtPath, opCode, keyRef)

		return e.coerceRefElemToCEL(rawElem, node.ValType, meta.found)
	}
	rawElem := fmt.Sprintf("%s::cel_index_slice(&(%s)[..], %s)?", e.rtPath, opCode, idxCode)

	return e.coerceRefElemToCEL(rawElem, node.ValType, meta.found)
}

func (e *pkgEmitter) resolveProtoFieldMeta(
	expr valir.Expr,
	thisFD protoreflect.FieldDescriptor,
) protoFieldMeta {
	var fd protoreflect.FieldDescriptor
	switch node := expr.(type) {
	case *valir.IdentExpr:
		if node.Name == rustThisIdent {
			fd = thisFD
		}
	case *valir.SelectExpr:
		if md := e.idx.msgDescByFullName[node.Operand.Type().MessageName]; md != nil {
			fd = md.Fields().ByName(protoreflect.Name(node.FieldName))
		}
	}
	if fd == nil {
		return protoFieldMeta{}
	}
	meta := protoFieldMeta{
		found:    true,
		isMap:    fd.IsMap(),
		elemKind: fd.Kind(),
	}
	if fd.IsMap() {
		meta.mapKeyKind = fd.MapKey().Kind()
	}
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil && isWrapperMsgName(string(fd.Message().FullName())) {
		meta.elemKind = wrapperScalarKind(string(fd.Message().FullName()))
	}

	return meta
}

func (e *pkgEmitter) coerceMapKeyRefExpr(
	keyExpr string,
	mapExpr valir.Expr,
	keyType valir.ExprType,
	_ protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if keyType.Kind == valir.ExprKindString {
		return fmt.Sprintf("(&(%s)).as_ref()", keyExpr)
	}
	meta := e.resolveProtoFieldMeta(mapExpr, thisFD)
	if meta.found && meta.isMap {
		switch meta.mapKeyKind {
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			return fmt.Sprintf("&((%s) as i32)", keyExpr)
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			return fmt.Sprintf("&((%s) as u32)", keyExpr)
		default:
		}
	}

	return fmt.Sprintf("&(%s)", keyExpr)
}

func (e *pkgEmitter) coerceRefElemToCEL(refExpr string, elemType valir.ExprType, isProtoCollection bool) string {
	if out, ok := coerceRefScalarElemToCEL(refExpr, elemType.Kind); ok {
		return out
	}

	return e.coerceRefCompositeElemToCEL(refExpr, elemType, isProtoCollection)
}

func coerceRefScalarElemToCEL(refExpr string, kind valir.ExprKind) (string, bool) {
	switch kind {
	case valir.ExprKindBool:
		return fmt.Sprintf("(*(%s))", refExpr), true
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return fmt.Sprintf("((*(%s)) as i64)", refExpr), true
	case valir.ExprKindUint64:
		return fmt.Sprintf("((*(%s)) as u64)", refExpr), true
	case valir.ExprKindFloat64:
		return fmt.Sprintf("((*(%s)) as f64)", refExpr), true
	case valir.ExprKindString:
		return fmt.Sprintf("::std::borrow::Cow::Borrowed(::core::convert::AsRef::<str>::as_ref(%s))", refExpr), true
	case valir.ExprKindBytes:
		return fmt.Sprintf("::std::borrow::Cow::Borrowed(::core::convert::AsRef::<[u8]>::as_ref(%s))", refExpr), true
	default:
		return "", false
	}
}

func (e *pkgEmitter) coerceRefCompositeElemToCEL(
	refExpr string,
	elemType valir.ExprType,
	isProtoCollection bool,
) string {
	switch elemType.Kind {
	case valir.ExprKindTimestamp:
		if isProtoCollection {
			return fmt.Sprintf("%s::timestamp_to_nanos(%s)", e.rtPath, refExpr)
		}

		return fmt.Sprintf("(*(%s))", refExpr)
	case valir.ExprKindDuration:
		if isProtoCollection {
			return fmt.Sprintf("%s::duration_to_nanos(%s)", e.rtPath, refExpr)
		}

		return fmt.Sprintf("(*(%s))", refExpr)
	case valir.ExprKindMessage:
		return e.coerceRefMessageElemToCEL(refExpr, elemType.MessageName, isProtoCollection)
	default:
		return refExpr
	}
}

func (e *pkgEmitter) coerceRefMessageElemToCEL(refExpr, msgName string, isProtoCollection bool) string {
	if !isProtoCollection {
		return fmt.Sprintf("(*(%s))", refExpr)
	}
	if md := e.idx.msgDescByFullName[msgName]; md != nil {
		typePath := MessageRustPathFromPackage(e.pkgName, md)

		return fmt.Sprintf("::core::option::Option::Some(::core::borrow::Borrow::<%s>::borrow(%s))", typePath, refExpr)
	}

	return fmt.Sprintf("::core::option::Option::Some(%s)", refExpr)
}

func (e *pkgEmitter) emitUnaryExpr(
	node *valir.UnaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	if node.Op == valir.UnaryNot {
		return fmt.Sprintf("!(%s)", opCode)
	}
	if node.ValType.Kind == valir.ExprKindInt64 {
		return fmt.Sprintf("(%s).checked_neg().ok_or_else(|| %s::ValidationRuntimeError::new(\"int64 overflow\"))?",
			opCode, e.rtPath)
	}

	return fmt.Sprintf("-(%s)", opCode)
}

func (e *pkgEmitter) emitTernaryExpr(
	node *valir.TernaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	cond := e.emitExpr(node.Cond, thisVar, thisMsg, thisFD)
	tb := e.emitExpr(node.TrueBranch, thisVar, thisMsg, thisFD)
	fb := e.emitExpr(node.FalseBranch, thisVar, thisMsg, thisFD)

	return fmt.Sprintf("(if %s { %s } else { %s })", cond, tb, fb)
}

func (e *pkgEmitter) emitListExpr(
	node *valir.ListExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if len(node.Elems) == 0 {
		elemTy := "_"
		if node.ValType.ElemType != nil {
			elemTy = e.irTypeToRust(*node.ValType.ElemType)
		}

		return fmt.Sprintf("::std::vec::Vec::<%s>::new()", elemTy)
	}
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		parts[idx] = e.emitExpr(el, thisVar, thisMsg, thisFD)
	}

	return fmt.Sprintf("[%s]", strings.Join(parts, ", "))
}

func (e *pkgEmitter) emitMapExpr(
	node *valir.MapExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if len(node.Entries) == 0 {
		kt, vt := "_", "_"
		if node.ValType.KeyType != nil {
			kt = e.irTypeToRust(*node.ValType.KeyType)
		}
		if node.ValType.ElemType != nil {
			vt = e.irTypeToRust(*node.ValType.ElemType)
		}

		return fmt.Sprintf("::std::collections::HashMap::<%s, %s>::new()", kt, vt)
	}
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		keyExpr := e.emitExpr(ent.Key, thisVar, thisMsg, thisFD)
		valExpr := e.emitExpr(ent.Value, thisVar, thisMsg, thisFD)
		parts[idx] = fmt.Sprintf("(%s, %s)", keyExpr, valExpr)
	}

	return fmt.Sprintf("::std::collections::HashMap::from([%s])", strings.Join(parts, ", "))
}

func (e *pkgEmitter) emitBinaryExpr(
	node *valir.BinaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	left := e.emitExpr(node.Left, thisVar, thisMsg, thisFD)
	right := e.emitExpr(node.Right, thisVar, thisMsg, thisFD)
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind

	if out, ok := e.emitSpecialBinaryExpr(node, lk, rk, left, right, thisMsg, thisFD); ok {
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

func (e *pkgEmitter) emitSpecialBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if node.Op == valir.BinaryIn {
		return e.emitInBinaryExpr(node, lk, rk, left, right, thisMsg, thisFD)
	}
	if out, ok := e.emitCheckedDivMod(node.Op, lk, left, right); ok {
		return out, true
	}
	if out, ok := e.emitNullEqBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out, true
	}

	return e.emitConcatBinaryExpr(node, lk, rk, left, right, thisFD)
}

func (e *pkgEmitter) emitCheckedDivMod(op valir.BinaryOp, lk valir.ExprKind, left, right string) (string, bool) {
	switch {
	case op == valir.BinaryDiv && lk == valir.ExprKindInt64:
		return fmt.Sprintf("%s::cel_div_i64(%s, %s)?", e.rtPath, left, right), true
	case op == valir.BinaryMod && lk == valir.ExprKindInt64:
		return fmt.Sprintf("%s::cel_rem_i64(%s, %s)?", e.rtPath, left, right), true
	case op == valir.BinaryDiv && lk == valir.ExprKindUint64:
		return fmt.Sprintf("%s::cel_div_u64(%s, %s)?", e.rtPath, left, right), true
	case op == valir.BinaryMod && lk == valir.ExprKindUint64:
		return fmt.Sprintf("%s::cel_rem_u64(%s, %s)?", e.rtPath, left, right), true
	default:
		return "", false
	}
}

func (e *pkgEmitter) emitNullEqBinaryExpr(
	op valir.BinaryOp,
	lk, rk valir.ExprKind,
	left, right string,
) (string, bool) {
	if lk != valir.ExprKindNull && rk != valir.ExprKindNull {
		return "", false
	}
	if lk == valir.ExprKindNull && rk == valir.ExprKindNull {
		if op == valir.BinaryEq {
			return rustTrueLit, true
		}

		return rustFalseLit, true
	}
	target := left
	if lk == valir.ExprKindNull {
		target = right
	}
	if op == valir.BinaryEq {
		return fmt.Sprintf("(%s).is_none()", target), true
	}
	if op == valir.BinaryNeq {
		return fmt.Sprintf("(%s).is_some()", target), true
	}

	return "", false
}

func (e *pkgEmitter) emitConcatBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if node.Op != valir.BinaryAdd {
		return "", false
	}
	if lk == valir.ExprKindString && rk == valir.ExprKindString {
		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(format!(\"{}{}\", %s, %s))", left, right), true
	}
	if lk == valir.ExprKindBytes && rk == valir.ExprKindBytes {
		return fmt.Sprintf("{ let _lb = %s; let _rb = %s; ::std::borrow::Cow::<'_, [u8]>::Owned([_lb.as_ref(), _rb.as_ref()].concat()) }",
			left, right), true
	}
	if lk == valir.ExprKindList && rk == valir.ExprKindList && node.ValType.ElemType != nil {
		elemT := *node.ValType.ElemType
		lProto := e.resolveProtoFieldMeta(node.Left, thisFD).found
		rProto := e.resolveProtoFieldMeta(node.Right, thisFD).found
		lMap := e.coerceRefElemToCEL("_el", elemT, lProto)
		rMap := e.coerceRefElemToCEL("_el", elemT, rProto)

		return fmt.Sprintf("(%s).iter().map(|_el| %s).chain((%s).iter().map(|_el| %s)).collect::<::std::vec::Vec<_>>()",
			left, lMap, right, rMap), true
	}

	return "", false
}

func (e *pkgEmitter) emitInBinaryExpr(
	node *valir.BinaryExpr,
	_, rk valir.ExprKind,
	left, right string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if rk == valir.ExprKindMap {
		keyRef := e.coerceMapKeyRefExpr(left, node.Right, node.Left.Type(), thisMsg, thisFD)

		return fmt.Sprintf("%s::CelMapLookup::cel_contains_key(&(%s), %s)", e.rtPath, right, keyRef), true
	}
	if rk == valir.ExprKindList {
		isProtoList := e.resolveProtoFieldMeta(node.Right, thisFD).found
		elExpr := e.coerceRefElemToCEL("_el", node.Left.Type(), isProtoList)

		return fmt.Sprintf("{ let _needle = %s; (%s).iter().any(|_el| (%s) == _needle) }", left, right, elExpr), true
	}

	return "", false
}

func (e *pkgEmitter) emitCallExpr(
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
	if out, ok := e.emitValidatorCall(node, target, args, thisMsg, thisFD); ok {
		return out
	}
	if out, ok := e.emitCastOrTimeCall(node, target, targetKind, args); ok {
		return out
	}

	return rustFalseLit
}

func (e *pkgEmitter) emitStringCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if out, ok := e.emitSimpleStringMethodCall(node.Function, target, args); ok {
		return out, true
	}
	switch node.Function {
	case "size":
		return e.emitSizeCall(node, target, targetKind, args), true
	case "matches":
		subj := target
		if subj == "" && len(args) >= 1 {
			subj = args[0]
		}

		return fmt.Sprintf("%s().is_match((&(%s)).as_ref())", e.reFn(node.RegexAssetID), subj), true
	case "split":
		return e.emitSplitCall(target, args), true
	case "replace":
		return e.emitReplaceCall(target, args), true
	case "format":
		return e.emitCELFormatCall(node, target, thisVar, thisMsg, thisFD), true
	default:
		return "", false
	}
}

func (e *pkgEmitter) emitSizeCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) string {
	val, vk := target, targetKind
	if val == "" && len(args) == 1 {
		val, vk = args[0], node.Args[0].Type().Kind
	}
	if vk == valir.ExprKindString {
		return fmt.Sprintf("(%s::utf8_len((&(%s)).as_ref()) as i64)", e.rtPath, val)
	}

	return fmt.Sprintf("((%s).len() as i64)", val)
}

func (e *pkgEmitter) emitSplitCall(target string, args []string) string {
	limExpr := rustNoneExpr
	if len(args) >= celBinaryArgs {
		limExpr = fmt.Sprintf("::core::option::Option::Some(%s)", args[1])
	}

	return fmt.Sprintf("%s::cel_split((&(%s)).as_ref(), (&(%s)).as_ref(), %s)",
		e.rtPath, target, args[0], limExpr)
}

func (e *pkgEmitter) emitReplaceCall(target string, args []string) string {
	limExpr := rustNoneExpr
	if len(args) >= celTernaryArgs {
		limExpr = fmt.Sprintf("::core::option::Option::Some(%s)", args[2])
	}

	return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(%s::cel_replace((&(%s)).as_ref(), (&(%s)).as_ref(), (&(%s)).as_ref(), %s))",
		e.rtPath, target, args[0], args[1], limExpr)
}

func (e *pkgEmitter) emitSimpleStringMethodCall(fn, target string, args []string) (string, bool) {
	if out, ok := e.emitBasicStringMethod(fn, target, args); ok {
		return out, true
	}

	return e.emitExtendedStringMethod(fn, target, args)
}

func (e *pkgEmitter) emitBasicStringMethod(fn, target string, args []string) (string, bool) {
	unaryHelper := map[string]string{
		"lowerAscii": "cel_lower_ascii",
		"upperAscii": "cel_upper_ascii",
		"trim":       "cel_trim",
		"reverse":    "cel_reverse",
	}
	if helper, ok := unaryHelper[fn]; ok {
		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(%s::%s((&(%s)).as_ref()))", e.rtPath, helper, target), true
	}
	predMethod := map[string]string{
		"contains":   "contains",
		"startsWith": "starts_with",
		"endsWith":   "ends_with",
	}
	if method, ok := predMethod[fn]; ok {
		return fmt.Sprintf("(&(%s)).%s::<&str>((&(%s)).as_ref())", target, method, args[0]), true
	}
	if fn == "join" {
		sep := `""`
		if len(args) == 1 {
			sep = fmt.Sprintf("(&(%s)).as_ref()", args[0])
		}

		return fmt.Sprintf(
			"::std::borrow::Cow::<'_, str>::Owned((%s).iter()"+
				".map(::core::convert::AsRef::<str>::as_ref).collect::<::std::vec::Vec<&str>>().join(%s))",
			target, sep,
		), true
	}

	return "", false
}

func (e *pkgEmitter) emitExtendedStringMethod(fn, target string, args []string) (string, bool) {
	switch fn {
	case "indexOf":
		off := rustNoneExpr
		if len(args) >= celBinaryArgs {
			off = fmt.Sprintf("::core::option::Option::Some(%s)", args[1])
		}

		return fmt.Sprintf("%s::cel_index_of((&(%s)).as_ref(), (&(%s)).as_ref(), %s)", e.rtPath, target, args[0], off), true
	case "lastIndexOf":
		off := rustNoneExpr
		if len(args) >= celBinaryArgs {
			off = fmt.Sprintf("::core::option::Option::Some(%s)", args[1])
		}

		return fmt.Sprintf("%s::cel_last_index_of((&(%s)).as_ref(), (&(%s)).as_ref(), %s)", e.rtPath, target, args[0], off), true
	case "substring":
		end := rustNoneExpr
		if len(args) >= celBinaryArgs {
			end = fmt.Sprintf("::core::option::Option::Some(%s)", args[1])
		}

		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(%s::cel_substring((&(%s)).as_ref(), %s, %s))",
			e.rtPath, target, args[0], end), true
	case "charAt":
		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(%s::cel_char_at((&(%s)).as_ref(), %s))", e.rtPath, target, args[0]), true
	default:
		return "", false
	}
}

func (e *pkgEmitter) emitCELFormatCall(
	node *valir.CallExpr,
	target string,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if len(node.Args) != 1 {
		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(%s::cel_format((&(%s)).as_ref(), &[]))", e.rtPath, target)
	}
	le, ok := node.Args[0].(*valir.ListExpr)
	if !ok {
		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(%s::cel_format((&(%s)).as_ref(), &[]))", e.rtPath, target)
	}

	var stmts strings.Builder
	stmts.WriteString("{ let _fmt = ")
	stmts.WriteString(target)
	stmts.WriteString("; ")
	argItems := make([]string, len(le.Elems))
	for idx, el := range le.Elems {
		varName := fmt.Sprintf("_fa%d", idx)
		fmt.Fprintf(&stmts, "let %s = %s; ", varName, e.emitExpr(el, thisVar, thisMsg, thisFD))
		argItems[idx] = e.wrapFormatArg(varName, el.Type().Kind)
	}
	fmt.Fprintf(&stmts, "::std::borrow::Cow::<'_, str>::Owned(%s::cel_format(_fmt.as_ref(), &[%s])) }",
		e.rtPath, strings.Join(argItems, ", "))

	return stmts.String()
}

func (e *pkgEmitter) wrapFormatArg(varName string, kind valir.ExprKind) string {
	switch kind {
	case valir.ExprKindString:
		return fmt.Sprintf("%s::CelFormatArg::Str(%s.as_ref())", e.rtPath, varName)
	case valir.ExprKindBytes:
		return fmt.Sprintf("%s::CelFormatArg::Bytes(%s.as_ref())", e.rtPath, varName)
	case valir.ExprKindUint64:
		return fmt.Sprintf("%s::CelFormatArg::Uint(%s)", e.rtPath, varName)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("%s::CelFormatArg::Float(%s)", e.rtPath, varName)
	case valir.ExprKindBool:
		return fmt.Sprintf("%s::CelFormatArg::Bool(%s)", e.rtPath, varName)
	default:
		return fmt.Sprintf("%s::CelFormatArg::Int(%s)", e.rtPath, varName)
	}
}

func (e *pkgEmitter) emitValidatorCall(
	node *valir.CallExpr,
	target string,
	args []string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	simpleMap := map[string]string{
		"isEmail":    "is_email",
		"isHostname": "is_hostname",
		"isUri":      "is_uri",
		"isUriRef":   "is_uri_ref",
	}
	if rtFn, ok := simpleMap[node.Function]; ok {
		return fmt.Sprintf("%s::%s((&(%s)).as_ref())", e.rtPath, rtFn, target), true
	}

	return e.emitParamValidatorCall(node, target, args, thisMsg, thisFD)
}

func (e *pkgEmitter) emitParamValidatorCall(
	node *valir.CallExpr,
	target string,
	args []string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	switch node.Function {
	case "isIp":
		if len(args) == 1 {
			return fmt.Sprintf("%s::is_ip_version((&(%s)).as_ref(), %s)", e.rtPath, target, args[0]), true
		}

		return fmt.Sprintf("%s::is_ip((&(%s)).as_ref())", e.rtPath, target), true
	case "isIpPrefix":
		return e.emitIsIPPrefixCall(node, target, args), true
	case "isHostAndPort":
		return fmt.Sprintf("%s::is_host_and_port((&(%s)).as_ref(), %s)", e.rtPath, target, args[0]), true
	case "isNan":
		return fmt.Sprintf("(%s).is_nan()", target), true
	case "isInf":
		sign := rustZeroI64
		if len(args) == 1 {
			sign = args[0]
		}

		return fmt.Sprintf("%s::is_inf_f64(%s, %s)", e.rtPath, target, sign), true
	case "unique":
		return e.emitUniqueCall(node, target, thisMsg, thisFD), true
	default:
		return "", false
	}
}

func (e *pkgEmitter) emitIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := rustZeroI64, rustFalseLit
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

	return fmt.Sprintf("%s::is_ip_prefix_check((&(%s)).as_ref(), %s, %s)", e.rtPath, target, ver, strict)
}

func (e *pkgEmitter) emitUniqueCall(
	node *valir.CallExpr,
	target string,
	_ protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if node.Target != nil {
		if meta := e.resolveProtoFieldMeta(node.Target, thisFD); meta.found {
			return fmt.Sprintf("%s::%s(&(%s)[..])", e.rtPath, rustUniqueHelper(meta.elemKind), target)
		}
		if elem := node.Target.Type().ElemType; elem != nil {
			switch elem.Kind {
			case valir.ExprKindBytes:
				return fmt.Sprintf("%s::unique_bytes(&(%s)[..])", e.rtPath, target)
			case valir.ExprKindFloat64:
				return fmt.Sprintf("%s::unique_f64(&(%s)[..])", e.rtPath, target)
			default:
			}
		}
	}

	return fmt.Sprintf("%s::unique_hash(&(%s)[..])", e.rtPath, target)
}

func (e *pkgEmitter) emitCastOrTimeCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) (string, bool) {
	if out, ok := e.emitCastCall(node, args); ok {
		return out, true
	}

	return e.emitTimeAccessorCall(node.Function, target, targetKind)
}

func (e *pkgEmitter) emitCastCall(node *valir.CallExpr, args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	argKind := node.Args[0].Type().Kind
	switch node.Function {
	case "int":
		return e.emitIntCast(argKind, args[0]), true
	case "uint":
		return e.emitStrOrPrimCast(argKind, args[0], "cel_str_to_u64", "u64"), true
	case "double":
		return e.emitStrOrPrimCast(argKind, args[0], "cel_str_to_f64", "f64"), true
	case "string":
		return e.emitStringCast(argKind, args[0]), true
	case "bytes":
		return fmt.Sprintf("::std::borrow::Cow::<'_, [u8]>::Owned((&(%s)).as_bytes().to_vec())", args[0]), true
	case rustTypeBool:
		if argKind == valir.ExprKindString {
			return fmt.Sprintf("%s::cel_str_to_bool((&(%s)).as_ref())?", e.rtPath, args[0]), true
		}

		return args[0], true
	default:
		return "", false
	}
}

func (e *pkgEmitter) emitStrOrPrimCast(argKind valir.ExprKind, arg, parseFn, rustTy string) string {
	if argKind == valir.ExprKindString {
		return fmt.Sprintf("%s::%s((&(%s)).as_ref())?", e.rtPath, parseFn, arg)
	}

	return fmt.Sprintf("((%s) as %s)", arg, rustTy)
}

func (e *pkgEmitter) emitIntCast(argKind valir.ExprKind, arg string) string {
	switch argKind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s::ts_unix_seconds(%s)", e.rtPath, arg)
	case valir.ExprKindString:
		return fmt.Sprintf("%s::cel_str_to_i64((&(%s)).as_ref())?", e.rtPath, arg)
	default:
		return fmt.Sprintf("((%s) as i64)", arg)
	}
}

func (e *pkgEmitter) emitStringCast(argKind valir.ExprKind, arg string) string {
	switch argKind {
	case valir.ExprKindString:
		return arg
	case valir.ExprKindBytes:
		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(%s::cel_bytes_to_string((&(%s)).as_ref())?)", e.rtPath, arg)
	default:
		return fmt.Sprintf("::std::borrow::Cow::<'_, str>::Owned(format!(\"{}\", %s))", arg)
	}
}

func (e *pkgEmitter) emitTimeAccessorCall(fn, target string, targetKind valir.ExprKind) (string, bool) {
	if targetKind == valir.ExprKindDuration {
		durFnByName := map[string]string{
			"getHours":        "dur_hours",
			"getMinutes":      "dur_minutes",
			"getSeconds":      "dur_seconds",
			"getMilliseconds": "dur_milliseconds",
		}
		if rtFn, ok := durFnByName[fn]; ok {
			return fmt.Sprintf("%s::%s(%s)", e.rtPath, rtFn, target), true
		}

		return "", false
	}
	tsFnByName := map[string]string{
		"getFullYear":     "ts_full_year",
		"getMonth":        "ts_month",
		"getDate":         "ts_date",
		"getDayOfWeek":    "ts_day_of_week",
		"getHours":        "ts_hours",
		"getMinutes":      "ts_minutes",
		"getSeconds":      "ts_seconds",
		"getMilliseconds": "ts_milliseconds",
	}
	if rtFn, ok := tsFnByName[fn]; ok {
		return fmt.Sprintf("%s::%s(%s)", e.rtPath, rtFn, target), true
	}

	return "", false
}

func (e *pkgEmitter) emitComprehensionExpr(
	node *valir.ComprehensionExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	iterCode := e.emitExpr(node.IterRange, thisVar, thisMsg, thisFD)
	rawVar := e.nextVar("_raw")
	loopVar := "_cel_" + node.IterVar
	iterHead, bindStmt := e.buildComprehensionIter(node.IterRange, iterCode, rawVar, loopVar, thisMsg, thisFD)

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("{ let mut _ok = true; %s { %s if !(%s) { _ok = false; break; } } _ok }",
			iterHead, bindStmt, pred)
	case valir.ComprehensionExists:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("{ let mut _found = false; %s { %s if %s { _found = true; break; } } _found }",
			iterHead, bindStmt, pred)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("{ let mut _cnt: usize = 0; %s { %s if %s { _cnt += 1; } } _cnt == 1 }",
			iterHead, bindStmt, pred)
	case valir.ComprehensionFilter, valir.ComprehensionMap:
		return e.emitListComprehension(node, iterHead, bindStmt, loopVar, thisVar, thisMsg, thisFD)
	default:
		return rustFalseLit
	}
}

func (e *pkgEmitter) buildComprehensionIter(
	iterRange valir.Expr,
	iterCode, rawVar, loopVar string,
	_ protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, string) {
	iterType := iterRange.Type()
	isProto := e.resolveProtoFieldMeta(iterRange, thisFD).found
	if iterType.Kind == valir.ExprKindMap {
		var keyType valir.ExprType
		if iterType.KeyType != nil {
			keyType = *iterType.KeyType
		}
		coerced := e.coerceRefElemToCEL(rawVar, keyType, isProto)

		return fmt.Sprintf("for %s in (%s).keys()", rawVar, iterCode),
			fmt.Sprintf("let %s = %s;", loopVar, coerced)
	}

	var elemType valir.ExprType
	if iterType.ElemType != nil {
		elemType = *iterType.ElemType
	}
	coerced := e.coerceRefElemToCEL(rawVar, elemType, isProto)

	return fmt.Sprintf("for %s in (%s).iter()", rawVar, iterCode),
		fmt.Sprintf("let %s = %s;", loopVar, coerced)
}

func (e *pkgEmitter) emitListComprehension(
	node *valir.ComprehensionExpr,
	iterHead, bindStmt, loopVar, thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	if node.Kind == valir.ComprehensionFilter {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)
		pushExpr := loopVar
		if node.ValType.ElemType != nil &&
			(node.ValType.ElemType.Kind == valir.ExprKindString || node.ValType.ElemType.Kind == valir.ExprKindBytes) {
			pushExpr = fmt.Sprintf("::std::borrow::Cow::Borrowed(%s.as_ref())", loopVar)
		}

		return fmt.Sprintf("{ let mut _out = ::std::vec::Vec::new(); %s { %s if %s { _out.push(%s); } } _out }",
			iterHead, bindStmt, pred, pushExpr)
	}
	tr := e.emitExpr(node.Transform, thisVar, thisMsg, thisFD)
	if node.Predicate != nil {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("{ let mut _out = ::std::vec::Vec::new(); %s { %s if %s { _out.push(%s); } } _out }",
			iterHead, bindStmt, pred, tr)
	}

	return fmt.Sprintf("{ let mut _out = ::std::vec::Vec::new(); %s { %s _out.push(%s); } _out }",
		iterHead, bindStmt, tr)
}

func (e *pkgEmitter) irTypeToRust(exprType valir.ExprType) string {
	scalarTypes := map[valir.ExprKind]string{
		valir.ExprKindBool:      rustTypeBool,
		valir.ExprKindInt64:     rustTypeI64,
		valir.ExprKindEnum:      rustTypeI64,
		valir.ExprKindUint64:    "u64",
		valir.ExprKindFloat64:   "f64",
		valir.ExprKindString:    "::std::borrow::Cow<'_, str>",
		valir.ExprKindBytes:     "::std::borrow::Cow<'_, [u8]>",
		valir.ExprKindDuration:  "i128",
		valir.ExprKindTimestamp: "i128",
	}
	if ty, ok := scalarTypes[exprType.Kind]; ok {
		return ty
	}

	return e.compositeIRTypeToRust(exprType)
}

func (e *pkgEmitter) compositeIRTypeToRust(exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindList:
		if exprType.ElemType != nil {
			return fmt.Sprintf("::std::vec::Vec<%s>", e.irTypeToRust(*exprType.ElemType))
		}

		return "::std::vec::Vec<()>"
	case valir.ExprKindMap:
		kt, vt := rustTypeI64, rustTypeI64
		if exprType.KeyType != nil {
			kt = e.irTypeToRust(*exprType.KeyType)
		}
		if exprType.ElemType != nil {
			vt = e.irTypeToRust(*exprType.ElemType)
		}

		return fmt.Sprintf("::std::collections::HashMap<%s, %s>", kt, vt)
	default:
		return "_"
	}
}

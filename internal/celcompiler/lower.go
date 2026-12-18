package celcompiler

import (
	"errors"
	"fmt"
	"time"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	binaryArgCount  = 2
	ternaryArgCount = 3
	nanosFieldNum   = 2
)

// ErrUnsupportedCELConstruct indicates a CEL feature outside strict AOT compilation.
var ErrUnsupportedCELConstruct = errors.New("unsupported CEL construct in strict AOT mode")

func lowerCheckedAST(
	checked *ast.AST,
	files *protoregistry.Files,
	predef *predefinedBinding,
	regexMap map[string]string,
) (valir.Expr, error) {
	low := &lowerer{
		ast:      checked,
		files:    files,
		predef:   predef,
		regexMap: regexMap,
	}

	return low.lowerExpr(checked.Expr())
}

type lowerer struct {
	ast      *ast.AST
	files    *protoregistry.Files
	predef   *predefinedBinding
	regexMap map[string]string
}

func (l *lowerer) typeOf(id int64) valir.ExprType {
	return celTypeToIR(l.ast.GetType(id))
}

func celTypeToIR(celType *types.Type) valir.ExprType {
	if celType == nil {
		return valir.ExprType{Kind: valir.ExprKindUnknown}
	}
	switch celType.Kind() {
	case types.BoolKind:
		return valir.ExprType{Kind: valir.ExprKindBool}
	case types.IntKind:
		return valir.ExprType{Kind: valir.ExprKindInt64}
	case types.UintKind:
		return valir.ExprType{Kind: valir.ExprKindUint64}
	case types.DoubleKind:
		return valir.ExprType{Kind: valir.ExprKindFloat64}
	case types.StringKind:
		return valir.ExprType{Kind: valir.ExprKindString}
	case types.BytesKind:
		return valir.ExprType{Kind: valir.ExprKindBytes}
	case types.DurationKind:
		return valir.ExprType{Kind: valir.ExprKindDuration}
	case types.TimestampKind:
		return valir.ExprType{Kind: valir.ExprKindTimestamp}
	case types.NullTypeKind:
		return valir.ExprType{Kind: valir.ExprKindNull}
	case types.ListKind, types.MapKind, types.StructKind:
		return compositeCELTypeToIR(celType)
	default:
		return valir.ExprType{Kind: valir.ExprKindUnknown}
	}
}

func compositeCELTypeToIR(celType *types.Type) valir.ExprType {
	switch celType.Kind() {
	case types.ListKind:
		var elem valir.ExprType
		if params := celType.Parameters(); len(params) == 1 {
			elem = celTypeToIR(params[0])
		}

		return valir.ExprType{Kind: valir.ExprKindList, ElemType: &elem}
	case types.MapKind:
		var kt, vt valir.ExprType
		if params := celType.Parameters(); len(params) == binaryArgCount {
			kt = celTypeToIR(params[0])
			vt = celTypeToIR(params[1])
		}

		return valir.ExprType{Kind: valir.ExprKindMap, KeyType: &kt, ElemType: &vt}
	case types.StructKind:
		name := celType.TypeName()
		if name == wellKnownTimestamp {
			return valir.ExprType{Kind: valir.ExprKindTimestamp, MessageName: name}
		}
		if name == wellKnownDuration {
			return valir.ExprType{Kind: valir.ExprKindDuration, MessageName: name}
		}

		return valir.ExprType{Kind: valir.ExprKindMessage, MessageName: name}
	default:
		return valir.ExprType{Kind: valir.ExprKindUnknown}
	}
}

func (l *lowerer) lowerExpr(expr ast.Expr) (valir.Expr, error) {
	if expr == nil {
		return nil, fmt.Errorf("%w: nil expression", ErrUnsupportedCELConstruct)
	}
	et := l.typeOf(expr.ID())

	// Check for constant enum/identifier reference folded by cel-go type checker.
	if ref := l.ast.ReferenceMap()[expr.ID()]; ref != nil && ref.Value != nil {
		return literalFromRefVal(ref.Value, et)
	}

	switch expr.Kind() {
	case ast.LiteralKind:
		return literalFromRefVal(expr.AsLiteral(), et)
	case ast.IdentKind:
		return l.lowerIdent(expr.AsIdent(), et)
	case ast.SelectKind:
		return l.lowerSelect(expr.AsSelect(), et)
	case ast.ListKind:
		return l.lowerList(expr.AsList(), et)
	case ast.MapKind:
		return l.lowerMap(expr.AsMap(), et)
	case ast.CallKind:
		return l.lowerCall(expr, et)
	case ast.ComprehensionKind:
		return l.lowerComprehension(expr, et)
	case ast.StructKind:
		return nil, fmt.Errorf("%w: dynamic protobuf struct literal construction in CEL", ErrUnsupportedCELConstruct)
	default:
		return nil, fmt.Errorf("%w: AST kind %v", ErrUnsupportedCELConstruct, expr.Kind())
	}
}

func (l *lowerer) lowerIdent(name string, et valir.ExprType) (valir.Expr, error) {
	if name == "rule" && l.predef != nil {
		return literalFromProtoValue(l.predef.extDesc, l.predef.ruleVal)
	}
	if name == "rules" {
		return nil, fmt.Errorf("%w: bare 'rules' reference outside getField()", ErrUnsupportedCELConstruct)
	}

	return &valir.IdentExpr{ValType: et, Name: name}, nil
}

func (l *lowerer) lowerSelect(sel ast.SelectExpr, et valir.ExprType) (valir.Expr, error) {
	op, err := l.lowerExpr(sel.Operand())
	if err != nil {
		return nil, err
	}
	fieldNum := l.resolveSelectFieldNum(op.Type(), sel.FieldName())
	if sel.IsTestOnly() {
		et = valir.ExprType{Kind: valir.ExprKindBool}
	}

	return &valir.SelectExpr{
		ValType:     et,
		Operand:     op,
		FieldName:   sel.FieldName(),
		FieldNumber: fieldNum,
		TestOnly:    sel.IsTestOnly(),
	}, nil
}

func (l *lowerer) resolveSelectFieldNum(opType valir.ExprType, fieldName string) int32 {
	if opType.Kind != valir.ExprKindMessage || l.files == nil {
		return 0
	}
	desc, err := l.files.FindDescriptorByName(protoreflect.FullName(opType.MessageName))
	if err != nil {
		return 0
	}
	md, ok := desc.(protoreflect.MessageDescriptor)
	if !ok {
		return 0
	}
	fd := md.Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil {
		return 0
	}

	return int32(fd.Number())
}

func (l *lowerer) lowerList(listExpr ast.ListExpr, et valir.ExprType) (valir.Expr, error) {
	elems := make([]valir.Expr, 0, len(listExpr.Elements()))
	for _, item := range listExpr.Elements() {
		elem, err := l.lowerExpr(item)
		if err != nil {
			return nil, err
		}
		elems = append(elems, elem)
	}

	return &valir.ListExpr{ValType: et, Elems: elems}, nil
}

func (l *lowerer) lowerMap(mapExpr ast.MapExpr, et valir.ExprType) (valir.Expr, error) {
	entries := make([]valir.MapEntry, 0, len(mapExpr.Entries()))
	for _, raw := range mapExpr.Entries() {
		entry := raw.AsMapEntry()
		key, err := l.lowerExpr(entry.Key())
		if err != nil {
			return nil, err
		}
		val, err := l.lowerExpr(entry.Value())
		if err != nil {
			return nil, err
		}
		entries = append(entries, valir.MapEntry{Key: key, Value: val})
	}

	return &valir.MapExpr{ValType: et, Entries: entries}, nil
}

func (l *lowerer) lowerCall(expr ast.Expr, et valir.ExprType) (valir.Expr, error) {
	call := expr.AsCall()
	fn := call.FunctionName()
	args := call.Args()

	// Compile-time getField(rules, 'field') folding for predefined rules.
	if fn == "getField" && len(args) == binaryArgCount && l.predef != nil {
		if args[0].Kind() == ast.IdentKind && args[0].AsIdent() == "rules" && args[1].Kind() == ast.LiteralKind {
			return literalFromProtoValue(l.predef.extDesc, l.predef.ruleVal)
		}

		return nil, fmt.Errorf("%w: dynamic getField() outside predefined rules", ErrUnsupportedCELConstruct)
	}

	opExpr, handled, err := l.lowerOperatorCall(fn, args, et)
	if handled || err != nil {
		return opExpr, err
	}

	return l.lowerFunctionCall(call, et)
}

func (l *lowerer) lowerOperatorCall(fn string, args []ast.Expr, et valir.ExprType) (valir.Expr, bool, error) {
	expr, handled, err := l.lowerUnaryOrSpecialOp(fn, args, et)
	if handled || err != nil {
		return expr, handled, err
	}
	bop, ok := mapBinaryOp(fn)
	if !ok || len(args) != binaryArgCount {
		return nil, false, nil
	}
	left, err := l.lowerExpr(args[0])
	if err != nil {
		return nil, true, err
	}
	right, err := l.lowerExpr(args[1])
	if err != nil {
		return nil, true, err
	}

	return &valir.BinaryExpr{ValType: et, Op: bop, Left: left, Right: right}, true, nil
}

func (l *lowerer) lowerUnaryOrSpecialOp(fn string, args []ast.Expr, et valir.ExprType) (valir.Expr, bool, error) {
	switch fn {
	case operators.LogicalNot:
		if len(args) == 1 {
			op, err := l.lowerExpr(args[0])

			return &valir.UnaryExpr{ValType: valir.ExprType{Kind: valir.ExprKindBool}, Op: valir.UnaryNot, Operand: op}, true, err
		}
	case operators.Negate:
		if len(args) == 1 {
			op, err := l.lowerExpr(args[0])

			return &valir.UnaryExpr{ValType: et, Op: valir.UnaryNeg, Operand: op}, true, err
		}
	case operators.NotStrictlyFalse:
		if len(args) == 1 {
			op, err := l.lowerExpr(args[0])

			return op, true, err
		}
	case operators.Conditional:
		if len(args) == ternaryArgCount {
			expr, err := l.lowerTernary(args, et)

			return expr, true, err
		}
	case operators.Index:
		if len(args) == binaryArgCount {
			expr, err := l.lowerIndex(args, et)

			return expr, true, err
		}
	}

	return nil, false, nil
}

func (l *lowerer) lowerTernary(args []ast.Expr, et valir.ExprType) (valir.Expr, error) {
	cond, err := l.lowerExpr(args[0])
	if err != nil {
		return nil, err
	}
	trueBranch, err := l.lowerExpr(args[1])
	if err != nil {
		return nil, err
	}
	falseBranch, err := l.lowerExpr(args[2])
	if err != nil {
		return nil, err
	}

	return &valir.TernaryExpr{ValType: et, Cond: cond, TrueBranch: trueBranch, FalseBranch: falseBranch}, nil
}

func (l *lowerer) lowerIndex(args []ast.Expr, et valir.ExprType) (valir.Expr, error) {
	op, err := l.lowerExpr(args[0])
	if err != nil {
		return nil, err
	}
	idx, err := l.lowerExpr(args[1])
	if err != nil {
		return nil, err
	}

	return &valir.IndexExpr{ValType: et, Operand: op, Index: idx}, nil
}

func (l *lowerer) lowerFunctionCall(call ast.CallExpr, et valir.ExprType) (valir.Expr, error) {
	fn := call.FunctionName()
	if !isSupportedFunction(fn) {
		return nil, fmt.Errorf("%w: function %q", ErrUnsupportedCELConstruct, fn)
	}

	var target valir.Expr
	if call.IsMemberFunction() {
		var err error
		target, err = l.lowerExpr(call.Target())
		if err != nil {
			return nil, err
		}
	}
	args := call.Args()
	loweredArgs := make([]valir.Expr, 0, len(args))
	for _, arg := range args {
		lowered, err := l.lowerExpr(arg)
		if err != nil {
			return nil, err
		}
		loweredArgs = append(loweredArgs, lowered)
	}

	folded, ok, err := foldConstantTemporalCall(fn, target, loweredArgs)
	if ok || err != nil {
		return folded, err
	}

	regexAssetID, err := l.hoistMatchesRegex(fn, target, loweredArgs)
	if err != nil {
		return nil, err
	}

	return &valir.CallExpr{
		ValType:      et,
		Function:     fn,
		Target:       target,
		Args:         loweredArgs,
		RegexAssetID: regexAssetID,
	}, nil
}

func foldConstantTemporalCall(fn string, target valir.Expr, args []valir.Expr) (valir.Expr, bool, error) {
	if target != nil || len(args) != 1 {
		return nil, false, nil
	}
	lit, ok := args[0].(*valir.LiteralExpr)
	if !ok || lit.ValType.Kind != valir.ExprKindString {
		return nil, false, nil
	}
	switch fn {
	case "duration":
		dur, err := time.ParseDuration(lit.StringVal)
		if err != nil {
			return nil, true, fmt.Errorf("invalid duration literal %q: %w", lit.StringVal, err)
		}

		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindDuration}, DurationVal: dur}, true, nil
	case "timestamp":
		ts, err := time.Parse(time.RFC3339Nano, lit.StringVal)
		if err != nil {
			return nil, true, fmt.Errorf("invalid timestamp literal %q: %w", lit.StringVal, err)
		}

		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindTimestamp}, TimestampVal: ts}, true, nil
	default:
		return nil, false, nil
	}
}

func (l *lowerer) hoistMatchesRegex(fn string, target valir.Expr, args []valir.Expr) (string, error) {
	if fn != "matches" {
		return "", nil
	}
	var patExpr valir.Expr
	switch {
	case target != nil && len(args) == 1:
		patExpr = args[0]
	case target == nil && len(args) == binaryArgCount:
		patExpr = args[1]
	}
	lit, ok := patExpr.(*valir.LiteralExpr)
	if !ok || lit.ValType.Kind != valir.ExprKindString {
		return "", fmt.Errorf("%w: non-constant regex argument to matches()", ErrUnsupportedCELConstruct)
	}

	return validateHoistedRegex(lit.StringVal, l.regexMap)
}

func isCallWithArity(expr ast.Expr, fn string, arity int) bool {
	return expr.Kind() == ast.CallKind && expr.AsCall().FunctionName() == fn && len(expr.AsCall().Args()) == arity
}

func (l *lowerer) lowerComprehension(expr ast.Expr, et valir.ExprType) (valir.Expr, error) {
	comp := expr.AsComprehension()
	iterRange, err := l.lowerExpr(comp.IterRange())
	if err != nil {
		return nil, err
	}
	step := comp.LoopStep()
	if isCallWithArity(step, operators.NotStrictlyFalse, 1) {
		step = step.AsCall().Args()[0]
	}

	res, ok, err := l.lowerScalarComprehension(comp, iterRange, step)
	if ok || err != nil {
		return res, err
	}
	res, ok, err = l.lowerListComprehension(comp, et, iterRange, step)
	if ok || err != nil {
		return res, err
	}

	return nil, fmt.Errorf("%w: unrecognized comprehension form", ErrUnsupportedCELConstruct)
}

func (l *lowerer) lowerScalarComprehension(
	comp ast.ComprehensionExpr,
	iterRange valir.Expr,
	step ast.Expr,
) (valir.Expr, bool, error) {
	accuInit := comp.AccuInit()
	if accuInit.Kind() != ast.LiteralKind {
		return nil, false, nil
	}
	iterVar := comp.IterVar()
	initVal := accuInit.AsLiteral().Value()

	// Pattern 1: all(x, pred) -> init=true, step=(__result__ && pred)
	if bv, ok := initVal.(bool); ok && bv && isCallWithArity(step, operators.LogicalAnd, binaryArgCount) {
		pred, err := l.lowerExpr(step.AsCall().Args()[1])

		return &valir.ComprehensionExpr{
			ValType:   valir.ExprType{Kind: valir.ExprKindBool},
			Kind:      valir.ComprehensionAll,
			IterRange: iterRange,
			IterVar:   iterVar,
			Predicate: pred,
		}, true, err
	}
	// Pattern 2: exists(x, pred) -> init=false, step=(__result__ || pred)
	if bv, ok := initVal.(bool); ok && !bv && isCallWithArity(step, operators.LogicalOr, binaryArgCount) {
		pred, err := l.lowerExpr(step.AsCall().Args()[1])

		return &valir.ComprehensionExpr{
			ValType:   valir.ExprType{Kind: valir.ExprKindBool},
			Kind:      valir.ComprehensionExists,
			IterRange: iterRange,
			IterVar:   iterVar,
			Predicate: pred,
		}, true, err
	}
	// Pattern 3: exists_one(x, pred) -> init=0, step=(pred ? __result__+1 : __result__), result=(__result__ == 1)
	if iv, ok := initVal.(int64); ok && iv == 0 &&
		isCallWithArity(step, operators.Conditional, ternaryArgCount) &&
		comp.Result().Kind() == ast.CallKind && comp.Result().AsCall().FunctionName() == operators.Equals {
		pred, err := l.lowerExpr(step.AsCall().Args()[0])

		return &valir.ComprehensionExpr{
			ValType:   valir.ExprType{Kind: valir.ExprKindBool},
			Kind:      valir.ComprehensionExistsOne,
			IterRange: iterRange,
			IterVar:   iterVar,
			Predicate: pred,
		}, true, err
	}

	return nil, false, nil
}

// lowerListComprehension recognizes filter(x, pred) and map(x, [pred,] transform).
func (l *lowerer) lowerListComprehension(
	comp ast.ComprehensionExpr,
	et valir.ExprType,
	iterRange valir.Expr,
	step ast.Expr,
) (valir.Expr, bool, error) {
	accuInit := comp.AccuInit()
	if accuInit.Kind() != ast.ListKind || len(accuInit.AsList().Elements()) != 0 {
		return nil, false, nil
	}
	iterVar := comp.IterVar()
	if isCallWithArity(step, operators.Conditional, ternaryArgCount) {
		return l.lowerConditionalListComp(et, iterRange, iterVar, step)
	}
	if elemNode, ok := extractAppendedListElem(step); ok {
		tr, err := l.lowerExpr(elemNode)

		return &valir.ComprehensionExpr{
			ValType:   et,
			Kind:      valir.ComprehensionMap,
			IterRange: iterRange,
			IterVar:   iterVar,
			Transform: tr,
		}, true, err
	}

	return nil, false, nil
}

func (l *lowerer) lowerConditionalListComp(
	et valir.ExprType,
	iterRange valir.Expr,
	iterVar string,
	step ast.Expr,
) (valir.Expr, bool, error) {
	elemNode, ok := extractAppendedListElem(step.AsCall().Args()[1])
	if !ok {
		return nil, false, nil
	}
	pred, err := l.lowerExpr(step.AsCall().Args()[0])
	if err != nil {
		return nil, true, err
	}
	if elemNode.Kind() == ast.IdentKind && elemNode.AsIdent() == iterVar {
		return &valir.ComprehensionExpr{
			ValType:   et,
			Kind:      valir.ComprehensionFilter,
			IterRange: iterRange,
			IterVar:   iterVar,
			Predicate: pred,
		}, true, nil
	}
	tr, err := l.lowerExpr(elemNode)

	return &valir.ComprehensionExpr{
		ValType:   et,
		Kind:      valir.ComprehensionMap,
		IterRange: iterRange,
		IterVar:   iterVar,
		Predicate: pred,
		Transform: tr,
	}, true, err
}

func extractAppendedListElem(node ast.Expr) (ast.Expr, bool) {
	if !isCallWithArity(node, operators.Add, binaryArgCount) {
		return nil, false
	}
	rhs := node.AsCall().Args()[1]
	if rhs.Kind() != ast.ListKind || len(rhs.AsList().Elements()) != 1 {
		return nil, false
	}

	return rhs.AsList().Elements()[0], true
}

func mapBinaryOp(fn string) (valir.BinaryOp, bool) {
	opMap := map[string]valir.BinaryOp{
		operators.LogicalAnd:    valir.BinaryAnd,
		operators.LogicalOr:     valir.BinaryOr,
		operators.Equals:        valir.BinaryEq,
		operators.NotEquals:     valir.BinaryNeq,
		operators.Less:          valir.BinaryLt,
		operators.LessEquals:    valir.BinaryLte,
		operators.Greater:       valir.BinaryGt,
		operators.GreaterEquals: valir.BinaryGte,
		operators.Add:           valir.BinaryAdd,
		operators.Subtract:      valir.BinarySub,
		operators.Multiply:      valir.BinaryMul,
		operators.Divide:        valir.BinaryDiv,
		operators.Modulo:        valir.BinaryMod,
		operators.In:            valir.BinaryIn,
	}
	op, ok := opMap[fn]

	return op, ok
}

func isSupportedFunction(fn string) bool {
	switch fn {
	case "size",
		"contains", "startsWith", "endsWith", "matches",
		"lowerAscii", "upperAscii", "trim", "split", "replace", "format",
		"indexOf", "lastIndexOf", "substring", "charAt", "reverse", "join",
		"isEmail", "isHostname", "isIp", "isIpPrefix", "isUri", "isUriRef",
		"isHostAndPort", "isNan", "isInf", "unique",
		"int", "uint", "double", "string", "bytes", "bool",
		"duration", "timestamp",
		"getSeconds", "getMilliseconds", "getMinutes", "getHours", "getFullYear", "getMonth", "getDate", "getDayOfWeek":
		return true
	default:
		return false
	}
}

func literalFromRefVal(val any, et valir.ExprType) (valir.Expr, error) {
	type valuer interface{ Value() any }
	raw := val
	if rv, ok := val.(valuer); ok {
		raw = rv.Value()
	}
	switch typed := raw.(type) {
	case bool:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBool}, BoolVal: typed}, nil
	case int64:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindInt64}, IntVal: typed}, nil
	case uint64:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindUint64}, UintVal: typed}, nil
	case float64:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindFloat64}, FloatVal: typed}, nil
	case string:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindString}, StringVal: typed}, nil
	case []byte:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBytes}, BytesVal: append([]byte(nil), typed...)}, nil
	case nil:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindNull}}, nil
	default:
		return nil, fmt.Errorf("%w: literal value of Go type %T (ir=%v)", ErrUnsupportedCELConstruct, raw, et.Kind)
	}
}

func literalFromProtoValue(fd protoreflect.FieldDescriptor, val protoreflect.Value) (valir.Expr, error) {
	if fd.IsList() {
		list := val.List()
		elems := make([]valir.Expr, 0, list.Len())
		var elemType valir.ExprType
		for idx := range list.Len() {
			el, err := scalarProtoLiteral(fd.Kind(), list.Get(idx))
			if err != nil {
				return nil, err
			}
			elemType = el.Type()
			elems = append(elems, el)
		}

		return &valir.ListExpr{
			ValType: valir.ExprType{Kind: valir.ExprKindList, ElemType: &elemType},
			Elems:   elems,
		}, nil
	}

	return scalarProtoLiteral(fd.Kind(), val)
}

func scalarProtoLiteral(kind protoreflect.Kind, val protoreflect.Value) (valir.Expr, error) {
	switch kind {
	case protoreflect.BoolKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBool}, BoolVal: val.Bool()}, nil
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindInt64}, IntVal: val.Int()}, nil
	case protoreflect.EnumKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindInt64}, IntVal: int64(val.Enum())}, nil
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindUint64}, UintVal: val.Uint()}, nil
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindFloat64}, FloatVal: val.Float()}, nil
	case protoreflect.StringKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindString}, StringVal: val.String()}, nil
	case protoreflect.BytesKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBytes}, BytesVal: append([]byte(nil), val.Bytes()...)}, nil
	case protoreflect.MessageKind:
		return messageProtoLiteral(val.Message())
	default:
		return nil, fmt.Errorf("%w: predefined rule literal of kind %s", ErrUnsupportedCELConstruct, kind)
	}
}

func messageProtoLiteral(msg protoreflect.Message) (valir.Expr, error) {
	if !msg.IsValid() {
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindNull}}, nil
	}
	md := msg.Descriptor()
	switch string(md.FullName()) {
	case "google.protobuf.BoolValue",
		"google.protobuf.Int32Value", "google.protobuf.Int64Value",
		"google.protobuf.UInt32Value", "google.protobuf.UInt64Value",
		"google.protobuf.FloatValue", "google.protobuf.DoubleValue",
		"google.protobuf.StringValue", "google.protobuf.BytesValue":
		valFD := md.Fields().ByNumber(1)

		return scalarProtoLiteral(valFD.Kind(), msg.Get(valFD))
	case wellKnownTimestamp:
		sec := msg.Get(md.Fields().ByNumber(1)).Int()
		nanos := msg.Get(md.Fields().ByNumber(nanosFieldNum)).Int()

		return &valir.LiteralExpr{
			ValType:      valir.ExprType{Kind: valir.ExprKindTimestamp},
			TimestampVal: time.Unix(sec, nanos).UTC(),
		}, nil
	case wellKnownDuration:
		sec := msg.Get(md.Fields().ByNumber(1)).Int()
		nanos := msg.Get(md.Fields().ByNumber(nanosFieldNum)).Int()
		dur := time.Duration(sec)*time.Second + time.Duration(nanos)

		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindDuration}, DurationVal: dur}, nil
	default:
		return nil, fmt.Errorf("%w: predefined rule literal of message type %s", ErrUnsupportedCELConstruct, md.FullName())
	}
}

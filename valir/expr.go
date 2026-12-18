package valir

import "time"

// ExprKind identifies the statically checked result type of a lowered CEL expression.
type ExprKind uint8

const (
	ExprKindUnknown ExprKind = iota
	ExprKindBool
	ExprKindInt64
	ExprKindUint64
	ExprKindFloat64
	ExprKindString
	ExprKindBytes
	ExprKindDuration
	ExprKindTimestamp
	ExprKindEnum
	ExprKindMessage
	ExprKindList
	ExprKindMap
	ExprKindNull
)

// ExprType describes the static type of a lowered CEL AST node.
type ExprType struct {
	Kind        ExprKind
	MessageName string    // Full protobuf name for ExprKindMessage (e.g. "google.protobuf.Timestamp")
	ElemType    *ExprType // Element type for ExprKindList or value type for ExprKindMap
	KeyType     *ExprType // Key type for ExprKindMap
}

// Expr is a language-agnostic, statically typed expression lowered from CEL.
type Expr interface {
	Type() ExprType
	exprNode()
}

// LiteralExpr represents a compile-time constant literal.
type LiteralExpr struct {
	ValType      ExprType
	BoolVal      bool
	IntVal       int64
	UintVal      uint64
	FloatVal     float64
	StringVal    string
	BytesVal     []byte
	DurationVal  time.Duration
	TimestampVal time.Time
}

func (e *LiteralExpr) Type() ExprType { return e.ValType }
func (*LiteralExpr) exprNode()        {}

// IdentExpr references a bound variable ("this", "now", or a comprehension loop variable).
type IdentExpr struct {
	ValType ExprType
	Name    string
}

func (e *IdentExpr) Type() ExprType { return e.ValType }
func (*IdentExpr) exprNode()        {}

// SelectExpr accesses a protobuf field on a message operand (or tests presence when TestOnly is true).
type SelectExpr struct {
	ValType     ExprType
	Operand     Expr
	FieldName   string // Protobuf field name (snake_case)
	FieldNumber int32
	TestOnly    bool // True for CEL has(m.field)
}

func (e *SelectExpr) Type() ExprType { return e.ValType }
func (*SelectExpr) exprNode()        {}

// IndexExpr indexes a list or map expression.
type IndexExpr struct {
	ValType ExprType
	Operand Expr
	Index   Expr
}

func (e *IndexExpr) Type() ExprType { return e.ValType }
func (*IndexExpr) exprNode()        {}

// UnaryOp identifies unary operations in lowered CEL.
type UnaryOp uint8

const (
	UnaryNot UnaryOp = iota + 1
	UnaryNeg
)

// UnaryExpr applies a unary operator to an operand.
type UnaryExpr struct {
	ValType ExprType
	Op      UnaryOp
	Operand Expr
}

func (e *UnaryExpr) Type() ExprType { return e.ValType }
func (*UnaryExpr) exprNode()        {}

// BinaryOp identifies binary operations in lowered CEL.
type BinaryOp uint8

const (
	BinaryAnd BinaryOp = iota + 1
	BinaryOr
	BinaryEq
	BinaryNeq
	BinaryLt
	BinaryLte
	BinaryGt
	BinaryGte
	BinaryAdd
	BinarySub
	BinaryMul
	BinaryDiv
	BinaryMod
	BinaryIn
)

// BinaryExpr applies a binary operator to Left and Right.
type BinaryExpr struct {
	ValType ExprType
	Op      BinaryOp
	Left    Expr
	Right   Expr
}

func (e *BinaryExpr) Type() ExprType { return e.ValType }
func (*BinaryExpr) exprNode()        {}

// TernaryExpr evaluates Cond ? TrueBranch : FalseBranch.
type TernaryExpr struct {
	ValType     ExprType
	Cond        Expr
	TrueBranch  Expr
	FalseBranch Expr
}

func (e *TernaryExpr) Type() ExprType { return e.ValType }
func (*TernaryExpr) exprNode()        {}

// CallExpr represents a built-in, strings-extension, or protovalidate CEL function call.
type CallExpr struct {
	ValType  ExprType
	Function string // Canonical name, e.g. "size", "matches", "isEmail", "isIp", "unique", "format"
	Target   Expr   // Optional receiver for method-style calls
	Args     []Expr
	// RegexAssetID is populated during hoisting for constant matches("...") calls.
	RegexAssetID string
}

func (e *CallExpr) Type() ExprType { return e.ValType }
func (*CallExpr) exprNode()        {}

// ListExpr represents a list literal [e1, e2, ...].
type ListExpr struct {
	ValType ExprType
	Elems   []Expr
}

func (e *ListExpr) Type() ExprType { return e.ValType }
func (*ListExpr) exprNode()        {}

// MapEntry is a key-value pair inside a MapExpr literal.
type MapEntry struct {
	Key   Expr
	Value Expr
}

// MapExpr represents a map literal {k1: v1, ...}.
type MapExpr struct {
	ValType ExprType
	Entries []MapEntry
}

func (e *MapExpr) Type() ExprType { return e.ValType }
func (*MapExpr) exprNode()        {}

// ComprehensionKind identifies supported CEL comprehension macros.
type ComprehensionKind uint8

const (
	ComprehensionAll ComprehensionKind = iota + 1
	ComprehensionExists
	ComprehensionExistsOne
	ComprehensionFilter
	ComprehensionMap
)

// ComprehensionExpr represents a normalized CEL macro (all, exists, exists_one, filter, map).
type ComprehensionExpr struct {
	ValType   ExprType
	Kind      ComprehensionKind
	IterRange Expr
	IterVar   string
	Predicate Expr // Used by all, exists, exists_one, filter (optional filter for map)
	Transform Expr // Used by map
}

func (e *ComprehensionExpr) Type() ExprType { return e.ValType }
func (*ComprehensionExpr) exprNode()        {}

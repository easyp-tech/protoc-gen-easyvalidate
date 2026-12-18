package valir

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// SourceDialect identifies which protobuf option schema defined a constraint.
type SourceDialect uint8

const (
	DialectNone SourceDialect = iota
	DialectValV1
	DialectBufValidate
	DialectPGV
)

func (d SourceDialect) String() string {
	switch d {
	case DialectValV1:
		return "val.v1"
	case DialectBufValidate:
		return "buf.validate"
	case DialectPGV:
		return "validate (pgv)"
	default:
		return "none"
	}
}

// Severity classifies extraction and compilation diagnostics.
type Severity uint8

const (
	SeverityError Severity = iota + 1
	SeverityWarning
)

// Diagnostic reports a structured compile-time validation schema error or warning.
type Diagnostic struct {
	Severity Severity
	File     string
	Message  string
	Field    string
	RuleID   string
	Code     string
	Detail   string
}

func (d Diagnostic) Error() string {
	loc := d.File
	if d.Message != "" {
		loc += ":" + d.Message
	}
	if d.Field != "" {
		loc += "." + d.Field
	}
	if d.RuleID != "" {
		loc += "[" + d.RuleID + "]"
	}
	if loc == "" {
		return d.Detail
	}

	return fmt.Sprintf("%s: %s", loc, d.Detail)
}

// UniqueCodeMode controls duplicate custom error code enforcement.
type UniqueCodeMode uint8

const (
	UniqueCodesError UniqueCodeMode = iota
	UniqueCodesWarn
	UniqueCodesOff
)

// ExtractOptions configures multi-dialect IR extraction and semantic analysis.
type ExtractOptions struct {
	CompatPGV   bool
	UniqueCodes UniqueCodeMode
	CodePrefix  string
}

// IgnoreMode mirrors buf.validate.Ignore and val.v1.Ignore semantics.
type IgnoreMode uint8

const (
	IgnoreUnspecified IgnoreMode = iota
	IgnoreIfZeroValue
	IgnoreAlways
)

// KnownRegex selects well-known HTTP header regex presets.
type KnownRegex uint8

const (
	KnownRegexUnspecified KnownRegex = iota
	KnownRegexHTTPHeaderName
	KnownRegexHTTPHeaderValue
)

// File is the root IR unit corresponding to one .proto file.
type File struct {
	Path            string
	Package         string
	Syntax          protoreflect.Syntax
	CodePrefix      string
	DefaultContexts []string
	Messages        []*Message
	Assets          FileAssets
	ExportedCodes   []CodeDef
	Descriptor      protoreflect.FileDescriptor
}

// FileAssets holds deduplicated, deterministically sorted static package assets
// (compiled regexes and lookup sets) hoisted during analysis and CEL lowering.
type FileAssets struct {
	Regexes []RegexAsset
}

// RegexAsset represents one hoisted RE2 regular expression.
type RegexAsset struct {
	ID      string // Stable Go identifier suffix, e.g. "_evRe_a1b2c3d4"
	Pattern string
}

// CodeDef represents a unique user-defined error code exported as a constant.
type CodeDef struct {
	ConstName string // e.g. "CodeUserEmailInvalid"
	Code      string // e.g. "USER_EMAIL_INVALID"
	Location  string // e.g. "orders.proto:CreateOrderRequest.email"
}

// Message is the normalized IR of a protobuf message and all its validation rules.
type Message struct {
	Name            string // Short Go-friendly nested path name (e.g. "Outer_Inner")
	FullName        string // Fully qualified proto name (e.g. "orders.v1.Order")
	ProtoName       string // Local proto name
	Parent          *Message
	Nested          []*Message
	Fields          []*Field
	Oneofs          []*Oneof
	CEL             []*CELRule
	MessageOneofs   []*MessageOneofRule
	NestedRules     []*NestedFieldRule
	FieldMaskField  string
	DefaultContexts []string
	PGVDisabled     bool
	PGVIgnored      bool
	// ContextNames is the deterministically sorted list of all context names referenced
	// on this message and its fields (used to emit uint64 bitmask checks).
	ContextNames []string
	// HasOwnRules is true if this message defines rules directly on itself or its fields.
	HasOwnRules bool
	// HasValidation is true if this message or any transitively reachable child message has rules.
	HasValidation bool
	Descriptor    protoreflect.MessageDescriptor
}

// MessageOneofRule enforces mutual exclusivity across arbitrary fields of a message.
type MessageOneofRule struct {
	Fields       []string
	Required     bool
	Code         string
	ErrorMessage string
	Dialect      SourceDialect
}

// NestedFieldRule attaches constraints to a dot-separated nested path on a message.
type NestedFieldRule struct {
	Path  string
	Steps []protoreflect.FieldDescriptor
	Rules *FieldRules
}

// Oneof represents a protobuf oneof group and its validation rules.
type Oneof struct {
	Name         string
	Required     bool
	Code         string
	ErrorMessage string
	Contexts     []string
	SkipContexts []string
	Fields       []*Field
	Dialect      SourceDialect
	Descriptor   protoreflect.OneofDescriptor
}

// Field represents a single message field and its merged validation rules.
type Field struct {
	Name        string // Proto field name (snake_case)
	Number      int32
	Kind        protoreflect.Kind
	Cardinality protoreflect.Cardinality
	HasPresence bool
	IsMap       bool
	IsWrapper   bool
	WrapperKind protoreflect.Kind
	MessageName string // Full name of field's message type (or map value message type)
	OneofName   string // Non-empty if member of a real (non-synthetic) oneof
	Rules       *FieldRules
	Descriptor  protoreflect.FieldDescriptor
}

// CELRule represents one custom or predefined CEL constraint.
type CELRule struct {
	ID             string
	Code           string
	CustomCode     bool
	Message        string
	Expression     string
	Contexts       []string
	SkipContexts   []string
	Shadow         bool
	FromPredefined bool
	RulePathSpec   string
	RulePath       []RulePathStep
	// PredefinedRuleValue holds the raw extension value when this rule came from PredefinedRules.
	PredefinedRuleValue any
	// Compiled is populated by internal/celcompiler during Phase 4.
	Compiled Expr
}

// RulePathStep identifies a step in Violation.RulePath for conformance parity.
type RulePathStep struct {
	FieldNumber int32
	FieldName   string
	FieldType   int32
}

// FieldRules holds merged, normalized constraints for a field, repeated item, map key, or map value.
type FieldRules struct {
	Dialect        SourceDialect
	PGVCompat      bool // True when base constraints originated from legacy PGV (validate.rules)
	Required       bool
	PGVMessageReq  bool // PGV (validate.rules).message.required semantics
	PGVMessageSkip bool // PGV (validate.rules).message.skip semantics
	Ignore         IgnoreMode
	CEL            []*CELRule
	Predefined     []*PredefinedRuleRef

	Code         string
	RuleCodes    map[string]string
	ErrorMessage string
	RuleMessages map[string]string

	SkippedFields []string
	Contexts      []string
	SkipContexts  []string
	Shadow        bool

	// Exactly one type-specific rule pointer may be non-nil.
	Float     *NumericRules[float32]
	Double    *NumericRules[float64]
	Int32     *NumericRules[int32]
	Int64     *NumericRules[int64]
	UInt32    *NumericRules[uint32]
	UInt64    *NumericRules[uint64]
	Bool      *BoolRules
	String    *StringRules
	Bytes     *BytesRules
	Enum      *EnumRules
	Repeated  *RepeatedRules
	Map       *MapRules
	Any       *AnyRules
	Duration  *DurationRules
	Timestamp *TimestampRules
	FieldMask *FieldMaskRules
}

// HasTypeRules reports whether any type-specific rule block is set.
func (r *FieldRules) HasTypeRules() bool {
	if r == nil {
		return false
	}

	return r.hasNumericTypeRules() || r.hasNonNumericTypeRules()
}

// HasAnyRule reports whether this FieldRules enforces any constraint at all.
func (r *FieldRules) HasAnyRule() bool {
	if r == nil {
		return false
	}

	return r.Required || r.PGVMessageReq || len(r.CEL) > 0 || len(r.Predefined) > 0 || r.HasTypeRules()
}

func (r *FieldRules) hasNumericTypeRules() bool {
	return r.Float != nil || r.Double != nil || r.Int32 != nil || r.Int64 != nil || r.UInt32 != nil || r.UInt64 != nil
}

func (r *FieldRules) hasNonNumericTypeRules() bool {
	return r.Bool != nil || r.String != nil || r.Bytes != nil || r.Enum != nil ||
		r.Repeated != nil || r.Map != nil || r.Any != nil || r.Duration != nil ||
		r.Timestamp != nil || r.FieldMask != nil
}

// PredefinedRuleRef captures a user-defined PredefinedRules extension attached to a *Rules message.
type PredefinedRuleRef struct {
	Extension   protoreflect.ExtensionDescriptor
	Value       protoreflect.Value
	Rules       []*CELRule
	ParentField int32 // Field number inside buf.validate.FieldRules (e.g. 14 for string)
	ParentName  string
}

// NumericType constrains generic NumericRules.
type NumericType interface {
	~float32 | ~float64 | ~int32 | ~int64 | ~uint32 | ~uint64
}

// NumericRules captures constraints for all 12 numeric protobuf rule types.
// RulePrefix distinguishes wire variants (e.g. "int32", "sint32", "sfixed32", "float", "double").
type NumericRules[T NumericType] struct {
	RulePrefix string
	Const      *T
	Lt         *T
	Lte        *T
	Gt         *T
	Gte        *T
	In         []T
	NotIn      []T
	Finite     *bool // Only valid for float32/float64
}

type BoolRules struct {
	Const *bool
}

type StringRules struct {
	Const            *string
	Len              *uint64
	MinLen           *uint64
	MaxLen           *uint64
	LenBytes         *uint64
	MinBytes         *uint64
	MaxBytes         *uint64
	Pattern          *string
	PatternAssetID   string
	Prefix           *string
	Suffix           *string
	Contains         *string
	NotContains      *string
	In               []string
	NotIn            []string
	Email            bool
	Hostname         bool
	IP               bool
	IPv4             bool
	IPv6             bool
	URI              bool
	URIRef           bool
	Address          bool
	UUID             bool
	TUUID            bool
	IPWithPrefixLen  bool
	IPv4WithPrefixLn bool
	IPv6WithPrefixLn bool
	IPPrefix         bool
	IPv4Prefix       bool
	IPv6Prefix       bool
	HostAndPort      bool
	ULID             bool
	ProtobufFQN      bool
	ProtobufDotFQN   bool
	WellKnownRegex   KnownRegex
	Strict           *bool
}

type BytesRules struct {
	Const          []byte
	HasConst       bool
	Len            *uint64
	MinLen         *uint64
	MaxLen         *uint64
	Pattern        *string
	PatternAssetID string
	Prefix         []byte
	HasPrefix      bool
	Suffix         []byte
	HasSuffix      bool
	Contains       []byte
	HasContains    bool
	In             [][]byte
	NotIn          [][]byte
	IP             bool
	IPv4           bool
	IPv6           bool
	UUID           bool
}

type EnumRules struct {
	Const       *int32
	DefinedOnly bool
	In          []int32
	NotIn       []int32
}

type RepeatedRules struct {
	MinItems *uint64
	MaxItems *uint64
	Unique   bool
	Items    *FieldRules
}

type MapRules struct {
	MinPairs *uint64
	MaxPairs *uint64
	NoSparse bool // PGV compatibility
	Keys     *FieldRules
	Values   *FieldRules
}

type AnyRules struct {
	In    []string
	NotIn []string
}

type DurationRules struct {
	Const *time.Duration
	Lt    *time.Duration
	Lte   *time.Duration
	Gt    *time.Duration
	Gte   *time.Duration
	In    []time.Duration
	NotIn []time.Duration
}

type TimestampRules struct {
	Const  *time.Time
	Lt     *time.Time
	Lte    *time.Time
	LtNow  bool
	Gt     *time.Time
	Gte    *time.Time
	GtNow  bool
	Within *time.Duration
}

type FieldMaskRules struct {
	Const    []string
	HasConst bool
	In       []string
	NotIn    []string
}

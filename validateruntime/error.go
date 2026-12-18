package validateruntime

import (
	"fmt"
	"strconv"
	"strings"
)

// Validator is the fail-fast validation interface compatible with
// github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/validator.
type Validator interface {
	Validate() error
}

// ValidatorAll is the collect-all validation interface compatible with
// github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/validator.
type ValidatorAll interface {
	ValidateAll() error
}

// ConfigurableValidator extends generated messages with runtime options
// (FieldMask, skipped fields, contexts, shadow rules, fail-fast, custom clock).
type ConfigurableValidator interface {
	ValidateWithOptions(opts ...Option) error
}

// SubscriptKind identifies which subscript union arm is active on FieldPathElement.
type SubscriptKind uint8

const (
	SubscriptNone SubscriptKind = iota
	SubscriptIndex
	SubscriptBoolKey
	SubscriptIntKey
	SubscriptUintKey
	SubscriptStringKey
)

// FieldPathElement represents one segment of a protobuf field path.
type FieldPathElement struct {
	FieldNumber int32
	FieldName   string
	FieldType   int32
	KeyType     int32
	ValueType   int32

	Subscript SubscriptKind
	Index     uint64
	BoolKey   bool
	IntKey    int64
	UintKey   uint64
	StringKey string
}

// FormatFieldPath formats a slice of FieldPathElements into canonical protovalidate
// dot/bracket notation (e.g. "items[0].tags[\"env\"]").
func FormatFieldPath(elems []FieldPathElement) string {
	if len(elems) == 0 {
		return ""
	}
	var buf strings.Builder
	for idx, elem := range elems {
		if idx > 0 {
			buf.WriteByte('.')
		}
		buf.WriteString(elem.FieldName)
		switch elem.Subscript {
		case SubscriptNone:
		case SubscriptIndex:
			buf.WriteByte('[')
			buf.WriteString(strconv.FormatUint(elem.Index, 10))
			buf.WriteByte(']')
		case SubscriptBoolKey:
			buf.WriteByte('[')
			buf.WriteString(strconv.FormatBool(elem.BoolKey))
			buf.WriteByte(']')
		case SubscriptIntKey:
			buf.WriteByte('[')
			buf.WriteString(strconv.FormatInt(elem.IntKey, 10))
			buf.WriteByte(']')
		case SubscriptUintKey:
			buf.WriteByte('[')
			buf.WriteString(strconv.FormatUint(elem.UintKey, 10))
			buf.WriteByte(']')
		case SubscriptStringKey:
			buf.WriteByte('[')
			buf.WriteString(strconv.Quote(elem.StringKey))
			buf.WriteByte(']')
		}
	}

	return buf.String()
}

// Violation represents a single constraint failure, carrying both the
// protovalidate-compatible RuleID and the unique machine-readable Code.
type Violation struct {
	FieldPath []FieldPathElement
	RulePath  string
	RuleID    string
	Code      string
	Message   string
	ForKey    bool
	Shadow    bool
}

// FieldPathString returns the formatted field path (empty for message-level violations).
func (v *Violation) FieldPathString() string {
	return FormatFieldPath(v.FieldPath)
}

// Error implements error for an individual violation.
func (v *Violation) Error() string {
	fp := v.FieldPathString()
	if fp == "" {
		if v.Code != "" {
			return fmt.Sprintf("[%s] %s", v.Code, v.Message)
		}

		return v.Message
	}
	if v.Code != "" {
		return fmt.Sprintf("%s [%s]: %s", fp, v.Code, v.Message)
	}

	return fmt.Sprintf("%s: %s", fp, v.Message)
}

// RuntimeError reports a runtime evaluation error (such as applying a UTF-8
// regex to non-UTF-8 bytes), distinct from constraint Violation errors.
type RuntimeError struct {
	Message string
}

// Error implements error.
func (e *RuntimeError) Error() string {
	return "validation runtime error: " + e.Message
}

// ValidationError aggregates one or more constraint violations returned by Validate / ValidateAll.
type ValidationError struct {
	Violations []*Violation
}

// Error formats all violations into a readable multi-line message.
func (e *ValidationError) Error() string {
	if e == nil || len(e.Violations) == 0 {
		return "validation error"
	}
	if len(e.Violations) == 1 {
		return "validation error: " + e.Violations[0].Error()
	}
	var buf strings.Builder
	buf.WriteString("validation error:")
	for _, viol := range e.Violations {
		buf.WriteString("\n - ")
		buf.WriteString(viol.Error())
	}

	return buf.String()
}

// HasCode reports whether any violation carries the given machine-readable Code.
func (e *ValidationError) HasCode(code string) bool {
	if e == nil {
		return false
	}
	for _, v := range e.Violations {
		if v.Code == code {
			return true
		}
	}

	return false
}

// HasRuleID reports whether any violation carries the given protovalidate RuleID.
func (e *ValidationError) HasRuleID(ruleID string) bool {
	if e == nil {
		return false
	}
	for _, v := range e.Violations {
		if v.RuleID == ruleID {
			return true
		}
	}

	return false
}

// Codes returns all violation Codes in order.
func (e *ValidationError) Codes() []string {
	if e == nil || len(e.Violations) == 0 {
		return nil
	}
	out := make([]string, len(e.Violations))
	for i, v := range e.Violations {
		out[i] = v.Code
	}

	return out
}

// Unwrap returns individual violations as errors for Go 1.20+ errors.Is/As chains.
func (e *ValidationError) Unwrap() []error {
	if e == nil || len(e.Violations) == 0 {
		return nil
	}
	out := make([]error, len(e.Violations))
	for i, v := range e.Violations {
		out[i] = v
	}

	return out
}

// FieldViolationDetail mirrors google.rpc.BadRequest.FieldViolation without
// pulling google.golang.org/genproto into validateruntime.
type FieldViolationDetail struct {
	Field       string
	Description string
	Reason      string
}

// FieldViolations converts all violations into a flat list suitable for building
// google.rpc.BadRequest or structured HTTP/JSON error payloads.
func (e *ValidationError) FieldViolations() []FieldViolationDetail {
	if e == nil || len(e.Violations) == 0 {
		return nil
	}
	out := make([]FieldViolationDetail, len(e.Violations))
	for i, v := range e.Violations {
		out[i] = FieldViolationDetail{
			Field:       v.FieldPathString(),
			Description: v.Message,
			Reason:      v.Code,
		}
	}

	return out
}

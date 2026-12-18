package valir

import (
	"fmt"
	"maps"
)

// mergeFieldRules combines extracted rules from val.v1, buf.validate, and optional
// legacy PGV. Orthogonal combinations (e.g. buf.validate constraints + val.v1 error
// code/contexts/message) merge cleanly; conflicting duplicate type rules fail fast.
func mergeFieldRules(file, msg, field string, valFR, bufFR, pgvFR *FieldRules) (*FieldRules, []Diagnostic) {
	var diags []Diagnostic

	var nonNil []*FieldRules
	if bufFR != nil {
		nonNil = append(nonNil, bufFR)
	}
	if pgvFR != nil {
		nonNil = append(nonNil, pgvFR)
	}
	if valFR != nil {
		nonNil = append(nonNil, valFR)
	}
	if len(nonNil) == 0 {
		return nil, nil
	}
	if len(nonNil) == 1 {
		return nonNil[0], nil
	}

	// Reject conflicting base type constraints across dialects.
	typeSources := make([]SourceDialect, 0, 3)
	for _, fr := range nonNil {
		if fr.HasTypeRules() {
			typeSources = append(typeSources, fr.Dialect)
		}
	}
	if len(typeSources) > 1 {
		diags = append(diags, Diagnostic{
			Severity: SeverityError,
			File:     file,
			Message:  msg,
			Field:    field,
			Detail: fmt.Sprintf(
				"conflicting type validation rules from multiple dialects (%s and %s); keep type rules in one dialect and use val.v1 for orthogonal metadata (code, contexts, error_message)",
				typeSources[0], typeSources[1],
			),
		})
	}

	// Reject conflicting Ignore settings when explicitly specified in more than one dialect.
	var ignoreDialect SourceDialect
	var ignoreVal IgnoreMode
	for _, fr := range nonNil {
		if fr.Ignore != IgnoreUnspecified {
			if ignoreVal != IgnoreUnspecified && ignoreVal != fr.Ignore {
				diags = append(diags, Diagnostic{
					Severity: SeverityError,
					File:     file,
					Message:  msg,
					Field:    field,
					Detail:   fmt.Sprintf("conflicting ignore modes between %s and %s", ignoreDialect, fr.Dialect),
				})
			} else {
				ignoreVal = fr.Ignore
				ignoreDialect = fr.Dialect
			}
		}
	}

	out := &FieldRules{
		Ignore: ignoreVal,
	}

	// Start with base dialect that holds type rules (or first dialect).
	for _, fr := range nonNil {
		if fr.HasTypeRules() {
			copyTypeRules(out, fr)
			out.Dialect = fr.Dialect
			out.PGVCompat = fr.PGVCompat
		}
		if fr.Required {
			out.Required = true
		}
		if fr.PGVMessageReq {
			out.PGVMessageReq = true
		}
		if fr.PGVMessageSkip {
			out.PGVMessageSkip = true
		}
		out.CEL = append(out.CEL, fr.CEL...)
		out.Predefined = append(out.Predefined, fr.Predefined...)
	}
	if out.Dialect == DialectNone {
		out.Dialect = nonNil[len(nonNil)-1].Dialect
	}

	// Apply orthogonal val.v1 metadata (codes, messages, contexts, skipped_fields, shadow).
	if valFR != nil {
		if valFR.Code != "" {
			out.Code = valFR.Code
		}
		if len(valFR.RuleCodes) > 0 {
			out.RuleCodes = make(map[string]string, len(valFR.RuleCodes))
			maps.Copy(out.RuleCodes, valFR.RuleCodes)
		}
		if valFR.ErrorMessage != "" {
			out.ErrorMessage = valFR.ErrorMessage
		}
		if len(valFR.RuleMessages) > 0 {
			out.RuleMessages = make(map[string]string, len(valFR.RuleMessages))
			maps.Copy(out.RuleMessages, valFR.RuleMessages)
		}
		if len(valFR.SkippedFields) > 0 {
			out.SkippedFields = append([]string(nil), valFR.SkippedFields...)
		}
		if len(valFR.Contexts) > 0 {
			out.Contexts = append([]string(nil), valFR.Contexts...)
		}
		if len(valFR.SkipContexts) > 0 {
			out.SkipContexts = append([]string(nil), valFR.SkipContexts...)
		}
		if valFR.Shadow {
			out.Shadow = true
		}
	}

	return out, diags
}

func copyTypeRules(dst, src *FieldRules) {
	dst.Float = src.Float
	dst.Double = src.Double
	dst.Int32 = src.Int32
	dst.Int64 = src.Int64
	dst.UInt32 = src.UInt32
	dst.UInt64 = src.UInt64
	dst.Bool = src.Bool
	dst.String = src.String
	dst.Bytes = src.Bytes
	dst.Enum = src.Enum
	dst.Repeated = src.Repeated
	dst.Map = src.Map
	dst.Any = src.Any
	dst.Duration = src.Duration
	dst.Timestamp = src.Timestamp
	dst.FieldMask = src.FieldMask
}

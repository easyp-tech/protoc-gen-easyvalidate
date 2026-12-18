package valir

import (
	"fmt"
	"maps"
)

const maxRuleDialects = 3

// mergeFieldRules combines extracted rules from val.v1, buf.validate, and optional
// legacy PGV. Orthogonal combinations (e.g. buf.validate constraints + val.v1 error
// code/contexts/message) merge cleanly; conflicting duplicate type rules fail fast.
func mergeFieldRules(file, msg, field string, valFR, bufFR, pgvFR *FieldRules) (*FieldRules, []Diagnostic) {
	nonNil := collectNonNilFieldRules(bufFR, pgvFR, valFR)
	if len(nonNil) == 0 {
		return nil, nil
	}
	if len(nonNil) == 1 {
		return nonNil[0], nil
	}

	diags := checkDialectTypeConflict(file, msg, field, nonNil)
	ignoreVal, ignoreDiags := mergeIgnoreModes(file, msg, field, nonNil)
	diags = append(diags, ignoreDiags...)

	out := mergeBaseFieldRules(ignoreVal, nonNil)
	applyValMetadataOverlay(out, valFR)

	return out, diags
}

func collectNonNilFieldRules(rules ...*FieldRules) []*FieldRules {
	nonNil := make([]*FieldRules, 0, maxRuleDialects)
	for _, fr := range rules {
		if fr != nil {
			nonNil = append(nonNil, fr)
		}
	}

	return nonNil
}

func checkDialectTypeConflict(file, msg, field string, nonNil []*FieldRules) []Diagnostic {
	typeSources := make([]SourceDialect, 0, maxRuleDialects)
	for _, fr := range nonNil {
		if fr.HasTypeRules() {
			typeSources = append(typeSources, fr.Dialect)
		}
	}
	if len(typeSources) <= 1 {
		return nil
	}

	return []Diagnostic{{
		Severity: SeverityError,
		File:     file,
		Message:  msg,
		Field:    field,
		Detail: fmt.Sprintf(
			"conflicting type validation rules from multiple dialects (%s and %s); "+
				"keep type rules in one dialect and use val.v1 for orthogonal metadata (code, contexts, error_message)",
			typeSources[0], typeSources[1],
		),
	}}
}

func mergeIgnoreModes(file, msg, field string, nonNil []*FieldRules) (IgnoreMode, []Diagnostic) {
	var diags []Diagnostic
	var ignoreDialect SourceDialect
	var ignoreVal IgnoreMode
	for _, fr := range nonNil {
		if fr.Ignore == IgnoreUnspecified {
			continue
		}
		if ignoreVal != IgnoreUnspecified && ignoreVal != fr.Ignore {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    field,
				Detail:   fmt.Sprintf("conflicting ignore modes between %s and %s", ignoreDialect, fr.Dialect),
			})

			continue
		}
		ignoreVal = fr.Ignore
		ignoreDialect = fr.Dialect
	}

	return ignoreVal, diags
}

func mergeBaseFieldRules(ignoreVal IgnoreMode, nonNil []*FieldRules) *FieldRules {
	out := &FieldRules{Ignore: ignoreVal}
	for _, fr := range nonNil {
		if fr.HasTypeRules() {
			copyTypeRules(out, fr)
			out.Dialect = fr.Dialect
			out.PGVCompat = fr.PGVCompat
		}
		out.Required = out.Required || fr.Required
		out.PGVMessageReq = out.PGVMessageReq || fr.PGVMessageReq
		out.PGVMessageSkip = out.PGVMessageSkip || fr.PGVMessageSkip
		out.CEL = append(out.CEL, fr.CEL...)
		out.Predefined = append(out.Predefined, fr.Predefined...)
	}
	if out.Dialect == DialectNone {
		out.Dialect = nonNil[len(nonNil)-1].Dialect
	}

	return out
}

func applyValMetadataOverlay(out, valFR *FieldRules) {
	if valFR == nil {
		return
	}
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

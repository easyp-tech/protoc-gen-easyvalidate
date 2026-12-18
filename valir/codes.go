package valir

import (
	"strings"
	"unicode"
)

// DefaultCode maps a standard protovalidate rule_id (or custom rule_id) to a
// stable, uppercase machine-readable error code with the VAL_ prefix.
func DefaultCode(ruleID string) string {
	if code, ok := standardRuleCodes[ruleID]; ok {
		return code
	}

	return "VAL_" + sanitizeUpperSnake(ruleID)
}

// ResolveCode resolves the final Violation.Code for a rule on a field or message.
// Priority: explicit per-rule code > explicit field/message code > file code_prefix + DefaultCode(ruleID).
// The returned boolean reports whether the code came from an explicit user-defined override.
func ResolveCode(filePrefix, fieldCode string, ruleCodes map[string]string, ruleID string) (string, bool) {
	if ruleCodes != nil {
		if c, ok := ruleCodes[ruleID]; ok && c != "" {
			return applyPrefixIfNeeded(filePrefix, c), true
		}
	}
	if fieldCode != "" {
		return applyPrefixIfNeeded(filePrefix, fieldCode), true
	}
	base := DefaultCode(ruleID)
	if filePrefix != "" {
		p := normalizePrefix(filePrefix)

		return p + strings.TrimPrefix(base, "VAL_"), false
	}

	return base, false
}

// GoConstName converts a machine-readable code like "USER_EMAIL_INVALID" into
// an exported Go constant identifier like "CodeUserEmailInvalid".
func GoConstName(code string) string {
	var buf strings.Builder
	buf.WriteString("Code")
	upperNext := true
	for _, ch := range code {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) {
			upperNext = true

			continue
		}
		if upperNext {
			buf.WriteRune(unicode.ToUpper(ch))
			upperNext = false
		} else {
			buf.WriteRune(unicode.ToLower(ch))
		}
	}
	if buf.Len() == len("Code") {
		return "CodeUnknown"
	}

	return buf.String()
}

func normalizePrefix(prefix string) string {
	if prefix == "" || strings.HasSuffix(prefix, "_") {
		return prefix
	}

	return prefix + "_"
}

func applyPrefixIfNeeded(prefix, code string) string {
	p := normalizePrefix(prefix)
	if p == "" || strings.HasPrefix(code, p) {
		return code
	}

	return p + code
}

func sanitizeUpperSnake(str string) string {
	if str == "" {
		return "UNKNOWN"
	}
	var buf strings.Builder
	lastUnderscore := false
	for _, ch := range str {
		switch {
		case unicode.IsLetter(ch) || unicode.IsDigit(ch):
			buf.WriteRune(unicode.ToUpper(ch))
			lastUnderscore = false
		default:
			if !lastUnderscore && buf.Len() > 0 {
				buf.WriteByte('_')
				lastUnderscore = true
			}
		}
	}
	res := strings.Trim(buf.String(), "_")
	if res == "" {
		return "UNKNOWN"
	}

	return res
}

var standardRuleCodes = map[string]string{
	"required":                             "VAL_REQUIRED",
	"oneof.required":                       "VAL_ONEOF_REQUIRED",
	"message.oneof":                        "VAL_MESSAGE_ONEOF",
	"message.oneof.required":               "VAL_MESSAGE_ONEOF_REQUIRED",
	"cel":                                  "VAL_CEL_FAILED",
	"bool.const":                           "VAL_BOOL_CONST",
	"enum.const":                           "VAL_ENUM_CONST",
	"enum.defined_only":                    "VAL_ENUM_DEFINED_ONLY",
	"enum.in":                              "VAL_ENUM_IN",
	"enum.not_in":                          "VAL_ENUM_NOT_IN",
	"string.const":                         "VAL_STRING_CONST",
	"string.len":                           "VAL_STRING_LEN",
	"string.min_len":                       "VAL_STRING_MIN_LEN",
	"string.max_len":                       "VAL_STRING_MAX_LEN",
	"string.len_bytes":                     "VAL_STRING_LEN_BYTES",
	"string.min_bytes":                     "VAL_STRING_MIN_BYTES",
	"string.max_bytes":                     "VAL_STRING_MAX_BYTES",
	"string.pattern":                       "VAL_STRING_PATTERN",
	"string.prefix":                        "VAL_STRING_PREFIX",
	"string.suffix":                        "VAL_STRING_SUFFIX",
	"string.contains":                      "VAL_STRING_CONTAINS",
	"string.not_contains":                  "VAL_STRING_NOT_CONTAINS",
	"string.in":                            "VAL_STRING_IN",
	"string.not_in":                        "VAL_STRING_NOT_IN",
	"string.email":                         "VAL_STRING_EMAIL",
	"string.hostname":                      "VAL_STRING_HOSTNAME",
	"string.ip":                            "VAL_STRING_IP",
	"string.ipv4":                          "VAL_STRING_IPV4",
	"string.ipv6":                          "VAL_STRING_IPV6",
	"string.uri":                           "VAL_STRING_URI",
	"string.uri_ref":                       "VAL_STRING_URI_REF",
	"string.address":                       "VAL_STRING_ADDRESS",
	"string.uuid":                          "VAL_STRING_UUID",
	"string.tuuid":                         "VAL_STRING_TUUID",
	"string.ip_with_prefixlen":             "VAL_STRING_IP_WITH_PREFIXLEN",
	"string.ipv4_with_prefixlen":           "VAL_STRING_IPV4_WITH_PREFIXLEN",
	"string.ipv6_with_prefixlen":           "VAL_STRING_IPV6_WITH_PREFIXLEN",
	"string.ip_prefix":                     "VAL_STRING_IP_PREFIX",
	"string.ipv4_prefix":                   "VAL_STRING_IPV4_PREFIX",
	"string.ipv6_prefix":                   "VAL_STRING_IPV6_PREFIX",
	"string.host_and_port":                 "VAL_STRING_HOST_AND_PORT",
	"string.ulid":                          "VAL_STRING_ULID",
	"string.protobuf_fqn":                  "VAL_STRING_PROTOBUF_FQN",
	"string.protobuf_dot_fqn":              "VAL_STRING_PROTOBUF_DOT_FQN",
	"string.well_known_regex.header_name":  "VAL_STRING_HTTP_HEADER_NAME",
	"string.well_known_regex.header_value": "VAL_STRING_HTTP_HEADER_VALUE",
	"bytes.const":                          "VAL_BYTES_CONST",
	"bytes.len":                            "VAL_BYTES_LEN",
	"bytes.min_len":                        "VAL_BYTES_MIN_LEN",
	"bytes.max_len":                        "VAL_BYTES_MAX_LEN",
	"bytes.pattern":                        "VAL_BYTES_PATTERN",
	"bytes.prefix":                         "VAL_BYTES_PREFIX",
	"bytes.suffix":                         "VAL_BYTES_SUFFIX",
	"bytes.contains":                       "VAL_BYTES_CONTAINS",
	"bytes.in":                             "VAL_BYTES_IN",
	"bytes.not_in":                         "VAL_BYTES_NOT_IN",
	"bytes.ip":                             "VAL_BYTES_IP",
	"bytes.ipv4":                           "VAL_BYTES_IPV4",
	"bytes.ipv6":                           "VAL_BYTES_IPV6",
	"bytes.uuid":                           "VAL_BYTES_UUID",
	"repeated.min_items":                   "VAL_REPEATED_MIN_ITEMS",
	"repeated.max_items":                   "VAL_REPEATED_MAX_ITEMS",
	"repeated.unique":                      "VAL_REPEATED_UNIQUE",
	"map.min_pairs":                        "VAL_MAP_MIN_PAIRS",
	"map.max_pairs":                        "VAL_MAP_MAX_PAIRS",
	"any.in":                               "VAL_ANY_IN",
	"any.not_in":                           "VAL_ANY_NOT_IN",
	"duration.const":                       "VAL_DURATION_CONST",
	"duration.lt":                          "VAL_DURATION_LT",
	"duration.lte":                         "VAL_DURATION_LTE",
	"duration.gt":                          "VAL_DURATION_GT",
	"duration.gte":                         "VAL_DURATION_GTE",
	"duration.gt_lt":                       "VAL_DURATION_GT_LT",
	"duration.gt_lte":                      "VAL_DURATION_GT_LTE",
	"duration.gte_lt":                      "VAL_DURATION_GTE_LT",
	"duration.gte_lte":                     "VAL_DURATION_GTE_LTE",
	"duration.gt_lt_exclusive":             "VAL_DURATION_GT_LT_EXCLUSIVE",
	"duration.gt_lte_exclusive":            "VAL_DURATION_GT_LTE_EXCLUSIVE",
	"duration.gte_lt_exclusive":            "VAL_DURATION_GTE_LT_EXCLUSIVE",
	"duration.gte_lte_exclusive":           "VAL_DURATION_GTE_LTE_EXCLUSIVE",
	"duration.in":                          "VAL_DURATION_IN",
	"duration.not_in":                      "VAL_DURATION_NOT_IN",
	"timestamp.const":                      "VAL_TIMESTAMP_CONST",
	"timestamp.lt":                         "VAL_TIMESTAMP_LT",
	"timestamp.lte":                        "VAL_TIMESTAMP_LTE",
	"timestamp.lt_now":                     "VAL_TIMESTAMP_LT_NOW",
	"timestamp.gt":                         "VAL_TIMESTAMP_GT",
	"timestamp.gte":                        "VAL_TIMESTAMP_GTE",
	"timestamp.gt_now":                     "VAL_TIMESTAMP_GT_NOW",
	"timestamp.gt_lt":                      "VAL_TIMESTAMP_GT_LT",
	"timestamp.gt_lte":                     "VAL_TIMESTAMP_GT_LTE",
	"timestamp.gte_lt":                     "VAL_TIMESTAMP_GTE_LT",
	"timestamp.gte_lte":                    "VAL_TIMESTAMP_GTE_LTE",
	"timestamp.gt_lt_exclusive":            "VAL_TIMESTAMP_GT_LT_EXCLUSIVE",
	"timestamp.gt_lte_exclusive":           "VAL_TIMESTAMP_GT_LTE_EXCLUSIVE",
	"timestamp.gte_lt_exclusive":           "VAL_TIMESTAMP_GTE_LT_EXCLUSIVE",
	"timestamp.gte_lte_exclusive":          "VAL_TIMESTAMP_GTE_LTE_EXCLUSIVE",
	"timestamp.lt_now_within":              "VAL_TIMESTAMP_LT_NOW_WITHIN",
	"timestamp.gt_now_within":              "VAL_TIMESTAMP_GT_NOW_WITHIN",
	"timestamp.within":                     "VAL_TIMESTAMP_WITHIN",
	"field_mask.const":                     "VAL_FIELD_MASK_CONST",
	"field_mask.in":                        "VAL_FIELD_MASK_IN",
	"field_mask.not_in":                    "VAL_FIELD_MASK_NOT_IN",
}
